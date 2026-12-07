package recipientsigning

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"strings"
	"unicode"
)

const (
	TokenSize         = 32
	MinimumSecretSize = 32
)

func ValidToken(token string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	return err == nil && len(raw) == TokenSize
}

func PhoneHash(secret, phone string) (string, error) {
	key, err := secretKey(secret)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("phone:" + phone))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func OTPHash(secret string, sessionID, code string) (string, error) {
	key, err := secretKey(secret)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("otp:" + sessionID + ":" + code))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func NewOTP() (string, error) {
	value, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("generate recipient OTP: %w", err)
	}
	return fmt.Sprintf("%06d", value.Int64()), nil
}

func EncryptToken(secret, token string) ([]byte, error) {
	if !ValidToken(token) {
		return nil, fmt.Errorf("recipient token is invalid")
	}
	key, err := secretKey(secret)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("initialize recipient token encryption: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("initialize recipient token encryption: %w", err)
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate recipient token encryption nonce: %w", err)
	}
	return aead.Seal(nonce, nonce, []byte(token), nil), nil
}

func DecryptToken(secret string, ciphertext []byte) (string, error) {
	key, err := secretKey(secret)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("initialize recipient token decryption: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("initialize recipient token decryption: %w", err)
	}
	if len(ciphertext) < aead.NonceSize() {
		return "", fmt.Errorf("recipient token ciphertext is invalid")
	}
	nonce, encrypted := ciphertext[:aead.NonceSize()], ciphertext[aead.NonceSize():]
	plaintext, err := aead.Open(nil, nonce, encrypted, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt recipient token: %w", err)
	}
	token := string(plaintext)
	if !ValidToken(token) {
		return "", fmt.Errorf("decrypted recipient token is invalid")
	}
	return token, nil
}

func NormalizePhone(value string) (string, error) {
	var normalized strings.Builder
	for _, char := range strings.TrimSpace(value) {
		switch {
		case char == '+' && normalized.Len() == 0:
			normalized.WriteRune(char)
		case unicode.IsDigit(char) && char <= '9':
			normalized.WriteRune(char)
		case unicode.IsSpace(char) || char == '-' || char == '(' || char == ')' || char == '.':
		default:
			return "", fmt.Errorf("phone number must use international E.164 format")
		}
	}
	phone := normalized.String()
	if !strings.HasPrefix(phone, "+") || len(phone) < 9 || len(phone) > 16 {
		return "", fmt.Errorf("phone number must use international E.164 format")
	}
	for _, digit := range phone[1:] {
		if digit < '0' || digit > '9' {
			return "", fmt.Errorf("phone number must use international E.164 format")
		}
	}
	return phone, nil
}

func SigningURL(baseURL, token string) (string, error) {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return "", fmt.Errorf("PUBLIC_RECIPIENT_SIGNING_BASE_URL is required")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return "", fmt.Errorf("parse recipient signing base URL: %w", err)
	}
	if !validHTTPURL(parsed) || parsed.Path != "" && parsed.Path != "/" ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("PUBLIC_RECIPIENT_SIGNING_BASE_URL must be an absolute origin URL")
	}
	if parsed.Scheme != "https" && !isAllowedDevelopmentHost(parsed.Hostname()) {
		return "", fmt.Errorf("PUBLIC_RECIPIENT_SIGNING_BASE_URL must use HTTPS")
	}
	if !ValidToken(token) {
		return "", fmt.Errorf("recipient signing token is invalid")
	}
	return strings.TrimRight(parsed.String(), "/") + "/recipient/sign/#" + token, nil
}

func ValidateWebhookURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !validHTTPURL(parsed) || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("recipient OTP webhook URL must be an absolute HTTPS URL")
	}
	if parsed.Scheme != "https" && !isAllowedDevelopmentHost(parsed.Hostname()) {
		return fmt.Errorf("recipient OTP webhook URL must use HTTPS")
	}
	return nil
}

func validHTTPURL(parsed *url.URL) bool {
	return parsed != nil &&
		(parsed.Scheme == "https" || parsed.Scheme == "http") &&
		parsed.Host != "" &&
		parsed.User == nil &&
		!strings.Contains(parsed.Host, "*")
}

func secretKey(secret string) ([]byte, error) {
	if len(secret) < MinimumSecretSize {
		return nil, fmt.Errorf("RECIPIENT_SIGNING_SECRET must contain at least 32 bytes")
	}
	sum := sha256.Sum256([]byte(secret))
	return sum[:], nil
}

func isAllowedDevelopmentHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate()
}
