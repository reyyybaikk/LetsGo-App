package handler

import (
	"embed"
	"strings"
	"time"

	"letsgo-backend-go/internal/recipientsigning"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	recipientSigningLinkTTL  = 24 * time.Hour
	recipientOTPExpiry       = 5 * time.Minute
	recipientOTPResendDelay  = time.Minute
	recipientOTPSendLimit    = 5
	recipientOTPAttemptLimit = 5
)

//go:embed templates/recipient_signing.html templates/recipient_signing.js
var recipientSigningTemplateFS embed.FS

type RecipientSigningOptions struct {
	BaseURL      string
	Secret       string
	WebhookURL   string
	WebhookToken string
	ConsentText  string
}

type RecipientSigningHandler struct {
	db           *gorm.DB
	transactions *TransactionHandler
	options      RecipientSigningOptions
	delivery     recipientsigning.OTPDelivery
	configError  error
}

type recipientSigningSession struct {
	ID                 uuid.UUID  `gorm:"column:id"`
	TransactionID      uuid.UUID  `gorm:"column:transaction_id"`
	WorkflowStage      string     `gorm:"column:workflow_stage"`
	TokenHash          string     `gorm:"column:token_hash"`
	TokenCiphertext    []byte     `gorm:"column:token_ciphertext"`
	RecipientPhoneHash string     `gorm:"column:recipient_phone_hash"`
	OTPHash            *string    `gorm:"column:otp_hash"`
	OTPRequestedAt     *time.Time `gorm:"column:otp_requested_at"`
	OTPExpiresAt       *time.Time `gorm:"column:otp_expires_at"`
	OTPVerifiedAt      *time.Time `gorm:"column:otp_verified_at"`
	OTPAttemptCount    int        `gorm:"column:otp_attempt_count"`
	OTPSendCount       int        `gorm:"column:otp_send_count"`
	ExpiresAt          time.Time  `gorm:"column:expires_at"`
	ConsumedAt         *time.Time `gorm:"column:consumed_at"`
	RevokedAt          *time.Time `gorm:"column:revoked_at"`
	IsActive           bool       `gorm:"column:is_active"`
}

type recipientSigningTarget struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Label string `json:"label"`
}

type recipientProfileOption struct {
	ID                   string `json:"id"`
	FullName             string `json:"full_name"`
	RoleTitle            string `json:"role_title"`
	RecipientWorkplaceID string `json:"recipient_workplace_id,omitempty"`
}

type recipientWorkplaceOption struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Label string `json:"label"`
}

type recipientSigningError struct {
	status  int
	message string
}

func (e recipientSigningError) Error() string { return e.message }

func NewRecipientSigningHandler(
	db *gorm.DB,
	transactions *TransactionHandler,
	options RecipientSigningOptions,
) *RecipientSigningHandler {
	handler := &RecipientSigningHandler{
		db:           db,
		transactions: transactions,
		options:      options,
	}
	if strings.TrimSpace(options.WebhookURL) != "" {
		delivery, err := recipientsigning.NewWebhookOTPDelivery(options.WebhookURL, options.WebhookToken)
		if err != nil {
			handler.configError = err
		} else {
			handler.delivery = delivery
		}
	}
	return handler
}
