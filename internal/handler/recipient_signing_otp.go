package handler

import (
	"crypto/subtle"
	"fmt"
	"net/http"
	"time"

	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/internal/recipientsigning"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (h *RecipientSigningHandler) Context(c *gin.Context) {
	if err := h.ready(); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": err.Error()})
		return
	}
	session, status := h.loadSession(c, false)
	if status != 0 {
		h.writeSessionError(c, status)
		return
	}
	var tx model.Transaction
	if err := h.db.First(&tx, "id = ?", session.TransactionID).Error; err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Data dokumen belum dapat dimuat."})
		return
	}
	target, err := h.workflowTarget(&tx)
	if err != nil {
		h.writeWorkflowError(c, err)
		return
	}
	workplaces, err := h.workplaceOptions(&tx)
	if err != nil {
		h.writeWorkflowError(c, err)
		return
	}
	if len(workplaces) == 0 {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "Lokasi/unit tujuan belum tersedia di master data."})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"document": gin.H{
			"doc_number": tx.DocNumber,
			"doc_type":   tx.DocType,
		},
		"target":       target,
		"workplaces":   workplaces,
		"consent_text": h.options.ConsentText,
	})
}

func (h *RecipientSigningHandler) RequestOTP(c *gin.Context) {
	if err := h.ready(); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": err.Error()})
		return
	}
	var request struct {
		Phone string `json:"phone" binding:"required"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Nomor telepon undangan wajib diisi."})
		return
	}
	phone, err := recipientsigning.NormalizePhone(request.Phone)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Nomor telepon tidak valid."})
		return
	}
	session, status := h.loadSession(c, false)
	if status != 0 {
		h.writeSessionError(c, status)
		return
	}
	phoneHash, _ := recipientsigning.PhoneHash(h.options.Secret, phone)
	if !constantTimeStringEqual(phoneHash, session.RecipientPhoneHash) {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Jika nomor sesuai dengan undangan, kode OTP akan dikirim.",
		})
		return
	}
	if _, err := h.workflowTargetForSession(session); err != nil {
		h.writeWorkflowError(c, err)
		return
	}

	code, err := recipientsigning.NewOTP()
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Kode OTP belum dapat dibuat."})
		return
	}
	otpHash, err := recipientsigning.OTPHash(h.options.Secret, session.ID.String(), code)
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Kode OTP belum dapat dibuat."})
		return
	}
	now := time.Now().UTC()
	nextSendCount := 0
	var throttled bool
	var retryAfter int
	var stateErr error
	err = h.db.Transaction(func(dbTx *gorm.DB) error {
		var locked recipientSigningSession
		if err := dbTx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ?", session.ID).First(&locked).Error; err != nil {
			return err
		}
		if !sessionIsActive(&locked, now) {
			return recipientSigningError{status: http.StatusGone, message: "Tautan tanda tangan sudah tidak berlaku."}
		}
		if !constantTimeStringEqual(phoneHash, locked.RecipientPhoneHash) {
			return recipientSigningError{status: http.StatusBadRequest, message: "Nomor telepon tidak cocok dengan undangan."}
		}
		if locked.OTPSendCount >= recipientOTPSendLimit {
			throttled = true
			retryAfter = int(recipientSigningLinkTTL.Seconds())
			return nil
		}
		if locked.OTPRequestedAt != nil && now.Sub(*locked.OTPRequestedAt) < recipientOTPResendDelay {
			throttled = true
			retryAfter = int((recipientOTPResendDelay - now.Sub(*locked.OTPRequestedAt)).Seconds()) + 1
			return nil
		}
		nextSendCount = locked.OTPSendCount + 1
		result := dbTx.Model(&recipientSigningSession{}).
			Where("id = ? AND is_active", locked.ID).
			Updates(map[string]interface{}{
				"otp_hash":          otpHash,
				"otp_requested_at":  now,
				"otp_expires_at":    now.Add(recipientOTPExpiry),
				"otp_verified_at":   nil,
				"otp_attempt_count": 0,
				"otp_send_count":    nextSendCount,
			})
		stateErr = result.Error
		return result.Error
	})
	if err != nil {
		h.writeWorkflowError(c, err)
		return
	}
	if throttled {
		if retryAfter < 1 {
			retryAfter = 1
		}
		c.Header("Retry-After", fmt.Sprint(retryAfter))
		c.JSON(http.StatusTooManyRequests, gin.H{"success": false, "message": "Permintaan OTP terlalu sering. Coba lagi nanti."})
		return
	}
	if stateErr != nil {
		_ = c.Error(stateErr)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Permintaan OTP belum dapat diproses."})
		return
	}
	if err := h.delivery.SendOTP(c.Request.Context(), phone, code, session.ID.String()+":"+fmt.Sprint(nextSendCount)); err != nil {
		if clearErr := h.db.Model(&recipientSigningSession{}).
			Where("id = ? AND otp_hash = ?", session.ID, otpHash).
			Updates(map[string]interface{}{"otp_hash": nil, "otp_expires_at": nil}).Error; clearErr != nil {
			_ = c.Error(clearErr)
		}
		_ = c.Error(err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "Pengiriman OTP gagal. Coba lagi setelah jeda pengiriman."})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Jika nomor sesuai dengan undangan, kode OTP akan dikirim.",
	})
}

func (h *RecipientSigningHandler) VerifyOTP(c *gin.Context) {
	if err := h.ready(); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": err.Error()})
		return
	}
	var request struct {
		Phone string `json:"phone" binding:"required"`
		Code  string `json:"code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&request); err != nil || len(request.Code) != 6 || !onlyDigits(request.Code) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Masukkan nomor telepon dan kode OTP 6 digit."})
		return
	}
	phone, err := recipientsigning.NormalizePhone(request.Phone)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Nomor telepon tidak valid."})
		return
	}
	session, status := h.loadSession(c, false)
	if status != 0 {
		h.writeSessionError(c, status)
		return
	}
	phoneHash, _ := recipientsigning.PhoneHash(h.options.Secret, phone)
	providedHash, _ := recipientsigning.OTPHash(h.options.Secret, session.ID.String(), request.Code)
	now := time.Now().UTC()
	var responseStatus int
	var responseMessage string
	err = h.db.Transaction(func(dbTx *gorm.DB) error {
		var locked recipientSigningSession
		if err := dbTx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ?", session.ID).First(&locked).Error; err != nil {
			return err
		}
		if !sessionIsActive(&locked, now) {
			return recipientSigningError{status: http.StatusGone, message: "Tautan tanda tangan sudah tidak berlaku."}
		}
		if locked.OTPAttemptCount >= recipientOTPAttemptLimit {
			return recipientSigningError{status: http.StatusTooManyRequests, message: "Batas percobaan OTP tercapai."}
		}
		if locked.OTPHash == nil || locked.OTPExpiresAt == nil || now.After(*locked.OTPExpiresAt) {
			return recipientSigningError{status: http.StatusGone, message: "Kode OTP sudah kedaluwarsa. Minta kode baru."}
		}
		if !constantTimeStringEqual(phoneHash, locked.RecipientPhoneHash) ||
			subtle.ConstantTimeCompare([]byte(*locked.OTPHash), []byte(providedHash)) != 1 {
			nextAttempt := locked.OTPAttemptCount + 1
			updates := map[string]interface{}{"otp_attempt_count": nextAttempt}
			if nextAttempt >= recipientOTPAttemptLimit {
				updates["otp_hash"] = nil
			}
			if err := dbTx.Model(&recipientSigningSession{}).Where("id = ?", locked.ID).Updates(updates).Error; err != nil {
				return err
			}
			responseStatus = http.StatusBadRequest
			responseMessage = "Nomor telepon atau kode OTP tidak sesuai."
			return nil
		}
		if _, err := h.workflowTargetForSession(&locked); err != nil {
			return err
		}
		return dbTx.Model(&recipientSigningSession{}).
			Where("id = ? AND is_active", locked.ID).
			Updates(map[string]interface{}{
				"otp_verified_at": now,
				"otp_hash":        nil,
			}).Error
	})
	if err != nil {
		h.writeWorkflowError(c, err)
		return
	}
	if responseStatus != 0 {
		c.JSON(responseStatus, gin.H{"success": false, "message": responseMessage})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Nomor telepon berhasil diverifikasi."})
}

