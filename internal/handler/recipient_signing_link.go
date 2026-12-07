package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"letsgo-backend-go/internal/documentverification"
	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/internal/recipientsigning"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (h *RecipientSigningHandler) CreateLink(c *gin.Context) {
	claims := currentClaims(c)
	userID := actorID(c)
	if claims == nil || userID == nil || claims.HasRole("admin") {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Akun ini tidak berwenang membuat tautan tanda tangan penerima."})
		return
	}
	if err := h.ready(); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": err.Error()})
		return
	}
	txID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "ID transaksi tidak valid."})
		return
	}
	var request struct {
		Phone string `json:"phone" binding:"required"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Nomor telepon penerima wajib diisi."})
		return
	}
	phone, err := recipientsigning.NormalizePhone(request.Phone)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Gunakan nomor telepon internasional, misalnya +6281234567890."})
		return
	}
	phoneHash, err := recipientsigning.PhoneHash(h.options.Secret, phone)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "Konfigurasi tanda tangan penerima belum lengkap."})
		return
	}
	allowed, authorizationErr := h.authorizedToCreateLink(c, txID)
	if authorizationErr != nil {
		_ = c.Error(authorizationErr)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Hak akses transaksi belum dapat diverifikasi."})
		return
	}
	if !allowed {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Akun ini tidak berwenang membuat tautan untuk tahap penerima transaksi."})
		return
	}

	rawToken, err := documentverification.GenerateToken()
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Tautan tanda tangan belum dapat dibuat."})
		return
	}
	ciphertext, err := recipientsigning.EncryptToken(h.options.Secret, rawToken)
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Tautan tanda tangan belum dapat dibuat."})
		return
	}
	link, err := recipientsigning.SigningURL(h.options.BaseURL, rawToken)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "Alamat publik halaman tanda tangan belum dikonfigurasi dengan benar."})
		return
	}

	expiresAt := time.Now().UTC().Add(recipientSigningLinkTTL)
	var responseURL string
	var responseExpiry time.Time
	err = h.db.Transaction(func(dbTx *gorm.DB) error {
		var tx model.Transaction
		if err := dbTx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&tx, "id = ?", txID).Error; err != nil {
			return err
		}
		if err := validateRecipientWorkflow(&tx); err != nil {
			return err
		}
		if !h.transactions.canIssueRecipientSigningLink(c, &tx) {
			return recipientSigningError{status: http.StatusForbidden, message: "Akun ini tidak lagi berwenang membuat tautan penerima."}
		}
		workflowStage := recipientWorkflowStage(&tx)
		options, err := h.workplaceOptions(&tx)
		if err != nil {
			return err
		}
		if len(options) == 0 {
			return recipientSigningError{status: http.StatusConflict, message: "Lokasi/unit tujuan belum tersedia di master data."}
		}
		var existing recipientSigningSession
		err = dbTx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("transaction_id = ? AND is_active", txID).
			First(&existing).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err == nil && existing.WorkflowStage == workflowStage && time.Now().UTC().Before(existing.ExpiresAt) &&
			constantTimeStringEqual(existing.RecipientPhoneHash, phoneHash) {
			reusedToken, decryptErr := recipientsigning.DecryptToken(h.options.Secret, existing.TokenCiphertext)
			if decryptErr != nil {
				return decryptErr
			}
			responseURL, err = recipientsigning.SigningURL(h.options.BaseURL, reusedToken)
			responseExpiry = existing.ExpiresAt
			return err
		}
		if err == nil {
			now := time.Now().UTC()
			if err := dbTx.Model(&recipientSigningSession{}).
				Where("id = ? AND is_active", existing.ID).
				Updates(map[string]interface{}{
					"is_active":        false,
					"revoked_at":       now,
					"token_ciphertext": []byte{},
					"otp_hash":         nil,
				}).Error; err != nil {
				return err
			}
		}

		sessionID := uuid.New()
		expiresAt = time.Now().UTC().Add(recipientSigningLinkTTL)
		if err := dbTx.Table("recipient_signing_sessions").Create(map[string]interface{}{
			"id":                   sessionID,
			"transaction_id":       txID,
			"workflow_stage":       workflowStage,
			"created_by":           userID,
			"token_hash":           documentverification.HashToken(rawToken),
			"token_ciphertext":     ciphertext,
			"recipient_phone_hash": phoneHash,
			"expires_at":           expiresAt,
			"is_active":            true,
		}).Error; err != nil {
			return err
		}
		newValues, _ := json.Marshal(map[string]interface{}{
			"stage":      workflowStage,
			"session_id": sessionID,
			"expires_at": expiresAt,
		})
		emptyObj := "{}"
		auditReason := "recipient"
		auditEvent := model.TransactionAuditEvent{
			ID:             uuid.New(),
			TransactionID:  txID,
			ActorID:        userID,
			EventType:      "RECIPIENT_SIGNING_LINK_CREATED",
			Reason:         &auditReason,
			PreviousValues: &emptyObj,
			NewValues:      stringPointer(string(newValues)),
			CreatedAt:      time.Now().UTC(),
		}
		if err := dbTx.Create(&auditEvent).Error; err != nil {
			return err
		}
		responseURL = link
		responseExpiry = expiresAt
		return nil
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Transaksi tidak ditemukan."})
			return
		}
		var signingErr recipientSigningError
		if errors.As(err, &signingErr) {
			c.JSON(signingErr.status, gin.H{"success": false, "message": signingErr.message})
			return
		}
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Tautan tanda tangan belum dapat dibuat."})
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"success":    true,
		"url":        responseURL,
		"expires_at": responseExpiry,
	})
}
