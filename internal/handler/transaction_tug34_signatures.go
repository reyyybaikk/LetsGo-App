package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"letsgo-backend-go/internal/documentverification"
	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/pkg/pdf"
	"letsgo-backend-go/pkg/storage"
)

type tug34SecondarySignature struct {
	Stage            string     `gorm:"column:stage" json:"stage"`
	ActorID          *uuid.UUID `gorm:"column:actor_id" json:"actor_id,omitempty"`
	Name             string     `gorm:"column:signer_name" json:"signer_name"`
	Title            string     `gorm:"column:role_title" json:"role_title"`
	Reference        string     `gorm:"column:signature_reference" json:"-"`
	SignedAt         time.Time  `gorm:"column:signed_at" json:"signed_at"`
	ReuseSourceStage string     `gorm:"-" json:"-"`
}

type tug34TUG4SignatureTask struct {
	Stage         string     `json:"stage"`
	Name          string     `json:"name"`
	Title         string     `json:"role_title"`
	Signed        bool       `json:"signed"`
	CanSign       bool       `json:"can_sign"`
	CanCreateLink bool       `json:"can_create_link"`
	SignedAt      *time.Time `json:"signed_at,omitempty"`
}

var tug34TUG4RepeatStages = []string{
	"committee_member_1",
	"committee_member_3",
	"committee_member_4",
	"committee_member_5",
}

type tug34CoreSignerSnapshot struct {
	ActorID  *uuid.UUID
	Name     string
	Title    string
	SignedAt time.Time
}

func requiredTUG34TUG4MemberStages(reused map[string]tug34SecondarySignature) []string {
	required := make([]string, 0, len(tug34TUG4RepeatStages))
	for _, stage := range tug34TUG4RepeatStages {
		if _, isReused := reused[stage]; isReused {
			continue
		}
		required = append(required, stage)
	}
	return required
}

func tug34CommitteeStageForSigner(members []pdf.TUG4CommitteeMember, signerName string) string {
	if strings.TrimSpace(signerName) == "" {
		return ""
	}
	for memberIndex, member := range members {
		if memberIndex == 1 || !strings.EqualFold(strings.TrimSpace(member.Name), strings.TrimSpace(signerName)) {
			continue
		}
		return fmt.Sprintf("committee_member_%d", memberIndex+1)
	}
	return ""
}

func reusedTUG34CommitteeSignatures(
	members []pdf.TUG4CommitteeMember,
	coreSigners map[string]tug34CoreSignerSnapshot,
) map[string]tug34SecondarySignature {
	reused := make(map[string]tug34SecondarySignature)
	for _, sourceStage := range []string{"inspector", "approval"} {
		signer := coreSigners[sourceStage]
		if signer.ActorID == nil || strings.TrimSpace(signer.Name) == "" || signer.SignedAt.IsZero() {
			continue
		}
		stage := tug34CommitteeStageForSigner(members, signer.Name)
		if stage == "" {
			continue
		}
		if _, alreadyReused := reused[stage]; alreadyReused {
			continue
		}
		memberIndex, err := strconv.Atoi(strings.TrimPrefix(stage, "committee_member_"))
		if err != nil || memberIndex < 1 || memberIndex > len(members) {
			continue
		}
		title := strings.TrimSpace(signer.Title)
		if title == "" {
			title = members[memberIndex-1].Position
		}
		reused[stage] = tug34SecondarySignature{
			Stage: stage, ActorID: signer.ActorID, Name: signer.Name,
			Title: title, SignedAt: signer.SignedAt, ReuseSourceStage: sourceStage,
		}
	}
	return reused
}

func nextTUG34TUG4SigningStage(required []string, signatures map[string]tug34SecondarySignature) string {
	for _, stage := range required {
		if _, signed := signatures[stage]; !signed {
			return stage
		}
	}
	return ""
}

func isTUG34SecondaryStage(stage string) bool {
	for _, candidate := range tug34TUG4RepeatStages {
		if candidate == stage {
			return true
		}
	}
	return false
}

