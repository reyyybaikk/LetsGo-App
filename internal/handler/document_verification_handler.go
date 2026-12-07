package handler

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"letsgo-backend-go/internal/documentverification"
	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/pkg/storage"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

//go:embed templates/document_verification.html
var documentVerificationTemplateFS embed.FS

var documentVerificationTemplate = template.Must(
	template.ParseFS(documentVerificationTemplateFS, "templates/document_verification.html"),
)

type DocumentVerificationHandler struct {
	db        *gorm.DB
	localPath func(string) string
}

func NewDocumentVerificationHandler(db *gorm.DB) *DocumentVerificationHandler {
	return &DocumentVerificationHandler{db: db, localPath: storage.LocalPath}
}

type verificationSigner struct {
	Stage      string     `json:"stage"`
	StageLabel string     `json:"stage_label,omitempty"`
	Name       string     `json:"name"`
	Title      string     `json:"title"`
	SignedAt   *time.Time `json:"signed_at,omitempty"`
}

type documentVerificationResponse struct {
	Success         bool                 `json:"success"`
	Status          string               `json:"status"`
	Valid           bool                 `json:"valid"`
	DocumentNumber  string               `json:"document_number,omitempty"`
	DocumentType    string               `json:"document_type,omitempty"`
	DocumentKind    string               `json:"document_kind,omitempty"`
	DocumentVersion int                  `json:"document_version,omitempty"`
	IssuedAt        *time.Time           `json:"issued_at,omitempty"`
	Fingerprint     string               `json:"document_sha256,omitempty"`
	Signers         []verificationSigner `json:"signers,omitempty"`
	Signature       *verificationSigner  `json:"signature,omitempty"`
}

type verificationPageData struct {
	BadgeClass      string
	StatusLabel     string
	Heading         string
	Description     string
	ShowDetails     bool
	DocumentNumber  string
	DocumentType    string
	DocumentKind    string
	DocumentVersion int
	IssuedAt        string
	SignedAt        string
	Fingerprint     string
	Signers         []verificationSigner
	Signature       *verificationSigner
}

func (h *DocumentVerificationHandler) GetPublicDocumentVerification(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")

	token := c.Param("token")
	signature, status, err := h.lookupSignature(token)
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Verifikasi dokumen belum dapat dilakukan."})
		return
	}
	if status == http.StatusOK {
		response, err := h.publicSignatureResponse(signature)
		if err != nil {
			_ = c.Error(err)
		}
		c.JSON(http.StatusOK, response)
		return
	}
	if status == http.StatusServiceUnavailable {
		c.JSON(status, gin.H{"success": false, "message": "Layanan verifikasi dokumen belum tersedia."})
		return
	}
	record, status, err := h.lookup(token)
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Verifikasi dokumen belum dapat dilakukan."})
		return
	}
	if status == http.StatusNotFound {
		c.JSON(http.StatusNotFound, documentVerificationResponse{
			Success: false,
			Status:  "INVALID",
			Valid:   false,
		})
		return
	}
	if status != http.StatusOK {
		c.JSON(status, gin.H{"success": false, "message": "Layanan verifikasi dokumen belum tersedia."})
		return
	}

	response, err := h.publicResponse(record)
	if err != nil {
		_ = c.Error(err)
	}
	c.JSON(http.StatusOK, response)
}

