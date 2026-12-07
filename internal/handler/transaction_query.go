package handler

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/pkg/storage"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// baseTransactionQuery menyiapkan kueri transaksi lengkap dengan preload
// relasi yang dibaca frontend.
func (h *TransactionHandler) baseTransactionQuery() *gorm.DB {
	return h.db.Model(&model.Transaction{}).
		Preload("SourceWarehouse").
		Preload("TargetWarehouse").
		Preload("TargetUnit").
		Preload("Vendor").
		Preload("Contract").
		Preload("Items.Item")
}

// buildDetailPayload menyusun respons detail transaksi, termasuk URL bertanda
// tangan untuk setiap berkas agar dapat diunduh perangkat Android.
func (h *TransactionHandler) buildDetailPayload(c *gin.Context, tx *model.Transaction) map[string]interface{} {
	base := requestBaseURL(c)

	var auditEvents []model.TransactionAuditEvent
	h.db.Preload("Actor").
		Where("transaction_id = ?", tx.ID).
		Order("created_at ASC").
		Find(&auditEvents)
	tx.AuditEvents = auditEvents

	payload := toMap(tx)
	if tx.SigRecipientURL != nil {
		var recipientSigner struct {
			Name      string    `gorm:"column:signer_name_snapshot" json:"name"`
			RoleTitle string    `gorm:"column:signer_role_title_snapshot" json:"role_title"`
			Workplace string    `gorm:"column:workplace_name_snapshot" json:"workplace"`
			SignedAt  time.Time `gorm:"column:signed_at" json:"signed_at"`
		}
		result := h.db.Table("transaction_recipient_signatures").
			Select("signer_name_snapshot, signer_role_title_snapshot, workplace_name_snapshot, signed_at").
			Where("transaction_id = ? AND signature_reference = ?", tx.ID, *tx.SigRecipientURL).
			Limit(1).
			Find(&recipientSigner)
		if result.Error != nil {
			slog.Error("failed to load external recipient signer snapshot",
				"transaction_id", tx.ID.String(),
				"error", result.Error,
			)
		} else if result.RowsAffected > 0 {
			payload["recipient_signer_snapshot"] = recipientSigner
		}
	}

	// Referensi berkas diterjemahkan menjadi URL absolut.
	payload["photo_item_signed_url"] = storage.SignedURLPtr(tx.PhotoItemURL, base)
	payload["sig_inspector_signed_url"] = storage.SignedURLPtr(tx.SigInspectorURL, base)
	payload["sig_recipient_signed_url"] = storage.SignedURLPtr(tx.SigRecipientURL, base)
	payload["sig_warehouse_head_signed_url"] = storage.SignedURLPtr(tx.SigWarehouseHeadURL, base)
	payload["sig_verification_signed_url"] = storage.SignedURLPtr(tx.SigVerificationURL, base)
	payload["sig_approval_signed_url"] = storage.SignedURLPtr(tx.SigApprovalURL, base)
	payload["pdf_signed_url"] = storage.SignedURLPtr(tx.PdfTugDocURL, base)

	// URL mentah juga dikirim dalam bentuk yang dapat dibuka langsung, karena
	// layar detail memeriksa awalan http/https pada field sig_*_url.
	payload["sig_inspector_url"] = storage.SignedURLPtr(tx.SigInspectorURL, base)
	payload["sig_recipient_url"] = storage.SignedURLPtr(tx.SigRecipientURL, base)
	payload["sig_warehouse_head_url"] = storage.SignedURLPtr(tx.SigWarehouseHeadURL, base)
	payload["sig_verification_url"] = storage.SignedURLPtr(tx.SigVerificationURL, base)
	payload["sig_approval_url"] = storage.SignedURLPtr(tx.SigApprovalURL, base)
	payload["photo_item_url"] = storage.SignedURLPtr(tx.PhotoItemURL, base)
	payload["photo_delivery_order_url"] = storage.SignedURLPtr(tx.PhotoDeliveryOrderURL, base)
	payload["pdf_tug_doc_url"] = storage.SignedURLPtr(tx.PdfTugDocURL, base)
	payload["pdf_tug3_url"] = storage.SignedURLPtr(tx.PdfTug3URL, base)
	payload["pdf_tug3_signed_url"] = storage.SignedURLPtr(tx.PdfTug3URL, base)

	// Tahap tanda tangan yang dapat dilakukan pengguna saat ini.
	canSignStage := h.canSignStage(c, tx)
	payload["tug9_can_sign_stage"] = canSignStage
	payload["tug9_can_verify"] = h.canVerify(c, tx)
	payload["recipient_signing_link_available"] = h.canIssueRecipientSigningLink(c, tx)
	if isTUG34VersionTwo(tx) {
		tasks, taskError := h.tug34TUG4SignatureTasks(c, tx)
		payload["tug34_tug4_signatures"] = tasks
		complete, err := h.tug34SecondarySignaturesComplete(tx.ID)
		if err != nil {
			slog.Error("failed to evaluate TUG-4 signature completion", "transaction_id", tx.ID, "error", err)
			if taskError == "" {
				taskError = "Status kelengkapan tanda tangan TUG-4 belum dapat dibaca. Coba muat ulang."
			}
		}
		payload["tug34_tug4_signatures_complete"] = err == nil && complete
		if taskError != "" {
			payload["tug34_tug4_signatures_error"] = taskError
		}
	}
	if isTUG8VersionTwo(tx) {
		payload["tug8_can_sign_stage"] = canSignStage
		payload["tug8_can_manage"] = h.canSignTUG8Stage(c, tx, "approval")
	}

	// Relasi audit dikirim dengan bentuk yang diharapkan frontend.
	auditPayload := make([]map[string]interface{}, 0, len(auditEvents))
	for _, event := range auditEvents {
		entry := toMap(event)
		if event.Actor != nil {
			entry["actor"] = gin.H{"full_name": event.Actor.FullName}
		} else {
			entry["actor"] = nil
		}
		auditPayload = append(auditPayload, entry)
	}
	payload["transaction_audit_events"] = auditPayload

	return payload
}

