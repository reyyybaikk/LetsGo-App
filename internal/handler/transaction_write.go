package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/pkg/pdf"
	"letsgo-backend-go/pkg/storage"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// jsonMarshal dan jsonUnmarshal dibungkus agar mudah diganti bila perlu.
func jsonMarshal(value interface{}) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func jsonUnmarshal(raw string, out interface{}) error {
	return json.Unmarshal([]byte(raw), out)
}

// ---------------------------------------------------------------------------
// POST /api/transactions/create
// ---------------------------------------------------------------------------

type createTransactionItem struct {
	ItemID       string  `json:"item_id" binding:"required"`
	Quantity     float64 `json:"quantity" binding:"required"`
	UnitPrice    float64 `json:"unit_price"`
	Condition    string  `json:"condition"`
	Remarks      string  `json:"remarks"`
	ItemPhotoURL *string `json:"item_photo_url"`
}

type createTransactionRequest struct {
	DocType               string                  `json:"doc_type" binding:"required"`
	TransactionDate       *string                 `json:"transaction_date"`
	SourceWarehouseID     *string                 `json:"source_warehouse_id"`
	TargetWarehouseID     *string                 `json:"target_warehouse_id"`
	TargetUnitID          *string                 `json:"target_unit_id"`
	VendorID              *string                 `json:"vendor_id"`
	ContractID            *string                 `json:"contract_id"`
	RequestReference      *string                 `json:"request_reference"`
	WorkName              *string                 `json:"work_name"`
	FunctionName          *string                 `json:"function_name"`
	HandedOverBy          *string                 `json:"handed_over_by"`
	RecipientName         *string                 `json:"recipient_name"`
	InspectorName         *string                 `json:"inspector_name"`
	ProjectCategory       *string                 `json:"project_category"`
	PhotoDeliveryOrderURL *string                 `json:"photo_delivery_order_url"`
	PhotoItemURL          *string                 `json:"photo_item_url"`
	SigInspectorURL       *string                 `json:"sig_inspector_url"`
	SigRecipientURL       *string                 `json:"sig_recipient_url"`
	Items                 []createTransactionItem `json:"items" binding:"required"`
}

