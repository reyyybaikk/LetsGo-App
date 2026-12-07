package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"letsgo-backend-go/internal/documentverification"
	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/pkg/storage"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (h *TransactionHandler) prepareTUG9SignatureVerifications(tx *model.Transaction) ([]tug9SignatureVerification, error) {
	type signedEvent struct {
		Stage     string     `gorm:"column:stage"`
		ActorID   *uuid.UUID `gorm:"column:actor_id"`
		Name      string     `gorm:"column:signer_name"`
		RoleTitle string     `gorm:"column:role_title"`
		SignedAt  time.Time  `gorm:"column:signed_at"`
	}
	var events []signedEvent
	if err := h.db.Raw(`
		SELECT audit.reason AS stage,
		       audit.actor_id,
		       COALESCE(NULLIF(btrim(signer.full_name), ''), '') AS signer_name,
		       COALESCE(NULLIF(btrim(officer.role_title), ''), '') AS role_title,
		       audit.created_at AS signed_at
		FROM transaction_audit_events AS audit
		JOIN transactions AS tx ON tx.id = audit.transaction_id
		LEFT JOIN users AS signer ON signer.id = audit.actor_id
		LEFT JOIN operational_units AS target_unit ON target_unit.id = tx.target_unit_id
		LEFT JOIN warehouses AS destination ON destination.id = COALESCE(target_unit.warehouse_id, tx.target_warehouse_id)
		LEFT JOIN LATERAL (
		    SELECT assigned_officer.role_title
		    FROM warehouse_officers AS assigned_officer
		    WHERE assigned_officer.user_id = audit.actor_id
		      AND NULLIF(btrim(assigned_officer.role_title), '') IS NOT NULL
		      AND (
		            (audit.reason = 'approval'
		             AND assigned_officer.position_type = 'MANAGER'
		             AND assigned_officer.warehouse_id = destination.id)
		         OR (audit.reason = 'warehouse_head'
		             AND assigned_officer.position_type = 'PIC_GUDANG'
		             AND assigned_officer.warehouse_id = CASE
		                 WHEN tx.doc_type = 'TUG3_4_PENERIMAAN' THEN destination.id
		                 ELSE tx.source_warehouse_id
		             END)
		         OR (audit.reason = 'inspector'
		             AND assigned_officer.position_type = 'PEMERIKSA'
		             AND assigned_officer.warehouse_id = CASE
		                 WHEN tx.doc_type = 'TUG3_4_PENERIMAAN' THEN destination.id
		                 ELSE tx.source_warehouse_id
		             END)
		         OR (audit.reason = 'recipient'
		             AND (
		                 (tx.doc_type = 'TUG8_MUTASI_KELUAR'
		                  AND assigned_officer.warehouse_id = destination.id)
		                 OR (tx.doc_type <> 'TUG8_MUTASI_KELUAR'
		                     AND assigned_officer.warehouse_id IN (tx.source_warehouse_id, destination.id))
		             ))
		      )
		    ORDER BY assigned_officer.id
		    LIMIT 1
		) AS officer ON TRUE
		WHERE audit.transaction_id = ?
		  AND audit.event_type = 'SIGNED'
		  AND audit.reason IN ('warehouse_head', 'inspector', 'recipient', 'approval')
		  AND NOT (
		      tx.doc_type = 'TUG3_4_PENERIMAAN'
		      AND tx.tug9_workflow_version = 2
		      AND audit.reason = 'recipient'
		  )
		ORDER BY audit.created_at DESC
	`, tx.ID).Scan(&events).Error; err != nil {
		return nil, fmt.Errorf("gagal membaca catatan tanda tangan transaksi: %w", err)
	}

	latest := make(map[string]signedEvent, 4)
	for _, event := range events {
		if _, exists := latest[event.Stage]; !exists {
			latest[event.Stage] = event
		}
	}
	if tx.SigRecipientURL != nil && !isTUG34VersionTwo(tx) {
		var external struct {
			Name      string    `gorm:"column:signer_name_snapshot"`
			RoleTitle string    `gorm:"column:signer_role_title_snapshot"`
			SignedAt  time.Time `gorm:"column:signed_at"`
		}
		result := h.db.Table("transaction_recipient_signatures").
			Select("signer_name_snapshot, signer_role_title_snapshot, signed_at").
			Where("transaction_id = ? AND signature_reference = ?", tx.ID, *tx.SigRecipientURL).
			Limit(1).
			Find(&external)
		if result.Error != nil {
			return nil, fmt.Errorf("gagal membaca snapshot penerima eksternal: %w", result.Error)
		}
		if result.RowsAffected > 0 {
			latest["recipient"] = signedEvent{
				Stage: "recipient", Name: external.Name,
				RoleTitle: external.RoleTitle, SignedAt: external.SignedAt,
			}
		}
	}
	unit := ""
	if tx.TargetUnit != nil {
		unit = tx.TargetUnit.UnitName
	}
	if unit == "" && tx.TargetWarehouse != nil {
		unit = tx.TargetWarehouse.Name
	}
	knownByTitle, knownByName := "", ""
	if tx.KnownByTitle != nil {
		knownByTitle = *tx.KnownByTitle
	}
	if tx.KnownByName != nil {
		knownByName = *tx.KnownByName
	}
	titles := map[string]string{
		"warehouse_head": "Kepala Gudang",
		"inspector":      "Petugas Pemeriksa",
		"recipient":      "Petugas Lapangan",
		"approval":       tug9ApprovalTitle(knownByTitle, unit),
	}
	if tx.DocType == "TUG8_MUTASI_KELUAR" {
		titles["recipient"] = "PIC Gudang Tujuan"
	}
	stages := tug9SignatureVerificationStages(tx)
	signers := make([]tug9SignatureVerification, 0, len(stages))
	baseURL := os.Getenv("PUBLIC_VERIFICATION_BASE_URL")
	for _, stage := range stages {
		event, exists := latest[stage]
		externalRecipient := stage == "recipient" && event.ActorID == nil
		if !exists || (!externalRecipient && (event.ActorID == nil || *event.ActorID == uuid.Nil)) || event.SignedAt.IsZero() {
			return nil, fmt.Errorf("catatan tanda tangan %s tidak ditemukan", stage)
		}
		name := strings.TrimSpace(event.Name)
		if name == "" && stage == "approval" {
			name = strings.TrimSpace(knownByName)
		}
		if name == "" {
			return nil, fmt.Errorf("nama penanda tangan %s tidak tersedia", stage)
		}
		title := strings.TrimSpace(event.RoleTitle)
		if title == "" {
			title = titles[stage]
		}
		token, err := documentverification.GenerateToken()
		if err != nil {
			return nil, err
		}
		verificationURL, err := documentverification.VerificationURL(baseURL, token)
		if err != nil {
			return nil, err
		}
		qrCode, err := documentverification.GenerateQRCode(verificationURL)
		if err != nil {
			return nil, err
		}
		signers = append(signers, tug9SignatureVerification{
			Stage:    stage,
			ActorID:  event.ActorID,
			Name:     name,
			Title:    title,
			SignedAt: event.SignedAt,
			Token:    token,
			QRCode:   qrCode,
		})
	}
	return signers, nil
}

