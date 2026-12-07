package handler

import (
	"encoding/json"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// requestBaseURL menyusun URL dasar absolut dari permintaan yang sedang
// diproses. Dipakai untuk mengubah referensi berkas menjadi tautan yang dapat
// dibuka langsung oleh aplikasi Android.
func requestBaseURL(c *gin.Context) string {
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	// Di belakang reverse proxy (mis. Render.com) skema asli dikirim lewat header.
	if proto := c.GetHeader("X-Forwarded-Proto"); proto != "" {
		scheme = strings.ToLower(strings.TrimSpace(proto))
	}
	return scheme + "://" + c.Request.Host
}

// uuidPtr mengubah string menjadi *uuid.UUID, mengembalikan nil bila kosong
// atau tidak valid.
func uuidPtr(value *string) *uuid.UUID {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	parsed, err := uuid.Parse(trimmed)
	if err != nil {
		return nil
	}
	return &parsed
}

// uuidFromString mengubah string menjadi *uuid.UUID.
func uuidFromString(value string) *uuid.UUID {
	return uuidPtr(&value)
}

// trimmedPtr mengembalikan pointer ke string yang sudah dipangkas, atau nil
// bila hasilnya kosong.
func trimmedPtr(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// toMap mengubah struct menjadi map[string]interface{} melalui JSON agar field
// yang sama dengan respons API dapat ditambah atau diubah setelahnya.
func toMap(value interface{}) map[string]interface{} {
	raw, err := json.Marshal(value)
	if err != nil {
		return map[string]interface{}{}
	}
	out := map[string]interface{}{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]interface{}{}
	}
	return out
}

// toMapSlice mengubah slice menjadi slice of map dengan cara yang sama.
func toMapSlice(value interface{}) []map[string]interface{} {
	raw, err := json.Marshal(value)
	if err != nil {
		return []map[string]interface{}{}
	}
	out := []map[string]interface{}{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return []map[string]interface{}{}
	}
	return out
}