func (h *TransactionHandler) tug34SecondarySignatures(transactionID uuid.UUID) (map[string]tug34SecondarySignature, error) {
	return loadTUG34SecondarySignatures(h.db, transactionID)
}

func loadTUG34SecondarySignatures(db *gorm.DB, transactionID uuid.UUID) (map[string]tug34SecondarySignature, error) {
	var events []tug34SecondarySignature
	if err := db.Raw(`
		SELECT audit.reason AS stage,
		       audit.actor_id,
		       COALESCE(NULLIF(btrim(audit.new_values->>'signer_name'), ''), account.full_name, '') AS signer_name,
		       COALESCE(NULLIF(btrim(audit.new_values->>'role_title'), ''), '') AS role_title,
		       COALESCE(audit.new_values->>'signature_reference', '') AS signature_reference,
		       audit.created_at AS signed_at
		FROM public.transaction_audit_events AS audit
		LEFT JOIN public.users AS account ON account.id = audit.actor_id
		WHERE audit.transaction_id = ?
		  AND audit.event_type = 'SIGNED'
		  AND audit.reason IN ('committee_member_1', 'committee_member_3', 'committee_member_4', 'committee_member_5')
		ORDER BY audit.created_at DESC
	`, transactionID).Scan(&events).Error; err != nil {
		return nil, fmt.Errorf("gagal membaca tanda tangan tahap TUG-4: %w", err)
	}
	signatures := make(map[string]tug34SecondarySignature, len(events))
	for _, event := range events {
		if _, exists := signatures[event.Stage]; !exists {
			signatures[event.Stage] = event
		}
	}
	return signatures, nil
}

func tug34CoreSignerSnapshotFromDB(db *gorm.DB, transactionID uuid.UUID, stage string) (tug34CoreSignerSnapshot, error) {
	var signer tug34CoreSignerSnapshot
	if err := db.Raw(`
		SELECT audit.actor_id,
		       COALESCE(account.full_name, '') AS name,
		       COALESCE(NULLIF(btrim(officer.role_title), ''), '') AS title,
		       audit.created_at AS signed_at
		FROM public.transaction_audit_events AS audit
		LEFT JOIN public.users AS account ON account.id = audit.actor_id
		LEFT JOIN public.transactions AS tx ON tx.id = audit.transaction_id
		LEFT JOIN public.operational_units AS target_unit ON target_unit.id = tx.target_unit_id
		LEFT JOIN LATERAL (
			SELECT assigned.role_title
			FROM public.warehouse_officers AS assigned
			WHERE assigned.user_id = audit.actor_id
			  AND assigned.warehouse_id = COALESCE(target_unit.warehouse_id, tx.target_warehouse_id)
			  AND assigned.position_type = CASE audit.reason
			      WHEN 'warehouse_head' THEN 'PIC_GUDANG'
			      WHEN 'inspector' THEN 'PEMERIKSA'
			      WHEN 'approval' THEN 'MANAGER'
			      WHEN 'recipient' THEN 'PIC_GUDANG'
			  END
			  AND assigned.is_active
			ORDER BY assigned.id
			LIMIT 1
		) AS officer ON TRUE
		WHERE audit.transaction_id = ?
		  AND audit.event_type = 'SIGNED'
		  AND audit.reason = ?
		ORDER BY audit.created_at DESC
		LIMIT 1
	`, transactionID, stage).Scan(&signer).Error; err != nil {
		return tug34CoreSignerSnapshot{}, fmt.Errorf("gagal membaca penanda tangan tahap %s TUG-3: %w", stage, err)
	}
	return signer, nil
}

func tug34ReusedCommitteeSignatures(
	db *gorm.DB,
	tx *model.Transaction,
	members []pdf.TUG4CommitteeMember,
) (map[string]tug34SecondarySignature, error) {
	coreSigners := make(map[string]tug34CoreSignerSnapshot, 2)
	for _, sourceStage := range []string{"inspector", "approval"} {
		signer, err := tug34CoreSignerSnapshotFromDB(db, tx.ID, sourceStage)
		if err != nil {
			return nil, err
		}
		coreSigners[sourceStage] = signer
	}
	return reusedTUG34CommitteeSignatures(members, coreSigners), nil
}