func tug9SignatureVerificationStages(tx *model.Transaction) []string {
	if isTUG34VersionTwo(tx) {
		return []string{"warehouse_head", "inspector", "approval"}
	}
	return []string{"warehouse_head", "inspector", "recipient", "approval"}
}

func (h *TransactionHandler) publishTransaction(c *gin.Context, tx *model.Transaction) (map[string]interface{}, error) {
	if missing := missingPublicationSignatures(tx); len(missing) > 0 {
		return nil, fmt.Errorf("incomplete signatures: %s", strings.Join(missing, ", "))
	}
	if isTUG34VersionTwo(tx) {
		if tx.PhotoItemURL == nil || strings.TrimSpace(*tx.PhotoItemURL) == "" ||
			tx.PhotoDeliveryOrderURL == nil || strings.TrimSpace(*tx.PhotoDeliveryOrderURL) == "" {
			return nil, fmt.Errorf("foto barang dan surat jalan wajib diunggah sebelum PDF TUG-4 diterbitkan")
		}
		if tx.PdfTug3URL == nil || strings.TrimSpace(*tx.PdfTug3URL) == "" {
			return nil, fmt.Errorf("PDF TUG-3 harus diterbitkan sebelum PDF TUG-4")
		}
		complete, err := h.tug34SecondarySignaturesComplete(tx.ID)
		if err != nil {
			return nil, err
		}
		if !complete {
			return nil, fmt.Errorf("tanda tangan empat anggota TUG-4 yang belum memakai tanda tangan Kepala Gudang belum lengkap")
		}
	}

	prepared, err := callRPC(h.db, "prepare_transaction_publication", map[string]interface{}{
		"transaction_id": tx.ID.String(),
		"actor_id":       safeActorString(c),
	})
	if err != nil {
		return nil, err
	}

	var updated model.Transaction
	if err := h.baseTransactionQuery().First(&updated, "id = ?", tx.ID).Error; err != nil {
		return nil, err
	}

	var signerVerifications []tug9SignatureVerification
	if isTUG9VersionTwo(&updated) || isTUG8VersionTwo(&updated) || isTUG34VersionTwo(&updated) {
		if isTUG34VersionTwo(&updated) &&
			updated.PdfTug3URL != nil &&
			strings.TrimSpace(*updated.PdfTug3URL) != "" {
			signerVerifications, err = h.prepareTUG34TUG4SignatureVerifications(&updated)
		} else {
			signerVerifications, err = h.prepareTUG9SignatureVerifications(&updated)
		}
		if err != nil {
			return nil, err
		}
	}
	var tug3SignerVerifications []tug9SignatureVerification
	if isTUG34VersionTwo(&updated) &&
		(updated.PdfTug3URL == nil || strings.TrimSpace(*updated.PdfTug3URL) == "") {
		tug3SignerVerifications, err = h.prepareTUG9SignatureVerifications(&updated)
		if err != nil {
			return nil, err
		}
	}

	token, err := documentverification.GenerateToken()
	if err != nil {
		return nil, err
	}
	verificationURL, err := documentverification.VerificationURL(os.Getenv("PUBLIC_VERIFICATION_BASE_URL"), token)
	if err != nil {
		return nil, err
	}
	qrCode, err := documentverification.GenerateQRCode(verificationURL)
	if err != nil {
		return nil, err
	}
	var tug3Token string
	var tug3VerificationURL string
	if updated.DocType == "TUG3_4_PENERIMAAN" &&
		(!isTUG34VersionTwo(&updated) || updated.PdfTug3URL == nil || strings.TrimSpace(*updated.PdfTug3URL) == "") {
		tug3Token, err = documentverification.GenerateToken()
		if err != nil {
			return nil, fmt.Errorf("gagal membuat token verifikasi PDF TUG-3: %w", err)
		}
		tug3VerificationURL, err = documentverification.VerificationURL(os.Getenv("PUBLIC_VERIFICATION_BASE_URL"), tug3Token)
		if err != nil {
			return nil, fmt.Errorf("gagal membuat URL verifikasi PDF TUG-3: %w", err)
		}
	}

	// TUG 3/4 menghasilkan dua dokumen dengan nomor transaksi yang sama.
	pdfBytes, err := h.renderTransactionPdf(c, &updated, qrCode, signerVerifications)
	if err != nil {
		return nil, err
	}
	var tug3PDFBytes []byte
	if updated.DocType == "TUG3_4_PENERIMAAN" &&
		(!isTUG34VersionTwo(&updated) || updated.PdfTug3URL == nil || strings.TrimSpace(*updated.PdfTug3URL) == "") {
		ctx := context.Background()
		if c != nil && c.Request != nil {
			ctx = c.Request.Context()
		}
		docNumber := ""
		if updated.DocNumber != nil {
			docNumber = strings.TrimSpace(*updated.DocNumber)
		}
		tug3PDFBytes, err = renderTUG3TransactionPdf(ctx, &updated, docNumber, tug3SignerVerifications)
		if err != nil {
			return nil, err
		}
	}

	filename := uuid.NewString() + ".pdf"
	dir := filepath.Join(storage.DirDocument, updated.ID.String())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("gagal membuat direktori dokumen: %w", err)
	}
	absolute := filepath.Join(dir, filename)
	if err := os.WriteFile(absolute, pdfBytes, 0o644); err != nil {
		return nil, fmt.Errorf("gagal menyimpan berkas PDF: %w", err)
	}

	reference := storage.DocumentReference(updated.ID.String(), filename)
	var tug3Absolute string
	var tug3Reference string
	if len(tug3PDFBytes) > 0 {
		tug3Filename := uuid.NewString() + "-tug3.pdf"
		tug3Absolute = filepath.Join(dir, tug3Filename)
		if err := os.WriteFile(tug3Absolute, tug3PDFBytes, 0o644); err != nil {
			_ = os.Remove(absolute)
			return nil, fmt.Errorf("gagal menyimpan berkas PDF TUG-3: %w", err)
		}
		tug3Reference = storage.DocumentReference(updated.ID.String(), tug3Filename)
	}
	removeGeneratedFiles := func() {
		_ = os.Remove(absolute)
		if tug3Absolute != "" {
			_ = os.Remove(tug3Absolute)
		}
	}
	cleanupPendingPublication := func(cause error, reason string, pending ...*model.DocumentVerification) error {
		var cleanupErrors []error
		for _, record := range pending {
			if record == nil {
				continue
			}
			if revokeErr := h.revokePendingDocumentVerification(record.ID, reason); revokeErr != nil {
				cleanupErrors = append(cleanupErrors, revokeErr)
			}
		}
		removeGeneratedFiles()
		if len(cleanupErrors) > 0 {
			return fmt.Errorf("%w; verifikasi sementara gagal dibersihkan: %v", cause, errors.Join(cleanupErrors...))
		}
		return cause
	}
	documentHash, err := documentverification.HashFile(absolute)
	if err != nil {
		removeGeneratedFiles()
		return nil, err
	}
	signerSnapshot := make([]verificationSigner, 0, len(signerVerifications))
	for _, signer := range signerVerifications {
		signerSnapshot = append(signerSnapshot, signer.snapshot())
	}
	documentKind := "PRIMARY"
	if updated.DocType == "TUG3_4_PENERIMAAN" {
		documentKind = "TUG4"
	}
	verification, err := h.createPendingDocumentVerification(&updated, c, token, documentHash, reference, documentKind, signerSnapshot)
	if err != nil {
		removeGeneratedFiles()
		return nil, err
	}
	if err := h.createPendingSignatureVerifications(verification.ID, signerVerifications); err != nil {
		return nil, cleanupPendingPublication(err, "Gagal menyimpan verifikasi tanda tangan.", verification)
	}
	verifications := []*model.DocumentVerification{verification}
	var tug3DocumentHash string
	if tug3Reference != "" {
		tug3DocumentHash, err = documentverification.HashFile(tug3Absolute)
		if err != nil {
			return nil, cleanupPendingPublication(err, "Gagal menghitung fingerprint PDF TUG-3.", verification)
		}
		tug3SignerSnapshot := make([]verificationSigner, 0, len(tug3SignerVerifications))
		for _, signer := range tug3SignerVerifications {
			tug3SignerSnapshot = append(tug3SignerSnapshot, signer.snapshot())
		}
		tug3Verification, verificationErr := h.createPendingDocumentVerification(
			&updated,
			c,
			tug3Token,
			tug3DocumentHash,
			tug3Reference,
			"TUG3",
			tug3SignerSnapshot,
		)
		if verificationErr != nil {
			return nil, cleanupPendingPublication(verificationErr, "Gagal menyimpan verifikasi PDF TUG-3.", verification)
		}
		if err := h.createPendingSignatureVerifications(tug3Verification.ID, tug3SignerVerifications); err != nil {
			return nil, cleanupPendingPublication(
				err,
				"Gagal menyimpan verifikasi tanda tangan PDF TUG-3.",
				verification,
				tug3Verification,
			)
		}
		verifications = append(verifications, tug3Verification)
	}

	var result map[string]interface{}
	err = h.db.Transaction(func(dbTx *gorm.DB) error {
		if tug3Reference != "" {
			if err := dbTx.Model(&model.Transaction{}).
				Where("id = ?", updated.ID).
				Update("pdf_tug3_url", tug3Reference).Error; err != nil {
				return fmt.Errorf("gagal menyimpan referensi PDF TUG-3: %w", err)
			}
		}
		var rpcErr error
		result, rpcErr = callRPC(dbTx, "complete_transaction_publication", map[string]interface{}{
			"transaction_id": updated.ID.String(),
			"actor_id":       safeActorString(c),
			"pdf_reference":  reference,
		})
		return rpcErr
	})
	if err != nil {
		var revokeErrs []error
		for _, pending := range verifications {
			if revokeErr := h.revokePendingDocumentVerification(pending.ID, "Publikasi transaksi gagal diselesaikan."); revokeErr != nil {
				revokeErrs = append(revokeErrs, revokeErr)
			}
		}
		if len(revokeErrs) > 0 {
			removeGeneratedFiles()
			return nil, fmt.Errorf("gagal menyelesaikan publikasi: %w (gagal menonaktifkan %d catatan verifikasi sementara)", err, len(revokeErrs))
		}
		removeGeneratedFiles()
		return nil, err
	}
	if err := h.activateDocumentVerifications(verifications, updated.ID, c); err != nil {
		return nil, fmt.Errorf("dokumen telah dipublikasikan, tetapi aktivasi verifikasi gagal: %w", err)
	}

	result["pdf_signed_url"] = storage.SignedURL(reference, requestBaseURL(c))
	if updated.DocType == "TUG3_4_PENERIMAAN" {
		tug3ForNotification := tug3Reference
		if tug3ForNotification == "" && updated.PdfTug3URL != nil {
			tug3ForNotification = *updated.PdfTug3URL
		}
		if err := h.notifyTUG34Publication(c, &updated, reference, tug3ForNotification, result); err != nil {
			return nil, err
		}
	}
	if tug3Reference != "" {
		signedTUG3URL := storage.SignedURL(tug3Reference, requestBaseURL(c))
		result["pdf_tug3_url"] = signedTUG3URL
		result["pdf_tug3_signed_url"] = signedTUG3URL
	} else if updated.PdfTug3URL != nil && strings.TrimSpace(*updated.PdfTug3URL) != "" {
		signedTUG3URL := storage.SignedURL(*updated.PdfTug3URL, requestBaseURL(c))
		result["pdf_tug3_url"] = signedTUG3URL
		result["pdf_tug3_signed_url"] = signedTUG3URL
	}
	result["verification_url"] = verificationURL
	result["document_sha256"] = documentHash
	result["document_version"] = verification.DocumentVersion
	if tug3Reference != "" {
		result["pdf_tug3_verification_url"] = tug3VerificationURL
		result["pdf_tug3_sha256"] = tug3DocumentHash
	}
	_ = prepared
	return result, nil
}

