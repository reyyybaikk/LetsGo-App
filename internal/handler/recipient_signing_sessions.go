package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"letsgo-backend-go/internal/documentverification"
	"letsgo-backend-go/internal/recipientsigning"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (h *RecipientSigningHandler) ready() error {
	if h.configError != nil {
		return fmt.Errorf("konfigurasi pengiriman OTP belum valid")
	}
	if len(h.options.Secret) < recipientsigning.MinimumSecretSize {
		return fmt.Errorf("RECIPIENT_SIGNING_SECRET belum disetel dengan minimal 32 byte")
	}
	if _, err := recipientsigning.SigningURL(h.options.BaseURL, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"); err != nil {
		return fmt.Errorf("PUBLIC_RECIPIENT_SIGNING_BASE_URL belum disetel dengan benar")
	}
	if h.delivery == nil {
		return fmt.Errorf("RECIPIENT_OTP_WEBHOOK_URL belum dikonfigurasi")
	}
	if strings.TrimSpace(h.options.ConsentText) == "" {
		return fmt.Errorf("RECIPIENT_SIGNING_CONSENT_TEXT belum disetujui dan dikonfigurasi")
	}
	return nil
}

func (h *RecipientSigningHandler) loadSession(c *gin.Context, requireVerified bool) (*recipientSigningSession, int) {
	session, status := h.loadSessionRecord(c)
	if status != 0 {
		return nil, status
	}
	now := time.Now().UTC()
	if !sessionIsActive(session, now) {
		return nil, http.StatusGone
	}
	if requireVerified && (session.OTPVerifiedAt == nil || session.OTPExpiresAt == nil || now.After(*session.OTPExpiresAt)) {
		return nil, http.StatusForbidden
	}
	return session, 0
}

func (h *RecipientSigningHandler) loadSessionRecord(c *gin.Context) (*recipientSigningSession, int) {
	token := strings.TrimSpace(c.GetHeader("X-Recipient-Token"))
	if !recipientsigning.ValidToken(token) {
		return nil, http.StatusNotFound
	}
	var session recipientSigningSession
	err := h.db.Where("token_hash = ?", documentverification.HashToken(token)).First(&session).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, http.StatusNotFound
	}
	if err != nil {
		_ = c.Error(err)
		return nil, http.StatusInternalServerError
	}
	return &session, 0
}

func (h *RecipientSigningHandler) loadVerifiedSession(c *gin.Context, phone string) (*recipientSigningSession, int) {
	session, status := h.loadSession(c, true)
	if status != 0 {
		return nil, status
	}
	phoneHash, err := recipientsigning.PhoneHash(h.options.Secret, phone)
	if err != nil || !constantTimeStringEqual(phoneHash, session.RecipientPhoneHash) {
		return nil, http.StatusForbidden
	}
	return session, 0
}

func sessionIsActive(session *recipientSigningSession, now time.Time) bool {
	return session != nil && session.IsActive && session.ConsumedAt == nil &&
		session.RevokedAt == nil && now.Before(session.ExpiresAt)
}

func (h *RecipientSigningHandler) writeSessionError(c *gin.Context, status int) {
	message := "Tautan tanda tangan tidak valid."
	switch status {
	case http.StatusGone:
		message = "Tautan tanda tangan sudah tidak berlaku."
	case http.StatusForbidden:
		message = "Verifikasi OTP diperlukan atau sudah kedaluwarsa."
	case http.StatusInternalServerError:
		message = "Data tanda tangan belum dapat dimuat."
	}
	c.JSON(status, gin.H{"success": false, "message": message})
}

func (h *RecipientSigningHandler) writeWorkflowError(c *gin.Context, err error) {
	var signingErr recipientSigningError
	if errors.As(err, &signingErr) {
		c.JSON(signingErr.status, gin.H{"success": false, "message": signingErr.message})
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Transaksi atau tautan tanda tangan tidak ditemukan."})
		return
	}
	_ = c.Error(err)
	c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Proses tanda tangan belum dapat diselesaikan."})
}

func (h *RecipientSigningHandler) setSecurityHeaders(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Frame-Options", "DENY")
	c.Header("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
}