func (h *TransactionHandler) canSignTUG34SecondaryStage(c *gin.Context, tx *model.Transaction, stage string) bool {
	if !isTUG34VersionTwo(tx) ||
		tx.Status != "APPROVED" ||
		tx.PdfTug3URL == nil || strings.TrimSpace(*tx.PdfTug3URL) == "" ||
		tx.PhotoItemURL == nil || strings.TrimSpace(*tx.PhotoItemURL) == "" ||
		tx.PhotoDeliveryOrderURL == nil || strings.TrimSpace(*tx.PhotoDeliveryOrderURL) == "" {
		return false
	}
	switch stage {
	case "committee_member_1", "committee_member_3", "committee_member_4", "committee_member_5":
		return h.canSignTUG34CommitteeStage(c, tx, stage)
	default:
		return false
	}
}

func (h *TransactionHandler) canSignTUG34CommitteeStage(c *gin.Context, tx *model.Transaction, stage string) bool {
	claims := currentClaims(c)
	if h.db == nil || claims == nil || tx.ProjectCategory == nil || tx.TargetWarehouseID == nil {
		return false
	}
	indexByStage := map[string]int{
		"committee_member_1": 1,
		"committee_member_3": 3,
		"committee_member_4": 4,
		"committee_member_5": 5,
	}
	memberIndex, exists := indexByStage[stage]
	if !exists {
		return false
	}
	members, err := tug34CommitteeForProject(strings.ToUpper(strings.TrimSpace(*tx.ProjectCategory)))
	if err != nil || len(members) < memberIndex {
		return false
	}
	member := members[memberIndex-1]
	var allowed bool
	query := `
		SELECT EXISTS (
			SELECT 1
			FROM public.users AS account
			WHERE account.is_active
			  AND lower(btrim(account.full_name)) = lower(btrim(?))
			  AND lower(btrim(account.full_name)) = lower(btrim(?))
		)`
	args := []interface{}{member.Name, signerAccountName(claims)}
	if strings.EqualFold(strings.TrimSpace(member.Name), "Norman") {
		query = `
			SELECT EXISTS (
				SELECT 1
				FROM public.users AS account
				JOIN public.warehouse_officers AS officer ON officer.user_id = account.id
				WHERE account.is_active
				  AND lower(btrim(account.full_name)) = lower(btrim(?))
				  AND lower(btrim(account.full_name)) = lower(btrim(?))
				  AND officer.warehouse_id = ?
				  AND officer.is_active
			)`
		args = append(args, *tx.TargetWarehouseID)
	}
	if err := h.db.Raw(query, args...).Scan(&allowed).Error; err != nil {
		return false
	}
	return allowed
}