func (h *DocumentVerificationHandler) DocumentVerificationPage(c *gin.Context) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")

	token := c.Param("token")
	signature, signatureLookupStatus, err := h.lookupSignature(token)
	if err != nil {
		_ = c.Error(err)
		signatureLookupStatus = http.StatusServiceUnavailable
	}
	if signatureLookupStatus == http.StatusOK {
		response, verificationErr := h.publicSignatureResponse(signature)
		if verificationErr != nil {
			_ = c.Error(verificationErr)
		}
		data := verificationPageData{
			BadgeClass:      "invalid",
			StatusLabel:     "TIDAK VALID",
			Heading:         "Tanda tangan tidak dapat diverifikasi",
			Description:     "Integritas dokumen atau catatan tanda tangan tidak dapat dipastikan.",
			ShowDetails:     true,
			DocumentNumber:  response.DocumentNumber,
			DocumentType:    response.DocumentType,
			DocumentVersion: response.DocumentVersion,
			Fingerprint:     response.Fingerprint,
			Signers:         response.Signers,
			Signature:       response.Signature,
		}
		if response.IssuedAt != nil {
			data.IssuedAt = response.IssuedAt.Local().Format("2 January 2006, 15:04 MST")
		}
		if response.Signature != nil && response.Signature.SignedAt != nil {
			data.SignedAt = response.Signature.SignedAt.Local().Format("2 January 2006, 15:04 MST")
		}
		switch response.Status {
		case "VALID":
			data.BadgeClass = "valid"
			data.StatusLabel = "VALID"
			data.Heading = "Tanda tangan terverifikasi"
			data.Description = "Identitas, tahap, waktu tanda tangan, dan dokumen resmi telah diverifikasi."
		case "REVOKED":
			data.BadgeClass = "revoked"
			data.StatusLabel = "DICABUT"
			data.Heading = "Verifikasi tanda tangan dicabut"
			data.Description = "Versi dokumen ini atau catatan tanda tangannya telah dicabut."
		case "PENDING":
			data.StatusLabel = "MENUNGGU"
			data.Heading = "Dokumen belum dipublikasikan"
			data.Description = "Verifikasi tanda tangan akan aktif setelah dokumen resmi diterbitkan."
		}
		if err := documentVerificationTemplate.Execute(c.Writer, data); err != nil {
			return
		}
		return
	}

	record, lookupStatus, err := h.lookup(token)
	if err != nil {
		_ = c.Error(err)
		lookupStatus = http.StatusServiceUnavailable
	}

	data := verificationPageData{
		BadgeClass:  "invalid",
		StatusLabel: "TIDAK VALID",
		Heading:     "Dokumen tidak dapat diverifikasi",
		Description: "Token tidak valid atau dokumen tidak ditemukan pada sistem.",
	}
	if lookupStatus == http.StatusOK {
		response, verificationErr := h.publicResponse(record)
		if verificationErr != nil {
			_ = c.Error(verificationErr)
		}
		data.ShowDetails = true
		data.DocumentNumber = response.DocumentNumber
		data.DocumentType = response.DocumentType
		data.DocumentKind = verificationDocumentKindLabel(response.DocumentKind)
		data.DocumentVersion = response.DocumentVersion
		data.Fingerprint = response.Fingerprint
		data.Signers = response.Signers
		if response.IssuedAt != nil {
			data.IssuedAt = response.IssuedAt.Local().Format("2 January 2006, 15:04 MST")
		}

		switch response.Status {
		case "VALID":
			data.BadgeClass = "valid"
			data.StatusLabel = "VALID"
			data.Heading = "Dokumen terverifikasi"
			data.Description = "Dokumen resmi aktif dan fingerprint PDF sesuai dengan catatan penerbitan."
		case "REVOKED":
			data.BadgeClass = "revoked"
			data.StatusLabel = "DICABUT"
			data.Heading = "Dokumen telah dicabut"
			data.Description = "Catatan penerbitan dokumen ini telah dicabut dan tidak lagi berlaku."
		default:
			data.Heading = "Dokumen tidak valid"
			data.Description = "Integritas berkas PDF tidak dapat dipastikan. Hubungi penerbit dokumen."
		}
	} else if lookupStatus == http.StatusServiceUnavailable {
		c.Status(http.StatusServiceUnavailable)
		data.StatusLabel = "TIDAK TERSEDIA"
		data.Heading = "Layanan verifikasi tidak tersedia"
		data.Description = "Silakan coba kembali beberapa saat lagi."
	}

	if err := documentVerificationTemplate.Execute(c.Writer, data); err != nil {
		return
	}
}

func (h *DocumentVerificationHandler) lookupSignature(token string) (*model.DocumentSignatureVerification, int, error) {
	if h.db == nil {
		return nil, http.StatusServiceUnavailable, nil
	}
	if !documentverification.ValidToken(token) {
		return nil, http.StatusNotFound, nil
	}

	var record model.DocumentSignatureVerification
	err := h.db.Where("token_hash = ?", documentverification.HashToken(token)).First(&record).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, http.StatusNotFound, nil
		}
		return nil, http.StatusInternalServerError, err
	}
	return &record, http.StatusOK, nil
}

func (h *DocumentVerificationHandler) lookup(token string) (*model.DocumentVerification, int, error) {
	if h.db == nil {
		return nil, http.StatusServiceUnavailable, nil
	}
	if !documentverification.ValidToken(token) {
		return nil, http.StatusNotFound, nil
	}

	var record model.DocumentVerification
	err := h.db.Where("token_hash = ?", documentverification.HashToken(token)).First(&record).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, http.StatusNotFound, nil
		}
		return nil, http.StatusInternalServerError, err
	}
	return &record, http.StatusOK, nil
}