// ---------------------------------------------------------------------------
// GET /api/transactions
// ---------------------------------------------------------------------------

func (h *TransactionHandler) GetTransactions(c *gin.Context) {
	docType := strings.TrimSpace(c.Query("doc_type"))
	status := strings.TrimSpace(c.Query("status"))
	startDate := strings.TrimSpace(c.Query("start_date"))
	endDate := strings.TrimSpace(c.Query("end_date"))
	search := sanitizeSearchTerm(c.Query("q"))
	warehouseID := c.Query("warehouse_id")

	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	if limit < 1 || limit > 500 {
		limit = 50
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	offset := (page - 1) * limit

	if docType != "" && !validDocTypes[docType] {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Jenis dokumen transaksi tidak valid."})
		return
	}
	if status != "" && !validStatuses[status] {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Status transaksi tidak valid."})
		return
	}

	// applyFilters menerapkan seluruh filter kueri pada sebuah sesi GORM.
	applyFilters := func(q *gorm.DB) *gorm.DB {
		if docType != "" {
			q = q.Where("doc_type = ?", docType)
		}
		if status != "" {
			q = q.Where("status = ?", status)
		}
		if startDate != "" {
			q = q.Where("transaction_date >= ?", startDate)
		}
		if endDate != "" {
			q = q.Where("transaction_date <= ?", endDate)
		}
		if search != "" {
			s := "%" + search + "%"
			q = q.Where(
				"COALESCE(doc_number,'') ILIKE ? OR COALESCE(recipient_name,'') ILIKE ? "+
					"OR COALESCE(work_name,'') ILIKE ? OR COALESCE(inspector_name,'') ILIKE ?",
				s, s, s, s,
			)
		}
		if warehouseID != "" {
			q = q.Where("(source_warehouse_id = ? OR target_warehouse_id = ?)", warehouseID, warehouseID)
		}
		return q
	}

	var total int64
	if err := applyFilters(h.db.Model(&model.Transaction{})).Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Daftar transaksi belum dapat dimuat."})
		return
	}

	var list []model.Transaction
	if err := applyFilters(h.baseTransactionQuery()).
		Order("created_at DESC").
		Offset(offset).Limit(limit).
		Find(&list).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Daftar transaksi belum dapat dimuat."})
		return
	}

	base := requestBaseURL(c)
	items := make([]map[string]interface{}, 0, len(list))
	for i := range list {
		entry := toMap(&list[i])
		entry["photo_item_url"] = storage.SignedURLPtr(list[i].PhotoItemURL, base)
		entry["photo_delivery_order_url"] = storage.SignedURLPtr(list[i].PhotoDeliveryOrderURL, base)
		entry["pdf_tug3_url"] = storage.SignedURLPtr(list[i].PdfTug3URL, base)
		entry["sig_inspector_url"] = storage.SignedURLPtr(list[i].SigInspectorURL, base)
		entry["sig_recipient_url"] = storage.SignedURLPtr(list[i].SigRecipientURL, base)
		entry["sig_warehouse_head_url"] = storage.SignedURLPtr(list[i].SigWarehouseHeadURL, base)
		items = append(items, entry)
	}

	totalPages := 0
	if limit > 0 {
		totalPages = int((total + int64(limit) - 1) / int64(limit))
	}

	c.JSON(http.StatusOK, gin.H{
		"success":      true,
		"transactions": items,
		"pagination": gin.H{
			"page":        page,
			"limit":       limit,
			"total":       total,
			"total_pages": totalPages,
		},
	})
}

// ---------------------------------------------------------------------------
// GET /api/transactions/:id
// ---------------------------------------------------------------------------

func (h *TransactionHandler) GetTransactionDetail(c *gin.Context) {
	txUUID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "ID transaksi tidak valid."})
		return
	}

	var tx model.Transaction
	if err := h.baseTransactionQuery().First(&tx, "id = ?", txUUID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Transaksi tidak ditemukan."})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":     true,
		"transaction": h.buildDetailPayload(c, &tx),
	})
}

// ---------------------------------------------------------------------------
// GET /api/transactions/:id/qr
// ---------------------------------------------------------------------------

// GetTransactionQr menangani GET /api/transactions/:id/qr.
// Endpoint ini sebelumnya tidak ada sehingga tombol QR di aplikasi selalu gagal.
func (h *TransactionHandler) GetTransactionQr(c *gin.Context) {
	txUUID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "ID transaksi tidak valid."})
		return
	}

	var tx model.Transaction
	if err := h.db.First(&tx, "id = ?", txUUID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Transaksi tidak ditemukan."})
		return
	}

	if tx.Status != "COMPLETED" || tx.DocNumber == nil || *tx.DocNumber == "" {
		c.JSON(http.StatusConflict, gin.H{
			"success": false,
			"message": "QR resmi tersedia setelah dokumen diterbitkan.",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"qr": gin.H{
			"format":         "letsgo.transaction.v1",
			"payload":        "letsgo://transactions/" + tx.ID.String(),
			"transaction_id": tx.ID.String(),
			"doc_number":     *tx.DocNumber,
			"doc_type":       tx.DocType,
		},
	})
}
