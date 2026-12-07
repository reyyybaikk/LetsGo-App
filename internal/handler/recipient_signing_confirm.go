package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/internal/recipientsigning"
	"letsgo-backend-go/pkg/storage"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (h *RecipientSigningHandler) Confirm(c *gin.Context) {
	if err := h.ready(); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": err.Error()})
		return
	}
	var request struct {
		Phone           string `json:"phone" binding:"required"`
		RecipientID     string `json:"recipient_id"`
		FullName        string `json:"full_name"`
		RoleTitle       string `json:"role_title" binding:"required"`
		WorkplaceType   string `json:"workplace_type" binding:"required"`
		WorkplaceID     string `json:"workplace_id" binding:"required"`
		ConsentAccepted bool   `json:"consent_accepted"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Lengkapi data penerima dan jabatan."})
		return
	}
	if !request.ConsentAccepted {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Persetujuan penggunaan data wajib diberikan."})
		return
	}
	phone, err := recipientsigning.NormalizePhone(request.Phone)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Nomor telepon tidak valid."})
		return
	}
	session, status := h.loadSessionRecord(c)
	if status != 0 {
		h.writeSessionError(c, status)
		return
	}
	if session.ConsumedAt != nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "Konfirmasi tanda tangan penerima sudah tercatat."})
		return
	}
	if !sessionIsActive(session, time.Now().UTC()) ||
		session.OTPVerifiedAt == nil || session.OTPExpiresAt == nil ||
		time.Now().UTC().After(*session.OTPExpiresAt) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Verifikasi OTP diperlukan atau sudah kedaluwarsa."})
		return
	}
	roleTitle := strings.TrimSpace(request.RoleTitle)
	fullName := strings.TrimSpace(request.FullName)
	if len([]rune(roleTitle)) > 150 || len([]rune(fullName)) > 150 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Nama dan jabatan maksimal 150 karakter."})
		return
	}
	if roleTitle == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Jabatan penerima wajib diisi."})
		return
	}
	if request.RecipientID == "" && fullName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Nama lengkap penerima wajib diisi."})
		return
	}
	target, err := h.workflowTargetForSession(session)
	if err != nil {
		h.writeWorkflowError(c, err)
		return
	}
	workplaces, err := h.workplaceOptionsForSession(session)
	if err != nil {
		h.writeWorkflowError(c, err)
		return
	}
	workplaceID, err := uuid.Parse(request.WorkplaceID)
	selectedWorkplace, allowed := findWorkplaceOption(workplaces, request.WorkplaceType, workplaceID)
	if err != nil || !allowed {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Tempat kerja harus dipilih dari tujuan transaksi."})
		return
	}
	request.WorkplaceType = selectedWorkplace.Type
	phoneHash, _ := recipientsigning.PhoneHash(h.options.Secret, phone)
	if !constantTimeStringEqual(phoneHash, session.RecipientPhoneHash) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Nomor telepon tidak cocok dengan undangan."})
		return
	}

	signatureID := uuid.New()
	reference := storage.SignatureReference(session.TransactionID.String(), "external-recipient-"+signatureID.String()+".png")
	absolutePath := storage.LocalPath(reference)
	var fileCreated bool
	var responseStatus int
	var responseMessage string
	err = h.db.Transaction(func(dbTx *gorm.DB) error {
		var lockedSession recipientSigningSession
		var tx model.Transaction
		if err := dbTx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&tx, "id = ?", session.TransactionID).Error; err != nil {
			return err
		}
		if err := dbTx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ?", session.ID).First(&lockedSession).Error; err != nil {
			return err
		}
		if lockedSession.ConsumedAt != nil {
			var existing struct {
				ID uuid.UUID `gorm:"column:id"`
			}
			err := dbTx.Table("transaction_recipient_signatures").
				Select("id").Where("session_id = ?", lockedSession.ID).First(&existing).Error
			if err == nil {
				responseStatus = http.StatusOK
				responseMessage = "Konfirmasi tanda tangan penerima sudah tercatat."
				return nil
			}
			return err
		}
		now := time.Now().UTC()
		if !sessionIsActive(&lockedSession, now) || lockedSession.OTPVerifiedAt == nil ||
			lockedSession.OTPExpiresAt == nil || now.After(*lockedSession.OTPExpiresAt) {
			return recipientSigningError{status: http.StatusGone, message: "Tautan atau verifikasi OTP sudah tidak berlaku."}
		}
		if !constantTimeStringEqual(phoneHash, lockedSession.RecipientPhoneHash) {
			return recipientSigningError{status: http.StatusBadRequest, message: "Nomor telepon tidak cocok dengan undangan."}
		}
		targetNow, err := h.workflowTarget(&tx)
		if err != nil {
			return err
		}
		workplacesNow, err := h.workplaceOptions(&tx)
		if err != nil {
			return err
		}
		selectedWorkplace, found := findWorkplaceOption(workplacesNow, request.WorkplaceType, workplaceID)
		if targetNow.ID != target.ID || targetNow.Type != target.Type ||
			!found {
			return recipientSigningError{status: http.StatusConflict, message: "Tujuan transaksi berubah. Minta tautan tanda tangan baru."}
		}
		if err := validateRecipientWorkflow(&tx); err != nil {
			return err
		}
		if lockedSession.WorkflowStage == "tug4_recipient" {
			var alreadySigned bool
			if err := dbTx.Raw(`
				SELECT EXISTS (
					SELECT 1 FROM public.transaction_audit_events
					WHERE transaction_id = ? AND event_type = 'SIGNED' AND reason = 'tug4_recipient'
				)`, tx.ID).Scan(&alreadySigned).Error; err != nil {
				return err
			}
			if alreadySigned {
				return recipientSigningError{status: http.StatusConflict, message: "Tanda tangan penerima TUG-4 sudah tercatat."}
			}
		}

		var recipientID uuid.UUID
		if request.RecipientID != "" {
			recipientID, err = uuid.Parse(request.RecipientID)
			if err != nil {
				return recipientSigningError{status: http.StatusBadRequest, message: "Profil penerima tidak valid."}
			}
			var recipient struct {
				ID uuid.UUID `gorm:"column:id"`
			}
			err = dbTx.Table("recipients").Select("id").
				Where("id = ? AND phone_e164 = ? AND is_active", recipientID, phone).
				First(&recipient).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return recipientSigningError{status: http.StatusBadRequest, message: "Profil penerima tidak ditemukan untuk nomor terverifikasi."}
			}
			if err != nil {
				return err
			}
			recipientID = recipient.ID
			var profile struct {
				FullName string `gorm:"column:full_name"`
			}
			if err := dbTx.Table("recipients").Select("full_name").Where("id = ?", recipientID).First(&profile).Error; err != nil {
				return err
			}
			fullName = strings.TrimSpace(profile.FullName)
		} else {
			var duplicate struct {
				ID uuid.UUID `gorm:"column:id"`
			}
			err := dbTx.Table("recipients").Select("id").
				Where("phone_e164 = ? AND lower(full_name) = lower(?) AND is_active", phone, fullName).
				First(&duplicate).Error
			if err == nil {
				return recipientSigningError{status: http.StatusConflict, message: "Profil penerima sudah terdaftar. Pilih profil yang tersedia."}
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			recipientID = uuid.New()
			if err := dbTx.Table("recipients").Create(map[string]interface{}{
				"id": recipientID, "full_name": fullName, "phone_e164": phone,
				"is_active": true, "created_at": now, "updated_at": now,
			}).Error; err != nil {
				return err
			}
		}

		var workplace struct {
			ID        uuid.UUID `gorm:"column:id"`
			RoleTitle string    `gorm:"column:role_title"`
		}
		workplaceFilter := map[string]interface{}{
			"recipient_id": recipientID,
			"is_active":    true,
		}
		if targetNow.Type == "WAREHOUSE" {
			workplaceFilter["warehouse_location_id"] = workplaceID
		} else {
			workplaceFilter["operational_unit_id"] = workplaceID
		}
		err = dbTx.Table("recipient_workplaces").
			Where(workplaceFilter).Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&workplace).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			workplace.ID = uuid.New()
			values := map[string]interface{}{
				"id": workplace.ID, "recipient_id": recipientID, "role_title": roleTitle,
				"is_active": true, "created_at": now,
			}
			if targetNow.Type == "WAREHOUSE" {
				values["warehouse_location_id"] = workplaceID
			} else {
				values["operational_unit_id"] = workplaceID
			}
			if err := dbTx.Table("recipient_workplaces").Create(values).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			if err := dbTx.Table("recipient_workplaces").
				Where("id = ?", workplace.ID).
				Update("role_title", roleTitle).Error; err != nil {
				return err
			}
		}

		if err := writeRecipientSignaturePlaceholder(absolutePath); err != nil {
			return err
		}
		fileCreated = true
		signedAt := time.Now().UTC()
		signatureValues := map[string]interface{}{
			"id": signatureID, "transaction_id": tx.ID, "session_id": lockedSession.ID,
			"recipient_id": recipientID, "recipient_workplace_id": workplace.ID,
			"signature_reference": reference, "signer_name_snapshot": fullName,
			"signer_role_title_snapshot": roleTitle, "workplace_name_snapshot": selectedWorkplace.Label,
			"workplace_type":      request.WorkplaceType,
			"phone_e164_snapshot": phone, "consent_text_snapshot": h.options.ConsentText,
			"signed_at": signedAt, "created_at": signedAt,
		}
		if request.WorkplaceType == "WAREHOUSE_LOCATION" {
			signatureValues["warehouse_location_id"] = workplaceID
		} else {
			signatureValues["operational_unit_id"] = workplaceID
		}
		if err := dbTx.Table("transaction_recipient_signatures").Create(signatureValues).Error; err != nil {
			return err
		}
		if isTUG34VersionTwo(&tx) && lockedSession.WorkflowStage == "tug4_recipient" {
			newJSON, _ := json.Marshal(map[string]interface{}{
				"actor_type":          "external_recipient",
				"recipient_id":        recipientID,
				"signer_name":         fullName,
				"role_title":          roleTitle,
				"workplace_name":      targetNow.Label,
				"signature_reference": reference,
				"workflow_stage":      "tug4_recipient",
				"status":              tx.Status,
			})
			reason := "tug4_recipient"
			audit := model.TransactionAuditEvent{
				ID: uuid.New(), TransactionID: tx.ID, EventType: "SIGNED",
				Reason: &reason, PreviousValues: stringPointer("{}"),
				NewValues: stringPointer(string(newJSON)), CreatedAt: signedAt,
			}
			if err := dbTx.Create(&audit).Error; err != nil {
				return err
			}
			if err := dbTx.Model(&recipientSigningSession{}).Where("id = ?", lockedSession.ID).
				Updates(map[string]interface{}{
					"consumed_at": signedAt, "is_active": false,
					"token_ciphertext": []byte{}, "otp_hash": nil,
					"otp_expires_at": nil,
				}).Error; err != nil {
				return err
			}
			responseStatus = http.StatusOK
			responseMessage = "Tanda tangan penerima TUG-4 berhasil dicatat."
			return nil
		}
		if lockedSession.WorkflowStage != "recipient" {
			return recipientSigningError{status: http.StatusConflict, message: "Tahap tanda tangan pada tautan sudah berubah."}
		}
		stageColumn := "tug8_workflow_stage"
		if isTUG9VersionTwo(&tx) || isTUG34VersionTwo(&tx) {
			stageColumn = "tug9_workflow_stage"
		}
		updates := map[string]interface{}{
			"sig_recipient_url":        reference,
			stageColumn:                "approval",
			"updated_at":               signedAt,
			"correction_stage":         nil,
			"correction_resume_status": nil,
		}
		if tx.Status == "NEEDS_CORRECTION" {
			updates["correction_stage"] = "approval"
			updates["correction_resume_status"] = "DRAFT"
		}
		update := dbTx.Model(&model.Transaction{}).
			Where("id = ? AND sig_recipient_url IS NULL", tx.ID).
			Updates(updates)
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return recipientSigningError{status: http.StatusConflict, message: "Tahap penerima sudah berubah. Muat ulang dokumen."}
		}
		previousJSON, _ := json.Marshal(map[string]interface{}{
			"workflow_stage": "recipient", "status": tx.Status,
		})
		newJSON, _ := json.Marshal(map[string]interface{}{
			"actor_type": "external_recipient", "recipient_id": recipientID,
			"signer_name": fullName, "role_title": roleTitle,
			"workplace_name": targetNow.Label, "signature_reference": reference,
			"workflow_stage": "approval", "status": tx.Status,
		})
		previous, next := string(previousJSON), string(newJSON)
		audit := model.TransactionAuditEvent{
			ID: uuid.New(), TransactionID: tx.ID, EventType: "SIGNED",
			Reason: stringPointer("recipient"), PreviousValues: &previous, NewValues: &next,
			CreatedAt: signedAt,
		}
		if err := dbTx.Create(&audit).Error; err != nil {
			return err
		}
		if err := dbTx.Model(&recipientSigningSession{}).Where("id = ?", lockedSession.ID).
			Updates(map[string]interface{}{
				"consumed_at": signedAt, "is_active": false,
				"token_ciphertext": []byte{}, "otp_hash": nil,
				"otp_expires_at": nil,
			}).Error; err != nil {
			return err
		}
		responseStatus = http.StatusOK
		responseMessage = "Tanda tangan penerima berhasil dicatat."
		return nil
	})
	if err != nil {
		if fileCreated {
			_ = os.Remove(absolutePath)
		}
		h.writeWorkflowError(c, err)
		return
	}
	invalidateAfterWrite()
	if session.WorkflowStage == "tug4_recipient" && h.transactions != nil {
		complete, err := h.transactions.tug34SecondarySignaturesComplete(session.TransactionID)
		if err != nil {
			_ = c.Error(err)
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Tanda tangan tercatat, tetapi progres TUG-4 belum dapat dibaca."})
			return
		}
		if complete {
			responseMessage = "Tanda tangan TUG-4 lengkap. Manager dapat menerbitkan PDF TUG-4."
		}
	}
	c.JSON(responseStatus, gin.H{"success": true, "message": responseMessage})
}