func missingPublicationSignatures(tx *model.Transaction) []string {
	required := []struct {
		label     string
		reference *string
	}{}
	if isTUG9VersionTwo(tx) || isTUG8VersionTwo(tx) || isTUG34VersionTwo(tx) {
		required = append(required,
			struct {
				label     string
				reference *string
			}{"Kepala Gudang", tx.SigWarehouseHeadURL},
			struct {
				label     string
				reference *string
			}{"Pemeriksa", tx.SigInspectorURL},
		)
		if !isTUG34VersionTwo(tx) {
			required = append(required, struct {
				label     string
				reference *string
			}{"Penerima", tx.SigRecipientURL})
		}
		required = append(required, struct {
			label     string
			reference *string
		}{"Manager Unit", tx.SigApprovalURL})
	} else {
		required = append(required,
			struct {
				label     string
				reference *string
			}{"Pemeriksa", tx.SigInspectorURL},
			struct {
				label     string
				reference *string
			}{"Penerima", tx.SigRecipientURL},
			struct {
				label     string
				reference *string
			}{"Verifikasi", tx.SigVerificationURL},
			struct {
				label     string
				reference *string
			}{"Approval", tx.SigApprovalURL},
		)
	}

	missing := make([]string, 0)
	for _, signature := range required {
		if signature.reference == nil || strings.TrimSpace(*signature.reference) == "" {
			missing = append(missing, signature.label)
		}
	}
	return missing
}

