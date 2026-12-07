package documentverification

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

const tokenSize = 32

// GenerateToken returns a 256-bit cryptographically random URL-safe token.
func GenerateToken() (string, error) {
	random := make([]byte, tokenSize)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("generate document verification token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(random), nil
}

// HashToken returns the lowercase hexadecimal SHA-256 digest of a raw token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ValidToken reports whether token is a correctly encoded 256-bit token.
func ValidToken(token string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	return err == nil && len(raw) == tokenSize
}

// GenerateQRCode returns a PNG QR code for a verification URL.
func GenerateQRCode(verificationURL string) ([]byte, error) {
	if strings.TrimSpace(verificationURL) == "" {
		return nil, fmt.Errorf("verification URL is required")
	}
	png, err := qrcode.Encode(verificationURL, qrcode.High, 256)
	if err != nil {
		return nil, fmt.Errorf("generate document verification QR code: %w", err)
	}
	return png, nil
}

// HashFile returns the lowercase hexadecimal SHA-256 digest of a file.
func HashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open file for SHA-256: %w", err)
	}
	defer file.Close()

	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", fmt.Errorf("calculate file SHA-256: %w", err)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// VerificationURL builds a verification link from the canonical configured
// base URL. It never trusts a request Host header.
func VerificationURL(baseURL, token string) (string, error) {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return "", fmt.Errorf("PUBLIC_VERIFICATION_BASE_URL is required")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return "", fmt.Errorf("parse verification base URL: %w", err)
	}
	if (parsed.Scheme != "https" && parsed.Scheme != "http") ||
		parsed.Host == "" ||
		parsed.User != nil ||
		parsed.RawQuery != "" ||
		parsed.Fragment != "" {
		return "", fmt.Errorf("PUBLIC_VERIFICATION_BASE_URL must be an absolute HTTP(S) URL without credentials, query, or fragment")
	}
	if token == "" {
		return "", fmt.Errorf("verification token is required")
	}

	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/verify/" + url.PathEscape(token)
	return parsed.String(), nil
}
