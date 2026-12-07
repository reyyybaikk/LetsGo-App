package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"letsgo-backend-go/internal/model"

	"github.com/gin-gonic/gin"
)

func TestPublicResponseChecksStoredPDFHash(t *testing.T) {
	pdfPath := filepath.Join(t.TempDir(), "official.pdf")
	pdfBytes := []byte("%PDF-1.7 official")
	sum := sha256.Sum256(pdfBytes)
	if err := os.WriteFile(pdfPath, pdfBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	handler := NewDocumentVerificationHandler(nil)
	handler.localPath = func(string) string { return pdfPath }
	record := &model.DocumentVerification{
		DocNumber:       "TUG4-2026-001",
		DocType:         "TUG3_4_PENERIMAAN",
		DocumentKind:    "TUG4",
		DocumentVersion: 1,
		DocumentSHA256:  hex.EncodeToString(sum[:]),
		PDFReference:    "storage://transaction-documents/" + filepath.Base(pdfPath),
		SignerSnapshot:  `[{"stage":"approval","name":"Manager","title":"Manager Unit","signature_reference":"must-not-leak"}]`,
		IssuedAt:        time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC),
		Status:          "ACTIVE",
	}

	response, err := handler.publicResponse(record)
	if err != nil {
		t.Fatal(err)
	}
	if response.Status != "VALID" || !response.Valid {
		t.Fatalf("matching PDF response = %+v; want VALID", response)
	}
	if response.DocumentKind != "TUG4" {
		t.Fatalf("document kind = %q; want TUG4", response.DocumentKind)
	}
	if len(response.Signers) != 1 || response.Signers[0].Title != "Manager Unit" {
		t.Fatalf("signer snapshot was not returned as public signer details: %+v", response.Signers)
	}
	if strings.Contains(strings.Join([]string{response.Signers[0].Name, response.Signers[0].Title}, " "), "must-not-leak") {
		t.Fatal("private signature reference leaked into public response")
	}

	if err := os.WriteFile(pdfPath, []byte("%PDF-1.7 modified"), 0o600); err != nil {
		t.Fatal(err)
	}
	response, err = handler.publicResponse(record)
	if err == nil {
		t.Fatal("modified PDF should be reported as an integrity error")
	}
	if response.Status != "INVALID" || response.Valid {
		t.Fatalf("modified PDF response = %+v; want INVALID", response)
	}
}

func TestPublicResponseRevokedDocument(t *testing.T) {
	response, err := NewDocumentVerificationHandler(nil).publicResponse(&model.DocumentVerification{
		Status: "REVOKED",
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.Status != "REVOKED" || response.Valid {
		t.Fatalf("revoked response = %+v; want REVOKED and invalid", response)
	}
}

func TestDocumentVerificationPageEscapesSignerContent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)

	err := documentVerificationTemplate.Execute(context.Writer, verificationPageData{
		BadgeClass:      "valid",
		StatusLabel:     "VALID",
		Heading:         "Dokumen terverifikasi",
		Description:     "PDF valid.",
		ShowDetails:     true,
		DocumentNumber:  `<script>alert(1)</script>`,
		DocumentVersion: 1,
		Signers: []verificationSigner{{
			Name:  `<script>alert(2)</script>`,
			Title: "Manager Unit",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	body := recorder.Body.String()
	if strings.Contains(body, "<script>alert") || !strings.Contains(body, "&lt;script&gt;") {
		t.Fatalf("HTML template did not escape untrusted text: %s", body)
	}
}

func TestDocumentVerificationPageRendersSignerQRIdentityAndTimestamp(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	signedAt := time.Date(2026, 11, 12, 2, 30, 0, 0, time.UTC)

	err := documentVerificationTemplate.Execute(context.Writer, verificationPageData{
		BadgeClass:      "valid",
		StatusLabel:     "VALID",
		Heading:         "Tanda tangan terverifikasi",
		Description:     "Identitas dan dokumen terverifikasi.",
		ShowDetails:     true,
		DocumentNumber:  "TUG3-2026-001",
		DocumentType:    "TUG3_4_PENERIMAAN",
		DocumentKind:    "PDF TUG-3",
		DocumentVersion: 1,
		SignedAt:        signedAt.Local().Format("2 January 2006, 15:04 MST"),
		Signature: &verificationSigner{
			Stage:      "approval",
			StageLabel: verificationStageLabel("approval"),
			Name:       "Manager LetsGo",
			Title:      "Manager Unit Layanan Banjarmasin",
			SignedAt:   &signedAt,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	body := recorder.Body.String()
	for _, expected := range []string{
		"Identitas tanda tangan",
		"PDF TUG-3",
		"Manager LetsGo",
		"Manager Unit Layanan Banjarmasin",
		"Persetujuan",
		"Dikonfirmasi:",
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("halaman verifikasi tidak menampilkan %q", expected)
		}
	}
}

func TestVerificationStageLabelNamesTUG4CommitteeMember(t *testing.T) {
	if got := verificationStageLabel("committee_member_4"); got != "Anggota 4" {
		t.Fatalf("verificationStageLabel() = %q; want Anggota 4", got)
	}
}

func TestPublicVerificationHandlersWithoutDatabase(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewDocumentVerificationHandler(nil)

	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Params = gin.Params{{Key: "token", Value: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}}
	handler.GetPublicDocumentVerification(context)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("JSON status = %d; want %d", recorder.Code, http.StatusServiceUnavailable)
	}

	recorder = httptest.NewRecorder()
	context, _ = gin.CreateTestContext(recorder)
	context.Params = gin.Params{{Key: "token", Value: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}}
	handler.DocumentVerificationPage(context)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("page status = %d; want %d", recorder.Code, http.StatusServiceUnavailable)
	}
}