// CreateTransaction menangani POST /api/transactions/create.
//
// Seluruh penulisan dilakukan oleh fungsi PostgreSQL
// (create_transaction_draft_with_items atau create_transaction_with_items) agar
// penomoran dokumen atomik dan tidak pernah bertabrakan.
//
// Stok penerimaan TUG 3/4 diposting oleh trigger setelah kedua foto bukti
// tersedia. Jenis transaksi lain tetap mengikuti trigger status yang berlaku.
func (h *TransactionHandler) CreateTransaction(c *gin.Context) {
	var req createTransactionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Input transaksi tidak valid: " + err.Error()})
		return
	}

	docType := strings.ToUpper(strings.TrimSpace(req.DocType))
	if !validDocTypes[docType] {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Jenis dokumen transaksi tidak valid."})
		return
	}
	if docType == "TUG3_4_PENERIMAAN" &&
		(trimmedPtr(req.PhotoItemURL) != nil || trimmedPtr(req.PhotoDeliveryOrderURL) != nil) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Foto TUG 3/4 harus diunggah setelah draft dibuat.",
		})
		return
	}
	if docType == "TUG8_MUTASI_KELUAR" &&
		(trimmedPtr(req.SigInspectorURL) != nil || trimmedPtr(req.SigRecipientURL) != nil) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Tanda tangan TUG-8 harus dicatat pada tahap workflow, bukan saat pembuatan draft.",
		})
		return
	}

	if len(req.Items) == 0 || len(req.Items) > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Transaksi harus memuat 1 sampai 100 item."})
		return
	}

	transactionDate := time.Now().Format("2006-01-02")
	if req.TransactionDate != nil && strings.TrimSpace(*req.TransactionDate) != "" {
		transactionDate = strings.TrimSpace(*req.TransactionDate)
	}

	itemPayload := make([]map[string]interface{}, 0, len(req.Items))
	for _, item := range req.Items {
		if _, err := uuid.Parse(strings.TrimSpace(item.ItemID)); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "ID material pada rincian item tidak valid."})
			return
		}
		if item.Quantity <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Jumlah pada rincian item harus lebih besar dari nol."})
			return
		}

		condition := strings.ToUpper(strings.TrimSpace(item.Condition))
		if condition == "" {
			condition = "BAIK"
		}
		entry := map[string]interface{}{
			"item_id":    strings.TrimSpace(item.ItemID),
			"quantity":   item.Quantity,
			"unit_price": item.UnitPrice,
			"condition":  condition,
		}
		if item.Remarks != "" {
			entry["remarks"] = item.Remarks
		}
		if item.ItemPhotoURL != nil && *item.ItemPhotoURL != "" {
			entry["item_photo_url"] = *item.ItemPhotoURL
		}
		itemPayload = append(itemPayload, entry)
	}

	payload := map[string]interface{}{
		"doc_type":         docType,
		"transaction_date": transactionDate,
		"items":            itemPayload,
	}
	if id := actorID(c); id != nil {
		payload["submitted_by"] = id.String()
	}
	assignUUID := func(key string, value *string) {
		if parsed := uuidPtr(value); parsed != nil {
			payload[key] = parsed.String()
		}
	}
	assignUUID("source_warehouse_id", req.SourceWarehouseID)
	assignUUID("target_warehouse_id", req.TargetWarehouseID)
	assignUUID("target_unit_id", req.TargetUnitID)
	assignUUID("vendor_id", req.VendorID)
	assignUUID("contract_id", req.ContractID)

	assignText := func(key string, value *string) {
		if trimmed := trimmedPtr(value); trimmed != nil {
			payload[key] = *trimmed
		}
	}
	assignText("request_reference", req.RequestReference)
	assignText("work_name", req.WorkName)
	assignText("function_name", req.FunctionName)
	assignText("handed_over_by", req.HandedOverBy)
	assignText("recipient_name", req.RecipientName)
	assignText("inspector_name", req.InspectorName)
	if docType != "TUG3_4_PENERIMAAN" {
		assignText("photo_delivery_order_url", req.PhotoDeliveryOrderURL)
		assignText("photo_item_url", req.PhotoItemURL)
	}
	assignText("sig_inspector_url", req.SigInspectorURL)
	assignText("sig_recipient_url", req.SigRecipientURL)

	if docType == "TUG3_4_PENERIMAAN" {
		projectCategory := ""
		if req.ProjectCategory != nil {
			projectCategory = strings.ToUpper(strings.TrimSpace(*req.ProjectCategory))
		}
		if !validTUG34ProjectCategory(projectCategory) {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Jenis proyek TUG 3/4 wajib dipilih."})
			return
		}
		payload["project_category"] = projectCategory
		payload["tug9_workflow_version"] = 2
		payload["tug9_workflow_stage"] = "warehouse_head"
	}

	// Dokumen bertahap dibuat sebagai DRAFT tanpa nomor; nomor dokumen baru
	// dialokasikan saat publikasi. Dokumen lain langsung memperoleh nomor.
	function := "create_transaction_with_items"
	if stagedDocTypes[docType] {
		function = "create_transaction_draft_with_items"
	}

	var result map[string]interface{}
	var err error
	if docType == "TUG3_4_PENERIMAAN" {
		err = h.db.Transaction(func(dbTx *gorm.DB) error {
			var rpcErr error
			result, rpcErr = callRPC(dbTx, function, payload)
			if rpcErr != nil {
				return rpcErr
			}
			transactionID, ok := result["id"].(string)
			if !ok || strings.TrimSpace(transactionID) == "" {
				return fmt.Errorf("create transaction RPC did not return an ID")
			}
			update := dbTx.Model(&model.Transaction{}).
				Where("id = ?", transactionID).
				Update("project_category", payload["project_category"])
			if update.Error != nil {
				return fmt.Errorf("failed to persist TUG 3/4 project category: %w", update.Error)
			}
			if update.RowsAffected != 1 {
				return fmt.Errorf("transaction was created but project category was not persisted")
			}
			return nil
		})
	} else {
		result, err = callRPC(h.db, function, payload)
	}
	if err != nil {
		workflowError(c, err, "Transaksi belum dapat disimpan.")
		return
	}

	invalidateAfterWrite()

	status, _ := result["status"].(string)
	message := "Dokumen berhasil dibuat"
	if status == "DRAFT" {
		message = "Draft transaksi berhasil disimpan. Dokumen belum terbit."
	} else if docNumber, ok := result["doc_number"].(string); ok && docNumber != "" {
		message = "Dokumen " + docNumber + " berhasil dibuat"
	}

	c.JSON(http.StatusCreated, gin.H{
		"success":     true,
		"message":     message,
		"transaction": result,
	})
}