func (h *TransactionHandler) tug34TUG4SignatureTasks(
	c *gin.Context,
	tx *model.Transaction,
) ([]tug34TUG4SignatureTask, string) {
	if !isTUG34VersionTwo(tx) {
		return nil, ""
	}
	if tx.ProjectCategory == nil || strings.TrimSpace(*tx.ProjectCategory) == "" {
		return nil, "Kategori proyek TUG-3/4 belum tersimpan. Hubungi admin agar daftar tanda tangan TUG-4 dapat dibuat."
	}
	signatures, err := h.tug34SecondarySignatures(tx.ID)
	if err != nil {
		slog.Error("failed to load TUG-4 signature tasks", "transaction_id", tx.ID, "error", err)
		return nil, "Daftar tanda tangan TUG-4 gagal dimuat. Coba muat ulang atau hubungi admin."
	}
	members, err := tug34CommitteeForProject(strings.ToUpper(strings.TrimSpace(*tx.ProjectCategory)))
	if err != nil {
		slog.Error("invalid TUG-3/4 project category", "transaction_id", tx.ID, "error", err)
		return nil, "Kategori proyek TUG-3/4 tidak dikenali. Hubungi admin."
	}
	reused, err := tug34ReusedCommitteeSignatures(h.db, tx, members)
	if err != nil {
		slog.Error("failed to evaluate TUG-3 signer reuse for TUG-4", "transaction_id", tx.ID, "error", err)
		return nil, "Data tanda tangan TUG-3 belum dapat diperiksa untuk menyiapkan TUG-4. Coba muat ulang."
	}
	tasks := make([]tug34TUG4SignatureTask, 0, len(members))
	nextStage := nextTUG34TUG4SigningStage(requiredTUG34TUG4MemberStages(reused), signatures)
	for _, member := range members {
		stage := fmt.Sprintf("committee_member_%s", strings.TrimPrefix(member.Role, "Anggota"))
		if strings.EqualFold(strings.TrimSpace(member.Name), "Norman") && tx.TargetWarehouseID != nil {
			if err := h.db.Raw(`
				SELECT officer.role_title
				FROM public.users AS account
				JOIN public.warehouse_officers AS officer ON officer.user_id = account.id
				WHERE lower(btrim(account.full_name)) = lower(btrim(?))
				  AND officer.warehouse_id = ?
				  AND officer.is_active
				  AND NULLIF(btrim(officer.role_title), '') IS NOT NULL
				ORDER BY officer.id
				LIMIT 1
			`, member.Name, *tx.TargetWarehouseID).Scan(&member.Position).Error; err != nil {
				slog.Error("failed to load Norman's TUG-4 role title", "transaction_id", tx.ID, "error", err)
			}
		}
		if member.Role == "Anggota2" {
			signed := tx.SigWarehouseHeadURL != nil && strings.TrimSpace(*tx.SigWarehouseHeadURL) != ""
			var signedAt *time.Time
			if signed {
				snapshot, err := tug34CoreSignerSnapshotFromDB(h.db, tx.ID, "warehouse_head")
				if err != nil {
					slog.Error("failed to load TUG-3 warehouse-head signer for TUG-4", "transaction_id", tx.ID, "error", err)
				} else {
					if snapshot.Name != "" {
						member.Name = snapshot.Name
					}
					if snapshot.Title != "" {
						member.Position = snapshot.Title
					}
					signedAt = optionalTime(snapshot.SignedAt, true)
				}
			}
			tasks = append(tasks, tug34TUG4SignatureTask{
				Stage: "committee_member_2", Name: member.Name, Title: member.Position,
				Signed: signed, SignedAt: signedAt,
			})
			continue
		}
		signature, signed := signatures[stage]
		if reusedSignature, isReused := reused[stage]; isReused {
			signature, signed = reusedSignature, true
		}
		tasks = append(tasks, tug34TUG4SignatureTask{
			Stage: stage, Name: firstNonEmpty(signature.Name, member.Name),
			Title: firstNonEmpty(signature.Title, member.Position), Signed: signed,
			CanSign:  !signed && nextStage == stage && h.canSignTUG34SecondaryStage(c, tx, stage),
			SignedAt: optionalTime(signature.SignedAt, signed),
		})
	}
	return tasks, ""
}

