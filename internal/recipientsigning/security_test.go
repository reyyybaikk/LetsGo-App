package recipientsigning

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func TestNormalizePhoneRequiresE164AndFormatsWhitespace(t *testing.T) {
	got, err := NormalizePhone(" +62 812-3456-7890 ")
	if err != nil {
		t.Fatal(err)
	}
	if got != "+6281234567890" {
		t.Fatalf("NormalizePhone() = %q", got)
	}
	for _, input := range []string{"081234567890", "+62abc", "+123", "+12345678901234567"} {
		if _, err := NormalizePhone(input); err == nil {
			t.Errorf("NormalizePhone(%q) succeeded, want error", input)
		}
	}
}

func TestTokenEncryptionRoundTripAndAuthenticatedCiphertext(t *testing.T) {
	token := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if !ValidToken(token) {
		t.Fatal("test token is invalid")
	}
	encrypted, err := EncryptToken(testSecret, token)
	if err != nil {
		t.Fatal(err)
	}
	decrypted, err := DecryptToken(testSecret, encrypted)
	if err != nil || decrypted != token {
		t.Fatalf("DecryptToken() = %q, %v", decrypted, err)
	}
	encrypted[len(encrypted)-1] ^= 1
	if _, err := DecryptToken(testSecret, encrypted); err == nil {
		t.Fatal("tampered ciphertext decrypted")
	}
}

func TestSigningURLUsesFragmentAndCanonicalOrigin(t *testing.T) {
	token := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	got, err := SigningURL("https://sign.example.com/", token)
	if err != nil {
		t.Fatal(err)
	}
	want := "https://sign.example.com/recipient/sign/#" + token
	if got != want {
		t.Fatalf("SigningURL() = %q, want %q", got, want)
	}
	for _, base := range []string{"", "https://example.com/path", "https://user:pass@example.com", "https://example.com/?x=1"} {
		if _, err := SigningURL(base, token); err == nil {
			t.Errorf("SigningURL(%q) succeeded, want error", base)
		}
	}
}

func TestPhoneHashAndOTPHashAreKeyedAndPurposeBound(t *testing.T) {
	phoneA, err := PhoneHash(testSecret, "+6281234567890")
	if err != nil {
		t.Fatal(err)
	}
	phoneB, _ := PhoneHash("abcdef0123456789abcdef0123456789", "+6281234567890")
	if phoneA == phoneB {
		t.Fatal("phone hashes should depend on the secret")
	}
	otpA, err := OTPHash(testSecret, "session", "123456")
	if err != nil {
		t.Fatal(err)
	}
	otpB, _ := OTPHash(testSecret, "other-session", "123456")
	if bytes.Equal([]byte(otpA), []byte(otpB)) {
		t.Fatal("OTP hashes should be bound to the session")
	}
}

func TestWebhookOTPDeliveryRequiresAuthenticatedHTTPSAndUsesIdempotency(t *testing.T) {
	if _, err := NewWebhookOTPDelivery("https://otp.example.com/send", ""); err == nil {
		t.Fatal("webhook without bearer token succeeded")
	}
	if _, err := NewWebhookOTPDelivery("http://otp.example.com/send", "secret"); err == nil {
		t.Fatal("non-loopback HTTP webhook succeeded")
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer webhook-secret" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("Idempotency-Key"); got != "session:1" {
			t.Errorf("Idempotency-Key = %q", got)
		}
		var payload struct {
			Destination string `json:"destination"`
			Code        string `json:"code"`
			Message     string `json:"message"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode webhook request: %v", err)
		}
		if payload.Destination != "+6281234567890" || payload.Code != "123456" || payload.Message == "" {
			t.Errorf("webhook payload = %#v", payload)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()

	delivery, err := NewWebhookOTPDelivery(server.URL, "webhook-secret")
	if err != nil {
		t.Fatal(err)
	}
	if err := delivery.SendOTP(context.Background(), "+6281234567890", "123456", "session:1"); err != nil {
		t.Fatal(err)
	}
}