// ---------------------------------------------------------------------------
// POST /api/transactions/:id/workflow
// ---------------------------------------------------------------------------

type workflowActionRequest struct {
	Action string  `json:"action" binding:"required"`
	Reason *string `json:"reason"`
}

// WorkflowAction menangani POST /api/transactions/:id/workflow.
func (h *TransactionHandler) WorkflowAction(c *gin.Context) {
	txUUID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "ID transaksi tidak valid."})
		return
	}

	var req workflowActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Aksi workflow wajib diisi."})
		return
	}

	action := strings.ToUpper(strings.TrimSpace(req.Action))
	actor := ""
	if id := actorID(c); id != nil {
		actor = id.String()
	}

	var tx model.Transaction
	if err := h.db.First(&tx, "id = ?", txUUID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Transaksi tidak ditemukan."})
		return
	}

	claims := currentClaims(c)
	if claims == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Sesi tidak valid."})
		return
	}

	if claims.HasRole("admin") {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Role Administrator hanya bertugas memantau dan tidak dapat mengubah alur workflow dokumen.",
		})
		return
	}

	if !isUserWarehouseAuthorized(claims, &tx) {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Akses ditolak: Anda tidak memiliki wewenang pada unit kerja transaksi ini.",
		})
		return
	}

	// Validasi Hak Akses Role terhadap Aksi Workflow
	switch action {
	case "SUBMIT":
		if !claims.HasRole("pic_gudang") && !claims.HasRole("lapangan") {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "Hanya PIC Gudang atau Petugas Lapangan yang berhak mengajukan dokumen ke tahap Verifikasi.",
			})
			return
		}
	case "VERIFY":
		if !claims.HasRole("pemeriksa") {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "Hanya Tim Pemeriksa yang berhak memverifikasi dokumen.",
			})
			return
		}
	case "APPROVE":
		if !claims.HasRole("manager") {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "Hanya Manager Unit yang berhak menyetujui dokumen.",
			})
			return
		}
	case "RETURN_FOR_CORRECTION":
		if !claims.HasRole("manager") {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "Hanya Manager Unit yang berhak mengembalikan dokumen untuk koreksi.",
			})
			return
		}
	case "PUBLISH":
		if !claims.HasRole("manager") {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "Hanya Manager Unit yang berhak menerbitkan nomor dan dokumen PDF resmi.",
			})
			return
		}
	}

	reason := ""
	if req.Reason != nil {
		reason = strings.TrimSpace(*req.Reason)
	}

	basePayload := map[string]interface{}{
		"transaction_id": tx.ID.String(),
		"actor_id":       actor,
	}

	var result map[string]interface{}
	var rpcErr error
	var message string

	switch action {
	case "SUBMIT", "VERIFY", "APPROVE":
		basePayload["action"] = action
		result, rpcErr = callRPC(h.db, "advance_transaction_workflow", basePayload)
		message = "Tahap workflow berhasil diubah."

	case "RETURN_FOR_CORRECTION":
		if len(reason) < 3 || len(reason) > 1000 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Alasan koreksi harus 3 sampai 1000 karakter."})
			return
		}
		basePayload["reason"] = reason
		if isTUG9VersionTwo(&tx) {
			result, rpcErr = callRPC(h.db, "return_tug9_transaction_for_correction", basePayload)
		} else if isTUG8VersionTwo(&tx) {
			result, rpcErr = callRPC(h.db, "return_tug8_transaction_for_correction_v2", basePayload)
		} else if isTUG34VersionTwo(&tx) {
			result, rpcErr = callRPC(h.db, "return_tug34_transaction_for_correction_v2", basePayload)
		} else {
			result, rpcErr = callRPC(h.db, "return_approved_transaction_for_correction", basePayload)
		}
		message = "Dokumen dikembalikan untuk koreksi."

	case "RESUME_CORRECTION":
		result, rpcErr = callRPC(h.db, "resume_transaction_correction", basePayload)
		message = "Koreksi dilanjutkan ke tahap berikutnya."

	case "PUBLISH":
		if tx.Status == "COMPLETED" {
			c.JSON(http.StatusOK, gin.H{
				"success": true,
				"message": "Dokumen sudah diterbitkan.",
				"transaction": gin.H{
					"id":             tx.ID.String(),
					"doc_number":     tx.DocNumber,
					"status":         tx.Status,
					"pdf_signed_url": storage.SignedURLPtr(tx.PdfTugDocURL, requestBaseURL(c)),
				},
			})
			return
		}
		var published map[string]interface{}
		var err error
		if isTUG34VersionTwo(&tx) &&
			(tx.PdfTug3URL == nil || strings.TrimSpace(*tx.PdfTug3URL) == "") {
			published, err = h.publishTUG34TUG3(c, &tx)
		} else {
			published, err = h.publishTransaction(c, &tx)
		}
		if err != nil {
			workflowError(c, err, "Dokumen belum dapat dipublikasikan.")
			return
		}
		invalidateAfterWrite()
		c.JSON(http.StatusOK, gin.H{
			"success":     true,
			"message":     "Dokumen resmi berhasil diterbitkan.",
			"transaction": published,
		})
		return

	default:
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Aksi workflow tidak dikenali."})
		return
	}

	if rpcErr != nil {
		workflowError(c, rpcErr, "Workflow transaksi gagal diproses.")
		return
	}

	invalidateAfterWrite()

	// Kembalikan detail terbaru agar antarmuka langsung tersinkron.
	var refreshed model.Transaction
	if err := h.baseTransactionQuery().First(&refreshed, "id = ?", txUUID).Error; err == nil {
		c.JSON(http.StatusOK, gin.H{
			"success":     true,
			"message":     message,
			"transaction": h.buildDetailPayload(c, &refreshed),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": message, "transaction": result})
}

// publishTransaction menjalankan alur publikasi: alokasi nomor dokumen,
// pembuatan berkas PDF resmi, lalu penandaan COMPLETED.
type tug9SignatureVerification struct {
	Stage    string
	ActorID  *uuid.UUID
	Name     string
	Title    string
	SignedAt time.Time
	Token    string
	QRCode   []byte
}

func (s tug9SignatureVerification) snapshot() verificationSigner {
	signedAt := s.SignedAt
	return verificationSigner{
		Stage:    s.Stage,
		Name:     s.Name,
		Title:    s.Title,
		SignedAt: &signedAt,
	}
}

func isTUG9VersionTwo(tx *model.Transaction) bool {
	return tx != nil &&
		tx.DocType == "TUG9_PEMAKAIAN" &&
		tx.Tug9WorkflowVersion != nil &&
		*tx.Tug9WorkflowVersion == 2
}

func isTUG8VersionTwo(tx *model.Transaction) bool {
	return tx != nil &&
		tx.DocType == "TUG8_MUTASI_KELUAR" &&
		tx.Tug8WorkflowVersion != nil &&
		*tx.Tug8WorkflowVersion == 2
}

// isTUG34VersionTwo mengembalikan true jika transaksi TUG3_4_PENERIMAAN
// menggunakan alur tiga tanda tangan V2 (warehouse_head → inspector → approval).
// Field tug9_workflow_version digunakan bersama untuk TUG3_4 agar tidak memerlukan
// kolom database baru; nilai 2 mengaktifkan alur V2.
func isTUG34VersionTwo(tx *model.Transaction) bool {
	return tx != nil &&
		tx.DocType == "TUG3_4_PENERIMAAN" &&
		tx.Tug9WorkflowVersion != nil &&
		*tx.Tug9WorkflowVersion == 2
}

func validTUG34ProjectCategory(category string) bool {
	switch category {
	case "KIT_AMC", "DISTRIBUSI", "GI_GP":
		return true
	default:
		return false
	}
}

func tug34CommitteeForProject(category string) ([]pdf.TUG4CommitteeMember, error) {
	var names [5]pdf.TUG4CommitteeMember
	switch category {
	case "KIT_AMC":
		names = [5]pdf.TUG4CommitteeMember{
			{Role: "Anggota1", Name: "Gusti M. Noor Arifin", Position: "Asman Ops KIT"},
			{Role: "Anggota2", Name: "Sofyan Hartopo", Position: "TL Adm. Log"},
			{Role: "Anggota3", Name: "Agus Tego Santoso", Position: "MUL KIT Tersebar KSKT"},
			{Role: "Anggota4", Name: "Muchlis Aditya", Position: "Adm. Log KIT"},
			{Role: "Anggota5", Name: "Maolana Ikhwani", Position: "TL Pusat Listrik Kotabaru"},
		}
	case "DISTRIBUSI":
		names = [5]pdf.TUG4CommitteeMember{
			{Role: "Anggota1", Name: "Akbar Kurnia Octavianto", Position: "MUL BJM"},
			{Role: "Anggota2", Name: "Sofyan Hartopo", Position: "TL Adm. Log"},
			{Role: "Anggota3", Name: "Suharji", Position: "TL Ops UL BJM"},
			{Role: "Anggota4", Name: "Norman", Position: "Admin Logistik / PIC Gudang"},
			{Role: "Anggota5", Name: "Siti Syeva", Position: "Operator Beyond KWH"},
		}
	case "GI_GP":
		names = [5]pdf.TUG4CommitteeMember{
			{Role: "Anggota1", Name: "Albar Ma'rifat", Position: "Asman Ops Distribusi, Transmisi & Pelayanan Pelanggan"},
			{Role: "Anggota2", Name: "Sofyan Hartopo", Position: "TL Adm. Log"},
			{Role: "Anggota3", Name: "Septiana Dewi Lestari", Position: "TL Keuangan & Adm."},
			{Role: "Anggota4", Name: "M. Iqbal Rizkyawan", Position: "Koord. GI 20 kV KSKT"},
			{Role: "Anggota5", Name: "Rizki Sesario", Position: "Koord. PGP Transmisi KSKT"},
		}
	default:
		return nil, fmt.Errorf("jenis proyek TUG 3/4 tidak dikenal: %q", category)
	}
	return names[:], nil
}

// ---------------------------------------------------------------------------
// POST /api/transactions/approval
// ---------------------------------------------------------------------------

type approvalRequest struct {
	TransactionID string  `json:"transaction_id" binding:"required"`
	Action        string  `json:"action" binding:"required"`
	Notes         *string `json:"notes"`
}

// ApproveTransaction menangani POST /api/transactions/approval.
func (h *TransactionHandler) ApproveTransaction(c *gin.Context) {
	var req approvalRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "transaction_id dan action APPROVE/REJECT wajib diisi."})
		return
	}

	action := strings.ToUpper(strings.TrimSpace(req.Action))
	if action != "APPROVE" && action != "REJECT" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Action harus bernilai APPROVE atau REJECT."})
		return
	}

	txUUID, err := uuid.Parse(strings.TrimSpace(req.TransactionID))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "ID transaksi tidak valid."})
		return
	}

	var tx model.Transaction
	if err := h.db.First(&tx, "id = ?", txUUID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Transaksi tidak ditemukan."})
		return
	}

	claims := currentClaims(c)
	if claims == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Sesi tidak valid."})
		return
	}

	role := strings.ToLower(claims.Role)
	if role != "manager" {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Akses ditolak: Hanya Manager Unit yang berhak memproses approval.",
		})
		return
	}

	if !isUserWarehouseAuthorized(claims, &tx) {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Akses ditolak: Anda tidak memiliki wewenang pada unit kerja transaksi ini.",
		})
		return
	}

	// Dokumen bertahap memiliki alur sendiri melalui endpoint workflow.
	if stagedDocTypes[tx.DocType] {
		c.JSON(http.StatusConflict, gin.H{
			"success": false,
			"message": "Dokumen ini memakai alur bertahap. Gunakan aksi workflow untuk memprosesnya.",
		})
		return
	}

	if tx.Status != "SUBMITTED" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "Hanya dokumen berstatus SUBMITTED yang dapat diproses."})
		return
	}

	approver := ""
	if claims := currentClaims(c); claims != nil {
		approver = claims.FullName
		if approver == "" {
			approver = claims.Username
		}
	}

	newStatus := "APPROVED"
	note := "Disetujui oleh " + approver
	if action == "REJECT" {
		newStatus = "REJECTED"
		note = "Ditolak oleh " + approver
	}
	if trimmed := trimmedPtr(req.Notes); trimmed != nil {
		note = *trimmed
	}

	if err := h.db.Model(&model.Transaction{}).
		Where("id = ?", txUUID).
		Updates(map[string]interface{}{
			"status":        newStatus,
			"known_by_name": approver,
			"notes":         note,
			"updated_at":    time.Now(),
		}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Gagal memperbarui status approval."})
		return
	}

	invalidateAfterWrite()

	docNumber := "-"
	if tx.DocNumber != nil && *tx.DocNumber != "" {
		docNumber = *tx.DocNumber
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": fmt.Sprintf("Dokumen %s berhasil diperbarui menjadi %s.", docNumber, newStatus),
		"transaction": gin.H{
			"id":            tx.ID.String(),
			"doc_number":    tx.DocNumber,
			"status":        newStatus,
			"known_by_name": approver,
		},
	})
}
