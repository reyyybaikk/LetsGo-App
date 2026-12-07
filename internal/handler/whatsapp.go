package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"letsgo-backend-go/internal/model"

	"github.com/gin-gonic/gin"
)

const whacenterSendURL = "https://app.whacenter.com/api/send"

type WhatsAppConfig struct {
	DeviceID  string
	Recipient string
}

type whacenterClient struct {
	deviceID  string
	recipient string
	endpoint  string
	client    *http.Client
}

func newWhacenterClient(config WhatsAppConfig) *whacenterClient {
	return &whacenterClient{
		deviceID:  strings.TrimSpace(config.DeviceID),
		recipient: strings.TrimSpace(config.Recipient),
		endpoint:  whacenterSendURL,
		client:    &http.Client{Timeout: 15 * time.Second},
	}
}

func (client *whacenterClient) send(ctx context.Context, message string) error {
	if client == nil || client.deviceID == "" {
		return errors.New("WHACENTER_DEVICE_ID belum dikonfigurasi")
	}
	recipient := strings.TrimPrefix(strings.TrimSpace(client.recipient), "+")
	if recipient == "" {
		return errors.New("WHACENTER_RECIPIENT belum dikonfigurasi")
	}
	for _, char := range recipient {
		if char < '0' || char > '9' {
			return errors.New("WHACENTER_RECIPIENT harus berupa nomor telepon internasional")
		}
	}
	if strings.TrimSpace(message) == "" {
		return errors.New("pesan WhatsApp tidak boleh kosong")
	}

	form := url.Values{
		"device_id": {client.deviceID},
		"number":    {recipient},
		"message":   {message},
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, client.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("gagal membuat permintaan Whacenter: %w", err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	response, err := client.client.Do(request)
	if err != nil {
		return fmt.Errorf("gagal mengirim WhatsApp melalui Whacenter: %w", err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(io.LimitReader(response.Body, 4096))
	if err != nil {
		return fmt.Errorf("gagal membaca respons Whacenter: %w", err)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("Whacenter menolak pesan (HTTP %d)", response.StatusCode)
	}
	if whacenterResponseRejected(body) {
		return errors.New("Whacenter melaporkan pengiriman gagal")
	}
	return nil
}

func whacenterResponseRejected(body []byte) bool {
	var response struct {
		Success *bool           `json:"success"`
		Status  json.RawMessage `json:"status"`
		Error   json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return false
	}
	if response.Success != nil && !*response.Success {
		return true
	}
	var statusString string
	if err := json.Unmarshal(response.Status, &statusString); err == nil {
		switch strings.ToLower(strings.TrimSpace(statusString)) {
		case "false", "error", "failed", "failure":
			return true
		}
	}
	var statusBool bool
	if err := json.Unmarshal(response.Status, &statusBool); err == nil && !statusBool {
		return true
	}
	var errorString string
	return json.Unmarshal(response.Error, &errorString) == nil && strings.TrimSpace(errorString) != ""
}

func (h *TransactionHandler) notifyTUG34Publication(
	c *gin.Context,
	tx *model.Transaction,
	tug4Reference string,
	tug3Reference string,
	result map[string]interface{},
) error {
	if tx.WaLastSentAt != nil {
		result["wa_notification_status"] = "SENT"
		result["wa_last_sent_at"] = tx.WaLastSentAt
		return nil
	}

	ctx := context.Background()
	if c != nil && c.Request != nil {
		ctx = c.Request.Context()
	}
	docNumber := ""
	if tx.DocNumber != nil {
		docNumber = strings.TrimSpace(*tx.DocNumber)
	}
	message := fmt.Sprintf("Dokumen penerimaan barang No. %s (TUG-3 dan TUG-4) telah terbit. Silakan buka aplikasi untuk melihat dokumen.", docNumber)

	var sendErr error
	if tug3Reference == "" || tug4Reference == "" {
		sendErr = errors.New("PDF TUG-3 atau TUG-4 belum tersedia")
	} else if h.whacenter == nil {
		sendErr = errors.New("integrasi Whacenter belum dikonfigurasi")
	} else {
		sendErr = h.whacenter.send(ctx, message)
	}

	status := "FAILED"
	updates := map[string]interface{}{"wa_notification_status": status}
	var sentAt time.Time
	if sendErr == nil {
		status = "SENT"
		sentAt = time.Now().UTC()
		updates["wa_notification_status"] = status
		updates["wa_last_sent_at"] = sentAt
	}
	if err := h.db.Model(&model.Transaction{}).Where("id = ?", tx.ID).Updates(updates).Error; err != nil {
		return fmt.Errorf("PDF TUG-3/4 terbit, tetapi status WhatsApp gagal disimpan: %w", err)
	}

	result["wa_notification_status"] = status
	if sendErr != nil {
		result["whatsapp_notification_error"] = sendErr.Error()
		slog.Error("TUG-3/4 WhatsApp notification failed", "transaction_id", tx.ID, "error", sendErr)
		return nil
	}
	result["wa_last_sent_at"] = sentAt
	return nil
}