func (h *RecipientSigningHandler) Profiles(c *gin.Context) {
	if err := h.ready(); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": err.Error()})
		return
	}
	var request struct {
		Phone         string `json:"phone" binding:"required"`
		WorkplaceType string `json:"workplace_type" binding:"required"`
		WorkplaceID   string `json:"workplace_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Nomor telepon wajib diisi."})
		return
	}
	phone, err := recipientsigning.NormalizePhone(request.Phone)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Nomor telepon tidak valid."})
		return
	}
	session, status := h.loadVerifiedSession(c, phone)
	if status != 0 {
		h.writeSessionError(c, status)
		return
	}
	workplaceID, parseErr := uuid.Parse(request.WorkplaceID)
	options, optionErr := h.workplaceOptionsForSession(session)
	if optionErr != nil {
		h.writeWorkflowError(c, optionErr)
		return
	}
	selectedWorkplace, allowed := findWorkplaceOption(options, request.WorkplaceType, workplaceID)
	if parseErr != nil || !allowed {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Tempat kerja harus dipilih dari tujuan transaksi."})
		return
	}
	request.WorkplaceType = selectedWorkplace.Type
	var profiles []recipientProfileOption
	query := `
		SELECT recipient.id,
		       recipient.full_name,
		       COALESCE(workplace.role_title, '') AS role_title,
		       COALESCE(workplace.id::text, '') AS recipient_workplace_id
		FROM public.recipients AS recipient
		LEFT JOIN public.recipient_workplaces AS workplace
		  ON workplace.recipient_id = recipient.id
		 AND workplace.is_active
		  AND CASE WHEN ? = 'WAREHOUSE_LOCATION'
		           THEN workplace.warehouse_location_id = ?::uuid
		          ELSE workplace.operational_unit_id = ?::uuid END
		WHERE recipient.phone_e164 = ?
		  AND recipient.is_active
		ORDER BY recipient.full_name, recipient.id`
	if err := h.db.Raw(query, request.WorkplaceType, workplaceID, workplaceID, phone).Scan(&profiles).Error; err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Data penerima belum dapat dimuat."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "profiles": profiles})
}
