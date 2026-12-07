package recipientsigning

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type OTPDelivery interface {
	SendOTP(ctx context.Context, destination, code, idempotencyKey string) error
}

type WebhookOTPDelivery struct {
	url    string
	token  string
	client *http.Client
}

func NewWebhookOTPDelivery(rawURL, token string) (*WebhookOTPDelivery, error) {
	if err := ValidateWebhookURL(rawURL); err != nil {
		return nil, err
	}
	if strings.TrimSpace(token) == "" {
		return nil, fmt.Errorf("RECIPIENT_OTP_WEBHOOK_TOKEN is required")
	}
	return &WebhookOTPDelivery{
		url:   strings.TrimSpace(rawURL),
		token: strings.TrimSpace(token),
		client: &http.Client{
			Timeout: 8 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (d *WebhookOTPDelivery) SendOTP(ctx context.Context, destination, code, idempotencyKey string) error {
	otpMessage := "Kode OTP verifikasi tanda tangan penerima LETS GO adalah " + code + ". Berlaku 5 menit. Jangan berikan kode ini kepada siapapun."

	// Format nomor untuk WhaCenter (misal +628... menjadi 08... atau 628...)
	formattedNumber := strings.TrimPrefix(destination, "+")

	// Payload kompatibel WhaCenter sekaligus webhook generic
	payload, err := json.Marshal(map[string]interface{}{
		"device_id": d.token, // Device ID WhaCenter disimpan di RECIPIENT_OTP_WEBHOOK_TOKEN
		"number":    formattedNumber,
		"message":   otpMessage,
		// Generic fallback
		"destination": destination,
		"code":        code,
	})
	if err != nil {
		return fmt.Errorf("encode recipient OTP request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, d.url, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("create recipient OTP request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", idempotencyKey)
	if d.token != "" && !strings.Contains(d.url, "whacenter") {
		request.Header.Set("Authorization", "Bearer "+d.token)
	}
	response, err := d.client.Do(request)
	if err != nil {
		return fmt.Errorf("send recipient OTP through webhook: %w", err)
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("recipient OTP webhook returned HTTP %d", response.StatusCode)
	}
	return nil
}