func optionalTime(value time.Time, present bool) *time.Time {
	if !present || value.IsZero() {
		return nil
	}
	return &value
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func (h *TransactionHandler) recordTUG34SecondarySignature(
	c *gin.Context,
	tx *model.Transaction,
	actorID uuid.UUID,
	stage string,
	reference string,
	claimsName string,
) error {
	if !h.canSignTUG34SecondaryStage(c, tx, stage) {
		return fmt.Errorf("akun tidak berwenang menandatangani tahap TUG-4 ini")
	}
	return h.db.Transaction(func(dbTx *gorm.DB) error {
		var lockedID string
		if err := dbTx.Raw("SELECT id FROM public.transactions WHERE id = ? FOR UPDATE", tx.ID).Scan(&lockedID).Error; err != nil {
			return err
		}
		if lockedID == "" {
			return fmt.Errorf("transaksi tidak ditemukan")
		}
		var exists bool
		if err := dbTx.Raw(`
			SELECT EXISTS (
				SELECT 1 FROM public.transaction_audit_events
				WHERE transaction_id = ? AND event_type = 'SIGNED' AND reason = ?
			)`, tx.ID, stage).Scan(&exists).Error; err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("tahap tanda tangan TUG-4 ini sudah ditandatangani")
		}
		signatures, err := loadTUG34SecondarySignatures(dbTx, tx.ID)
		if err != nil {
			return err
		}
		members, err := tug34CommitteeForProject(strings.ToUpper(strings.TrimSpace(valueOrEmpty(tx.ProjectCategory))))
		if err != nil {
			return err
		}
		reused, err := tug34ReusedCommitteeSignatures(dbTx, tx, members)
		if err != nil {
			return err
		}
		if _, isReused := reused[stage]; isReused {
			return fmt.Errorf("tanda tangan anggota ini sudah tercatat pada TUG-3")
		}
		requiredStages := requiredTUG34TUG4MemberStages(reused)
		if nextStage := nextTUG34TUG4SigningStage(requiredStages, signatures); nextStage != stage {
			return fmt.Errorf("tanda tangan TUG-4 harus berurutan; tahap berikutnya adalah %s", nextStage)
		}
		title := ""
		name := strings.TrimSpace(claimsName)
		if strings.HasPrefix(stage, "committee_member_") {
			index := strings.TrimPrefix(stage, "committee_member_")
			members, err := tug34CommitteeForProject(strings.ToUpper(strings.TrimSpace(valueOrEmpty(tx.ProjectCategory))))
			if err != nil {
				return err
			}
			var memberIndex int
			if _, err := fmt.Sscanf(index, "%d", &memberIndex); err != nil || memberIndex < 1 || memberIndex > len(members) {
				return fmt.Errorf("anggota komite TUG-4 tidak valid")
			}
			name = members[memberIndex-1].Name
			if strings.EqualFold(name, "Norman") {
				officerTitle, err := h.tug34OfficerRoleTitle(dbTx, tx, actorID, "")
				if err != nil {
					return fmt.Errorf("gagal membaca role_title Norman: %w", err)
				}
				if officerTitle != "" {
					title = officerTitle
				} else {
					title = members[memberIndex-1].Position
				}
			} else {
				title = members[memberIndex-1].Position
			}
		}
		if name == "" || title == "" {
			return fmt.Errorf("nama atau jabatan penanda tangan TUG-4 tidak tersedia")
		}
		now := time.Now().UTC()
		newValues, err := json.Marshal(map[string]interface{}{
			"signature_reference": reference,
			"signer_name":         name,
			"role_title":          title,
			"stage":               stage,
		})
		if err != nil {
			return err
		}
		reason := stage
		return dbTx.Create(&model.TransactionAuditEvent{
			TransactionID:  tx.ID,
			ActorID:        &actorID,
			EventType:      "SIGNED",
			Reason:         &reason,
			PreviousValues: stringPointer("{}"),
			NewValues:      stringPointer(string(newValues)),
			CreatedAt:      now,
		}).Error
	})
}

