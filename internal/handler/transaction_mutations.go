package handler

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/pkg/storage"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// POST /api/transactions/:id/photo
// ---------------------------------------------------------------------------

// UploadInspectionPhoto menangani POST /api/transactions/:id/photo.
func (h *TransactionHandler) UploadInspectionPhoto(c *gin.Context) {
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

	claims := currentClaims(c)
	if claims == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Sesi tidak valid."})
		return
	}

	if claims.HasRole("admin") {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Role Administrator hanya bertugas memantau dan tidak dapat mengunggah foto inspeksi.",
		})
		return
	}

	// Validasi pembatasan unit / warehouse
	if !isUserWarehouseAuthorized(claims, &tx) {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Akses ditolak: Anda tidak memiliki wewenang pada unit kerja transaksi ini.",
		})
		return
	}

	if !claims.HasRole("pemeriksa") && !claims.HasRole("pic_gudang") {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Akses ditolak: Hanya Tim Pemeriksa atau PIC Gudang yang berhak mengunggah foto inspeksi.",
		})
		return
	}

	ext, ok := validateImageUpload(c, maxPhotoBytes)
	if !ok {
		return
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Pilih satu foto untuk diunggah."})
		return
	}

	filename := uuid.NewString() + "." + ext
	dir := filepath.Join(storage.DirInspection, txUUID.String())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Gagal menyiapkan folder foto."})
		return
	}
	if err := c.SaveUploadedFile(fileHeader, filepath.Join(dir, filename)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Gagal menyimpan foto: " + err.Error()})
		return
	}

	reference := storage.InspectionReference(txUUID.String(), filename)

	photoType := strings.ToLower(strings.TrimSpace(c.DefaultQuery("type", "item")))
	targetColumn := "photo_item_url"
	successMsg := "Foto pemeriksaan fisik material berhasil disimpan."
	if photoType == "delivery_order" || photoType == "surat_jalan" {
		targetColumn = "photo_delivery_order_url"
		successMsg = "Foto surat jalan berhasil disimpan."
	}

	function := "update_submitted_transaction"
	if tx.Status == "DRAFT" {
		function = "update_draft_transaction"
	}
	if _, err := callRPC(h.db, function, map[string]interface{}{
		"transaction_id": txUUID.String(),
		"actor_id":       safeActorString(c),
		"changes":        map[string]interface{}{targetColumn: reference},
	}); err != nil {
		_ = os.Remove(filepath.Join(dir, filename))
		workflowError(c, err, "Foto belum dapat disimpan.")
		return
	}

	invalidateAfterWrite()

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": successMsg,
		"photo": gin.H{
			"signed_url": storage.SignedURL(reference, requestBaseURL(c)),
			"expires_in": 0,
		},
	})
}

// ---------------------------------------------------------------------------
// PATCH / PUT /api/transactions/:id
// ---------------------------------------------------------------------------

// UpdateTransaction menangani PATCH dan PUT /api/transactions/:id.
//
// Hanya kolom pada daftar putih yang diteruskan, sehingga permintaan tidak
// dapat mengubah status atau kolom tanda tangan secara langsung.
func (h *TransactionHandler) UpdateTransaction(c *gin.Context) {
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

	claims := currentClaims(c)
	if claims == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Sesi tidak valid."})
		return
	}

	if claims.HasRole("admin") {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Role Administrator hanya bertugas memantau dan tidak dapat mengubah transaksi operasional.",
		})
		return
	}

	// Validasi pembatasan unit / warehouse
	if !isUserWarehouseAuthorized(claims, &tx) {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Akses ditolak: Anda tidak memiliki wewenang pada unit kerja transaksi ini.",
		})
		return
	}

	if tx.Status != "DRAFT" && tx.Status != "SUBMITTED" {
		c.JSON(http.StatusConflict, gin.H{
			"success": false,
			"message": "Transaksi hanya dapat diedit pada status DRAFT atau SUBMITTED.",
		})
		return
	}

	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Data perubahan tidak valid."})
		return
	}

	// Frontend mengirim { "changes": { ... } }; klien lain mengirim langsung.
	changes := body
	if nested, ok := body["changes"].(map[string]interface{}); ok {
		changes = nested
	}

	filtered := map[string]interface{}{}
	for key, value := range changes {
		if key == "items" {
			filtered[key] = value
			continue
		}
		if editableTransactionFields[key] {
			filtered[key] = value
		}
	}

	if len(filtered) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Tidak ada kolom yang dapat diperbarui."})
		return
	}

	function := "update_submitted_transaction"
	if tx.Status == "DRAFT" {
		function = "update_draft_transaction"
	}

	if _, err := callRPC(h.db, function, map[string]interface{}{
		"transaction_id": txUUID.String(),
		"actor_id":       safeActorString(c),
		"changes":        filtered,
	}); err != nil {
		workflowError(c, err, "Perubahan transaksi gagal disimpan.")
		return
	}

	invalidateAfterWrite()

	var refreshed model.Transaction
	if err := h.baseTransactionQuery().First(&refreshed, "id = ?", txUUID).Error; err == nil {
		c.JSON(http.StatusOK, gin.H{
			"success":     true,
			"message":     "Transaksi berhasil diperbarui.",
			"transaction": h.buildDetailPayload(c, &refreshed),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Transaksi berhasil diperbarui."})
}

// ---------------------------------------------------------------------------
// POST /api/transactions/:id/cancel  dan  DELETE /api/transactions/:id
// ---------------------------------------------------------------------------

type cancelTransactionRequest struct {
	Reason string `json:"reason"`
}

// CancelTransaction menangani pembatalan transaksi.
func (h *TransactionHandler) CancelTransaction(c *gin.Context) {
	txUUID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "ID transaksi tidak valid."})
		return
	}

	var req cancelTransactionRequest
	_ = c.ShouldBindJSON(&req)
	reason := strings.TrimSpace(req.Reason)
	if len(reason) < 3 || len(reason) > 1000 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Alasan pembatalan harus 3 sampai 1000 karakter."})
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

	if claims.HasRole("admin") {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Role Administrator hanya bertugas memantau dan tidak dapat membatalkan transaksi.",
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

	if !claims.HasRole("manager") && !claims.HasRole("pic_gudang") {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Akses ditolak: Hanya Manager atau PIC Gudang yang berhak membatalkan transaksi.",
		})
		return
	}

	function := ""
	switch tx.Status {
	case "DRAFT":
		function = "cancel_draft_transaction"
	case "SUBMITTED":
		function = "cancel_submitted_transaction"
	default:
		c.JSON(http.StatusConflict, gin.H{
			"success": false,
			"message": fmt.Sprintf("Transaksi berstatus %s tidak dapat dibatalkan.", tx.Status),
		})
		return
	}

	result, err := callRPC(h.db, function, map[string]interface{}{
		"transaction_id": txUUID.String(),
		"actor_id":       safeActorString(c),
		"reason":         reason,
	})
	if err != nil {
		workflowError(c, err, "Transaksi gagal dibatalkan.")
		return
	}

	invalidateAfterWrite()

	docNumber := "-"
	if tx.DocNumber != nil && *tx.DocNumber != "" {
		docNumber = *tx.DocNumber
	}

	c.JSON(http.StatusOK, gin.H{
		"success":     true,
		"message":     fmt.Sprintf("Dokumen %s berhasil dibatalkan.", docNumber),
		"transaction": result,
	})
}