func (h *DocumentVerificationHandler) publicSignatureResponse(
	signature *model.DocumentSignatureVerification,
) (documentVerificationResponse, error) {
	response := documentVerificationResponse{
		Success: true,
		Status:  "INVALID",
		Valid:   false,
		Signature: &verificationSigner{
			Stage:      signature.Stage,
			StageLabel: verificationStageLabel(signature.Stage),
			Name:       strings.TrimSpace(signature.SignerName),
			Title:      strings.TrimSpace(signature.SignerTitle),
			SignedAt:   &signature.SignedAt,
		},
	}
	if h.db == nil {
		return response, fmt.Errorf("database unavailable for signature verification")
	}
	var document model.DocumentVerification
	if err := h.db.First(&document, "id = ?", signature.DocumentVerificationID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return response, fmt.Errorf("signature verification %s has no document record", signature.ID)
		}
		return response, fmt.Errorf("load document for signature verification %s: %w", signature.ID, err)
	}
	documentResponse, err := h.publicResponse(&document)
	documentResponse.Signature = response.Signature
	if err != nil {
		return documentResponse, err
	}
	if signature.Status == "REVOKED" || documentResponse.Status == "REVOKED" {
		documentResponse.Status = "REVOKED"
		documentResponse.Valid = false
		return documentResponse, nil
	}
	if signature.Status != "ACTIVE" {
		documentResponse.Status = "PENDING"
		documentResponse.Valid = false
		return documentResponse, nil
	}
	return documentResponse, nil
}

func (h *DocumentVerificationHandler) publicResponse(record *model.DocumentVerification) (documentVerificationResponse, error) {
	response := documentVerificationResponse{
		Success:         true,
		Status:          "INVALID",
		Valid:           false,
		DocumentNumber:  record.DocNumber,
		DocumentType:    record.DocType,
		DocumentKind:    record.DocumentKind,
		DocumentVersion: record.DocumentVersion,
		IssuedAt:        &record.IssuedAt,
		Fingerprint:     strings.TrimSpace(record.DocumentSHA256),
		Signers:         publicSignerSnapshot(record.SignerSnapshot),
	}

	if record.Status == "REVOKED" {
		response.Status = "REVOKED"
		return response, nil
	}
	if record.Status != "ACTIVE" {
		return response, nil
	}

	path := h.localPath(record.PDFReference)
	if path == "" {
		return response, fmt.Errorf("document verification %s has an invalid PDF reference", record.ID)
	}
	currentHash, err := documentverification.HashFile(path)
	if err != nil {
		return response, fmt.Errorf("document verification %s PDF hash could not be calculated: %w", record.ID, err)
	}
	if subtle.ConstantTimeCompare(
		[]byte(strings.TrimSpace(currentHash)),
		[]byte(strings.TrimSpace(record.DocumentSHA256)),
	) != 1 {
		return response, fmt.Errorf("document verification %s PDF SHA-256 does not match the issued fingerprint", record.ID)
	}

	response.Status = "VALID"
	response.Valid = true
	return response, nil
}

func verificationStageLabel(stage string) string {
	switch stage {
	case "warehouse_head":
		return "Kepala Gudang"
	case "inspector":
		return "Pemeriksaan"
	case "recipient":
		return "Penerimaan"
	case "approval":
		return "Persetujuan"
	case "committee_member_1":
		return "Anggota 1"
	case "committee_member_2":
		return "Anggota 2"
	case "committee_member_3":
		return "Anggota 3"
	case "committee_member_4":
		return "Anggota 4"
	case "committee_member_5":
		return "Anggota 5"
	default:
		return strings.TrimSpace(stage)
	}
}

func verificationDocumentKindLabel(kind string) string {
	switch kind {
	case "TUG3":
		return "PDF TUG-3"
	case "TUG4":
		return "PDF TUG-4"
	case "PRIMARY":
		return "PDF resmi"
	default:
		return kind
	}
}

func publicSignerSnapshot(raw string) []verificationSigner {
	var stored []verificationSigner
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return nil
	}
	signers := make([]verificationSigner, 0, len(stored))
	for _, signer := range stored {
		signer.Name = strings.TrimSpace(signer.Name)
		signer.Title = strings.TrimSpace(signer.Title)
		signer.StageLabel = verificationStageLabel(signer.Stage)
		if signer.Name == "" && signer.Title == "" {
			continue
		}
		signers = append(signers, signer)
	}
	return signers
}
