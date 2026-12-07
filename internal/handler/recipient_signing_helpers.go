package handler

import (
	"bytes"
	"crypto/subtle"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
)

func writeRecipientSignaturePlaceholder(path string) error {
	if path == "" {
		return fmt.Errorf("signature reference is invalid")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("prepare external recipient signature storage: %w", err)
	}
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		return fmt.Errorf("encode external recipient signature confirmation: %w", err)
	}
	if err := os.WriteFile(path, data.Bytes(), 0o600); err != nil {
		return fmt.Errorf("write external recipient signature confirmation: %w", err)
	}
	return nil
}

func constantTimeStringEqual(left, right string) bool {
	return len(left) == len(right) && subtle.ConstantTimeCompare([]byte(left), []byte(right)) == 1
}

func onlyDigits(value string) bool {
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func stringPointer(value string) *string { return &value }