func (h *TransactionHandler) tug34OfficerRoleTitle(db *gorm.DB, tx *model.Transaction, actorID uuid.UUID, position string) (string, error) {
	var title string
	query := `
		SELECT role_title FROM public.warehouse_officers
		WHERE user_id = ? AND warehouse_id = ? AND is_active
		  AND NULLIF(btrim(role_title), '') IS NOT NULL`
	args := []interface{}{actorID, tx.TargetWarehouseID}
	if position != "" {
		query += " AND position_type = ?"
		args = append(args, position)
	}
	query += " ORDER BY id LIMIT 1"
	if err := db.Raw(query, args...).Scan(&title).Error; err != nil {
		return "", err
	}
	return strings.TrimSpace(title), nil
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (h *TransactionHandler) tug34SecondarySignaturesComplete(txID uuid.UUID) (bool, error) {
	var tx model.Transaction
	if err := h.db.Select("id", "project_category").First(&tx, "id = ?", txID).Error; err != nil {
		return false, fmt.Errorf("gagal membaca kategori transaksi TUG-3/4: %w", err)
	}
	members, err := tug34CommitteeForProject(strings.ToUpper(strings.TrimSpace(valueOrEmpty(tx.ProjectCategory))))
	if err != nil {
		return false, err
	}
	reused, err := tug34ReusedCommitteeSignatures(h.db, &tx, members)
	if err != nil {
		return false, err
	}
	signatures, err := h.tug34SecondarySignatures(txID)
	if err != nil {
		return false, err
	}
	for _, stage := range requiredTUG34TUG4MemberStages(reused) {
		if _, exists := signatures[stage]; !exists {
			return false, nil
		}
	}
	return true, nil
}

func digitalSignaturePlaceholder() ([]byte, error) {
	var placeholder bytes.Buffer
	if err := png.Encode(&placeholder, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		return nil, err
	}
	return placeholder.Bytes(), nil
}

func (h *TransactionHandler) publishTUG34TUG3(c *gin.Context, tx *model.Transaction) (map[string]interface{}, error) {
	if !isTUG34VersionTwo(tx) || tx.Status != "APPROVED" {
		return nil, fmt.Errorf("transaksi TUG-3/4 belum siap menerbitkan PDF TUG-3")
	}
	if tx.PdfTug3URL != nil && strings.TrimSpace(*tx.PdfTug3URL) != "" {
		signedURL := storage.SignedURL(*tx.PdfTug3URL, requestBaseURL(c))
		return map[string]interface{}{
			"id":                  tx.ID,
			"doc_number":          tx.DocNumber,
			"status":              tx.Status,
			"pdf_tug3_url":        signedURL,
			"pdf_tug3_signed_url": signedURL,
		}, nil
	}
	if tx.PhotoItemURL == nil || strings.TrimSpace(*tx.PhotoItemURL) == "" ||
		tx.PhotoDeliveryOrderURL == nil || strings.TrimSpace(*tx.PhotoDeliveryOrderURL) == "" {
		return nil, fmt.Errorf("foto barang dan surat jalan wajib diunggah sebelum PDF TUG-3 diterbitkan")
	}
	if missing := missingPublicationSignatures(tx); len(missing) > 0 {
		return nil, fmt.Errorf("incomplete signatures: %s", strings.Join(missing, ", "))
	}
	if _, err := callRPC(h.db, "prepare_transaction_publication", map[string]interface{}{
		"transaction_id": tx.ID.String(),
		"actor_id":       safeActorString(c),
	}); err != nil {
		return nil, err
	}
	var updated model.Transaction
	if err := h.baseTransactionQuery().First(&updated, "id = ?", tx.ID).Error; err != nil {
		return nil, err
	}
	signers, err := h.prepareTUG9SignatureVerifications(&updated)
	if err != nil {
		return nil, err
	}
	token, err := documentverification.GenerateToken()
	if err != nil {
		return nil, err
	}
	verificationURL, err := documentverification.VerificationURL(os.Getenv("PUBLIC_VERIFICATION_BASE_URL"), token)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	if c != nil && c.Request != nil {
		ctx = c.Request.Context()
	}
	docNumber := ""
	if updated.DocNumber != nil {
		docNumber = strings.TrimSpace(*updated.DocNumber)
	}
	pdfBytes, err := renderTUG3TransactionPdf(ctx, &updated, docNumber, signers)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(storage.DirDocument, updated.ID.String())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("gagal membuat direktori PDF TUG-3: %w", err)
	}
	filename := uuid.NewString() + "-tug3.pdf"
	absolute := filepath.Join(dir, filename)
	if err := os.WriteFile(absolute, pdfBytes, 0o644); err != nil {
		return nil, fmt.Errorf("gagal menyimpan PDF TUG-3: %w", err)
	}
	reference := storage.DocumentReference(updated.ID.String(), filename)
	hash, err := documentverification.HashFile(absolute)
	if err != nil {
		_ = os.Remove(absolute)
		return nil, err
	}
	snapshot := make([]verificationSigner, 0, len(signers))
	for _, signer := range signers {
		snapshot = append(snapshot, signer.snapshot())
	}
	verification, err := h.createPendingDocumentVerification(&updated, c, token, hash, reference, "TUG3", snapshot)
	if err != nil {
		_ = os.Remove(absolute)
		return nil, err
	}
	if err := h.createPendingSignatureVerifications(verification.ID, signers); err != nil {
		_ = h.revokePendingDocumentVerification(verification.ID, "Gagal menyimpan QR tanda tangan TUG-3.")
		_ = os.Remove(absolute)
		return nil, err
	}
	if err := h.db.Model(&model.Transaction{}).Where("id = ?", updated.ID).Update("pdf_tug3_url", reference).Error; err != nil {
		_ = h.revokePendingDocumentVerification(verification.ID, "Gagal menyimpan referensi PDF TUG-3.")
		_ = os.Remove(absolute)
		return nil, err
	}
	if err := h.activateDocumentVerifications([]*model.DocumentVerification{verification}, updated.ID, c); err != nil {
		return nil, fmt.Errorf("PDF TUG-3 tersimpan, tetapi verifikasi belum aktif: %w", err)
	}
	signedURL := storage.SignedURL(reference, requestBaseURL(c))
	return map[string]interface{}{
		"id":                        updated.ID,
		"doc_number":                updated.DocNumber,
		"status":                    updated.Status,
		"pdf_tug3_url":              signedURL,
		"pdf_tug3_signed_url":       signedURL,
		"pdf_tug3_verification_url": verificationURL,
		"pdf_tug3_sha256":           hash,
	}, nil
}