func (h *TransactionHandler) createPendingDocumentVerification(
	tx *model.Transaction,
	c *gin.Context,
	token string,
	documentHash string,
	pdfReference string,
	documentKind string,
	signersSnapshot []verificationSigner,
) (*model.DocumentVerification, error) {
	signerSnapshot := signersSnapshot
	if len(signerSnapshot) == 0 {
		signerSnapshot = make([]verificationSigner, 0, 5)
		approvalTitle := "Pejabat Penyetuju"
		if tx.KnownByTitle != nil && strings.TrimSpace(*tx.KnownByTitle) != "" {
			approvalTitle = strings.TrimSpace(*tx.KnownByTitle)
		}
		var signers []struct {
			stage string
			name  *string
			title string
		}
		if isTUG34VersionTwo(tx) {
			signers = []struct {
				stage string
				name  *string
				title string
			}{
				{"warehouse_head", nil, "Kepala Gudang"},
				{"inspector", tx.InspectorName, "Petugas Pemeriksa"},
				{"approval", tx.KnownByName, approvalTitle},
			}
		} else {
			signers = []struct {
				stage string
				name  *string
				title string
			}{
				{"inspector", tx.InspectorName, "Petugas Pemeriksa"},
				{"recipient", tx.RecipientName, "Penerima"},
				{"warehouse_head", nil, "Kepala Gudang"},
				{"verification", tx.KnownByName, approvalTitle},
				{"approval", tx.KnownByName, approvalTitle},
			}
		}
		for _, signer := range signers {
			entry := verificationSigner{Stage: signer.stage, Title: signer.title}
			if signer.name != nil {
				entry.Name = strings.TrimSpace(*signer.name)
			}
			signerSnapshot = append(signerSnapshot, entry)
		}
	}
	snapshotJSON, err := json.Marshal(signerSnapshot)
	if err != nil {
		return nil, fmt.Errorf("gagal menyusun snapshot penandatangan: %w", err)
	}

	var issuedBy *uuid.UUID
	if actor := actorID(c); actor != nil {
		issuedBy = actor
	}

	var verification model.DocumentVerification
	err = h.db.Transaction(func(dbTx *gorm.DB) error {
		var lockedTransactionID string
		if err := dbTx.Raw(
			"SELECT id FROM transactions WHERE id = ? FOR UPDATE",
			tx.ID,
		).Scan(&lockedTransactionID).Error; err != nil {
			return fmt.Errorf("gagal mengunci transaksi untuk versi dokumen: %w", err)
		}
		if strings.TrimSpace(lockedTransactionID) == "" {
			return fmt.Errorf("transaksi tidak ditemukan saat menyimpan verifikasi dokumen")
		}

		if err := dbTx.Model(&model.DocumentVerification{}).
			Where("transaction_id = ? AND document_kind = ?", tx.ID, documentKind).
			Select("COALESCE(MAX(document_version), 0)").
			Scan(&verification.DocumentVersion).Error; err != nil {
			return fmt.Errorf("gagal menentukan versi dokumen verifikasi: %w", err)
		}
		verification.DocumentVersion++
		verification.TransactionID = tx.ID
		verification.DocumentKind = documentKind
		verification.DocType = tx.DocType
		if tx.DocNumber != nil {
			verification.DocNumber = strings.TrimSpace(*tx.DocNumber)
		}
		if verification.DocNumber == "" {
			return fmt.Errorf("nomor dokumen belum tersedia untuk verifikasi")
		}
		verification.TokenHash = documentverification.HashToken(token)
		verification.DocumentSHA256 = documentHash
		verification.PDFReference = pdfReference
		verification.SignerSnapshot = string(snapshotJSON)
		verification.IssuedBy = issuedBy
		verification.IssuedAt = time.Now().UTC()
		verification.Status = "PENDING"
		verification.CreatedAt = verification.IssuedAt

		if err := dbTx.Create(&verification).Error; err != nil {
			return fmt.Errorf("gagal menyimpan verifikasi dokumen: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &verification, nil
}

func (h *TransactionHandler) createPendingSignatureVerifications(
	documentVerificationID uuid.UUID,
	signers []tug9SignatureVerification,
) error {
	if len(signers) == 0 {
		return nil
	}
	records := make([]model.DocumentSignatureVerification, 0, len(signers))
	for _, signer := range signers {
		records = append(records, model.DocumentSignatureVerification{
			DocumentVerificationID: documentVerificationID,
			Stage:                  signer.Stage,
			ActorID:                signer.ActorID,
			SignerName:             signer.Name,
			SignerTitle:            signer.Title,
			SignedAt:               signer.SignedAt,
			TokenHash:              documentverification.HashToken(signer.Token),
			Status:                 "PENDING",
			CreatedAt:              time.Now().UTC(),
		})
	}
	if err := h.db.Create(&records).Error; err != nil {
		return fmt.Errorf("gagal menyimpan QR verifikasi tanda tangan: %w", err)
	}
	return nil
}

func (h *TransactionHandler) activateDocumentVerifications(
	verifications []*model.DocumentVerification,
	transactionID uuid.UUID,
	c *gin.Context,
) error {
	if len(verifications) == 0 {
		return fmt.Errorf("tidak ada catatan verifikasi dokumen yang akan diaktifkan")
	}
	var revokedBy *uuid.UUID
	if actor := actorID(c); actor != nil {
		revokedBy = actor
	}
	now := time.Now().UTC()
	return h.db.Transaction(func(dbTx *gorm.DB) error {
		for _, verification := range verifications {
			if verification == nil || verification.DocumentKind == "" {
				return fmt.Errorf("jenis dokumen verifikasi tidak tersedia")
			}
			if err := dbTx.Model(&model.DocumentVerification{}).
				Where("transaction_id = ? AND document_kind = ? AND status = ?", transactionID, verification.DocumentKind, "ACTIVE").
				Updates(map[string]interface{}{
					"status":            "REVOKED",
					"revoked_at":        now,
					"revoked_by":        revokedBy,
					"revocation_reason": "Digantikan oleh versi dokumen yang lebih baru.",
				}).Error; err != nil {
				return fmt.Errorf("gagal mencabut verifikasi dokumen %s yang lama: %w", verification.DocumentKind, err)
			}
			if err := dbTx.Model(&model.DocumentSignatureVerification{}).
				Where("document_verification_id IN (?) AND status = ?", dbTx.Model(&model.DocumentVerification{}).
					Select("id").Where("transaction_id = ? AND document_kind = ? AND status = ?", transactionID, verification.DocumentKind, "REVOKED"), "ACTIVE").
				Update("status", "REVOKED").Error; err != nil {
				return fmt.Errorf("gagal mencabut QR tanda tangan dokumen %s yang lama: %w", verification.DocumentKind, err)
			}

			result := dbTx.Model(&model.DocumentVerification{}).
				Where("id = ? AND transaction_id = ? AND document_kind = ? AND status = ?", verification.ID, transactionID, verification.DocumentKind, "PENDING").
				Updates(map[string]interface{}{"status": "ACTIVE"})
			if result.Error != nil {
				return fmt.Errorf("gagal mengaktifkan verifikasi dokumen %s: %w", verification.DocumentKind, result.Error)
			}
			if result.RowsAffected != 1 {
				return fmt.Errorf("catatan verifikasi %s sementara tidak ditemukan atau sudah berubah", verification.DocumentKind)
			}
			if err := dbTx.Model(&model.DocumentSignatureVerification{}).
				Where("document_verification_id = ? AND status = ?", verification.ID, "PENDING").
				Update("status", "ACTIVE").Error; err != nil {
				return fmt.Errorf("gagal mengaktifkan QR tanda tangan dokumen %s: %w", verification.DocumentKind, err)
			}
		}
		return nil
	})
}

func (h *TransactionHandler) revokePendingDocumentVerification(verificationID uuid.UUID, reason string) error {
	now := time.Now().UTC()
	result := h.db.Model(&model.DocumentVerification{}).
		Where("id = ? AND status = ?", verificationID, "PENDING").
		Updates(map[string]interface{}{
			"status":            "REVOKED",
			"revoked_at":        now,
			"revocation_reason": reason,
		})
	if result.Error != nil {
		return fmt.Errorf("gagal menonaktifkan verifikasi dokumen sementara: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("catatan verifikasi sementara tidak ditemukan atau sudah berubah")
	}
	if err := h.db.Model(&model.DocumentSignatureVerification{}).
		Where("document_verification_id = ? AND status = ?", verificationID, "PENDING").
		Update("status", "REVOKED").Error; err != nil {
		return fmt.Errorf("gagal mencabut QR tanda tangan sementara: %w", err)
	}
	return nil
}

// safeActorString mengembalikan UUID aktor atau string kosong.
func safeActorString(c *gin.Context) string {
	if id := actorID(c); id != nil {
		return id.String()
	}
	return ""
}
