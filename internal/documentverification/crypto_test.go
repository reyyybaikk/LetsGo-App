package documentverification

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestGenerateToken(t *testing.T) {
	first, err := GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	second, err := GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("two generated verification tokens unexpectedly match")
	}
	if len(first) != 43 {
		t.Fatalf("token length = %d; want 43 URL-safe base64 characters", len(first))
	}
	if !ValidToken(first) || ValidToken("not-a-token") {
		t.Fatal("token format validation returned an unexpected result")
	}
}

func TestGenerateQRCode(t *testing.T) {
	qr, err := GenerateQRCode("https://verify.example.test/verify/token")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(qr, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		t.Fatal("generated QR is not a PNG image")
	}
}

func TestHashToken(t *testing.T) {
	const expected = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got := HashToken("abc"); got != expected {
		t.Fatalf("HashToken(abc) = %q; want %q", got, expected)
	}
}

func TestHashFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "document.pdf")
	if err := os.WriteFile(path, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	const expected = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	got, err := HashFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != expected {
		t.Fatalf("HashFile = %q; want %q", got, expected)
	}
}

func TestVerificationURL(t *testing.T) {
	got, err := VerificationURL("https://verify.example.test/office/", "abc-123")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://verify.example.test/office/verify/abc-123" {
		t.Fatalf("VerificationURL = %q", got)
	}
}

func TestVerificationURLRejectsUnsafeBase(t *testing.T) {
	for _, baseURL := range []string{
		"",
		"//verify.example.test",
		"ftp://verify.example.test",
		"https://user:password@verify.example.test",
		"https://verify.example.test?host=attacker.test",
		"https://verify.example.test/#fragment",
	} {
		if _, err := VerificationURL(baseURL, "token"); err == nil {
			t.Errorf("VerificationURL(%q) unexpectedly succeeded", baseURL)
		}
	}
}