func (h *TransactionHandler) prepareTUG34TUG4SignatureVerifications(tx *model.Transaction) ([]tug9SignatureVerification, error) {
	core, err := h.prepareTUG9SignatureVerifications(tx)
	if err != nil {
		return nil, err
	}
	members, err := tug34CommitteeForProject(strings.ToUpper(strings.TrimSpace(valueOrEmpty(tx.ProjectCategory))))
	if err != nil {
		return nil, err
	}
	reused, err := tug34ReusedCommitteeSignatures(h.db, tx, members)
	if err != nil {
		return nil, err
	}
	signatures, err := h.tug34SecondarySignatures(tx.ID)
	if err != nil {
		return nil, err
	}
	coreByStage := make(map[string]tug9SignatureVerification, len(core))
	signers := make([]tug9SignatureVerification, 0, 6)
	for _, signer := range core {
		coreByStage[signer.Stage] = signer
		if signer.Stage == "warehouse_head" {
			signers = append(signers, signer)
		}
	}
	if manager, exists := coreByStage["approval"]; exists {
		signers = append(signers, manager)
	}
	for _, stage := range tug34TUG4RepeatStages {
		if reusedSignature, isReused := reused[stage]; isReused {
			if reusedSignature.ReuseSourceStage == "approval" {
				continue
			}
			sourceSigner, exists := coreByStage[reusedSignature.ReuseSourceStage]
			if !exists || sourceSigner.ActorID == nil || sourceSigner.Token == "" || len(sourceSigner.QRCode) == 0 {
				return nil, fmt.Errorf("tanda tangan tahap %s TUG-3 belum dapat digunakan kembali untuk %s", reusedSignature.ReuseSourceStage, stage)
			}
			sourceSigner.Stage = stage
			sourceSigner.ActorID = reusedSignature.ActorID
			sourceSigner.Name = reusedSignature.Name
			sourceSigner.Title = reusedSignature.Title
			sourceSigner.SignedAt = reusedSignature.SignedAt
			signers = append(signers, sourceSigner)
			continue
		}
		signature, exists := signatures[stage]
		if !exists || signature.ActorID == nil || signature.SignedAt.IsZero() ||
			strings.TrimSpace(signature.Name) == "" || strings.TrimSpace(signature.Title) == "" {
			return nil, fmt.Errorf("catatan tanda tangan TUG-4 %s belum lengkap", stage)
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
		signers = append(signers, tug9SignatureVerification{
			Stage: stage, ActorID: signature.ActorID, Name: signature.Name,
			Title: signature.Title, SignedAt: signature.SignedAt, Token: token, QRCode: qrCode,
		})
	}
	return signers, nil
}
