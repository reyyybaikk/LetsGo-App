package config

import (
	"errors"
	"log"
	"net/url"
	"os"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Port                     string
	DatabaseURL              string
	SupabaseURL              string
	SupabaseServiceKey       string
	JWTSecret                string
	CorsOrigins              string
	TrustedProxies           string
	GinMode                  string
	RecipientSigningBaseURL  string
	RecipientSigningSecret   string
	RecipientOTPWebhookURL   string
	RecipientOTPWebhookToken string
	RecipientConsentText     string
	WhacenterDeviceID        string
	WhacenterRecipient       string
}

// LoadConfig memuat konfigurasi dari environment.
//
// JWT_SECRET wajib diisi dan tidak memiliki nilai bawaan: nilai bawaan yang
// tertanam di kode akan membuat token dapat dipalsukan siapa pun yang membaca
// repositori.
func LoadConfig() *Config {
	// Load .env jika ada (lokal development)
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Fatalf("Gagal memuat file .env: %v", err)
	}

	cfg := &Config{
		Port:                     getEnv("PORT", "5000"),
		DatabaseURL:              getEnv("DATABASE_URL", ""),
		SupabaseURL:              getEnv("SUPABASE_URL", ""),
		SupabaseServiceKey:       getEnv("SUPABASE_SERVICE_ROLE_KEY", ""),
		JWTSecret:                getEnv("JWT_SECRET", ""),
		CorsOrigins:              getEnv("CORS_ORIGINS", ""),
		TrustedProxies:           getEnv("TRUSTED_PROXIES", ""),
		GinMode:                  getEnv("GIN_MODE", "release"),
		RecipientSigningBaseURL:  getEnv("PUBLIC_RECIPIENT_SIGNING_BASE_URL", ""),
		RecipientSigningSecret:   getEnv("RECIPIENT_SIGNING_SECRET", ""),
		RecipientOTPWebhookURL:   getEnv("RECIPIENT_OTP_WEBHOOK_URL", ""),
		RecipientOTPWebhookToken: getEnv("RECIPIENT_OTP_WEBHOOK_TOKEN", ""),
		RecipientConsentText:     getEnv("RECIPIENT_SIGNING_CONSENT_TEXT", ""),
		WhacenterDeviceID:        getEnv("WHACENTER_DEVICE_ID", ""),
		WhacenterRecipient:       getEnv("WHACENTER_RECIPIENT", ""),
	}

	if cfg.JWTSecret == "" {
		log.Fatal("JWT_SECRET belum diset. Set variabel environment JWT_SECRET sebelum menjalankan server.")
	}
	if len(cfg.JWTSecret) < 32 {
		log.Println("WARNING: JWT_SECRET kurang dari 32 karakter. Gunakan nilai acak yang lebih panjang.")
	}
	if _, err := ParseCORSOrigins(cfg.CorsOrigins); err != nil {
		log.Fatalf("CORS_ORIGINS tidak valid: %v", err)
	}

	return cfg
}

func ParseCORSOrigins(raw string) ([]string, error) {
	origins := make([]string, 0)
	seen := make(map[string]struct{})
	for _, entry := range strings.Split(raw, ",") {
		origin := strings.TrimSpace(entry)
		if origin == "" {
			continue
		}
		parsed, err := url.Parse(origin)
		if err != nil {
			return nil, err
		}
		if (parsed.Scheme != "https" && parsed.Scheme != "http") ||
			parsed.Host == "" ||
			parsed.User != nil ||
			(parsed.Path != "" && parsed.Path != "/") ||
			parsed.RawQuery != "" ||
			parsed.Fragment != "" ||
			strings.Contains(parsed.Host, "*") {
			return nil, &invalidOriginError{origin: origin}
		}
		canonical := strings.TrimRight(origin, "/")
		if _, exists := seen[canonical]; exists {
			continue
		}
		seen[canonical] = struct{}{}
		origins = append(origins, canonical)
	}
	return origins, nil
}

type invalidOriginError struct {
	origin string
}

func (e *invalidOriginError) Error() string {
	return "origin harus berupa URL HTTP(S) spesifik tanpa path, query, fragment, kredensial, atau wildcard"
}

func getEnv(key, defaultVal string) string {
	val := os.Getenv(key)
	if val == "" {
		return defaultVal
	}
	return val
}
