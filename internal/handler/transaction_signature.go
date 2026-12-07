package handler

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/pkg/storage"
	"letsgo-backend-go/pkg/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// POST /api/transactions/:id/signatures/:stage
// ---------------------------------------------------------------------------

// UploadSignature menangani POST /api/transactions/:id/signatures/:stage.
//
// Alur:
//  1. Validasi tahap terhadap daftar putih (mencegah injeksi nama kolom).
//  2. Simpan berkas ke disk dan bentuk referensi storage:// yang divalidasi RPC.
//  3. Panggil RPC yang sesuai agar aturan urutan, otorisasi, dan audit trail
//     ditegakkan oleh database.
func (h *TransactionHandler) UploadSignature(c *gin.Context) {
	txUUID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "ID transaksi tidak valid."})
		return
	}

	stage := strings.ToLower(strings.TrimSpace(c.Param("stage")))
	if !validSignatureStages[stage] {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Tahap tanda tangan tidak valid."})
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
	signerID := actorID(c)
	if signerID == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Identitas akun pada sesi tidak valid."})
		return
	}

	if claims.HasRole("admin") {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Role Administrator hanya bertugas memantau dan tidak dapat mengisi tanda tangan dokumen operasional.",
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

	// Validasi Role terhadap Stage Tanda Tangan
	switch stage {
	case "approval":
		if !claims.HasRole("manager") {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "Akses ditolak: Hanya Manager Unit yang berhak menandatangani persetujuan (approval).",
			})
			return
		}
	case "warehouse_head":
		if !claims.HasRole("pic_gudang") {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "Akses ditolak: Hanya PIC Gudang / Kepala Gudang yang berhak menandatangani tahap ini.",
			})
			return
		}
	case "inspector":
		if !claims.HasRole("pemeriksa") {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "Akses ditolak: Hanya Tim Pemeriksa yang berhak menandatangani pemeriksaan fisik/mutu.",
			})
			return
		}
	case "verification":
		if !claims.HasRole("pemeriksa") {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "Akses ditolak: Hanya Tim Pemeriksa yang berhak menandatangani verifikasi dokumen.",
			})
			return
		}
	case "recipient":
		if !claims.HasRole("pic_gudang") {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "Akses ditolak: Hanya PIC Gudang yang berhak menandatangani Penerima TUG-3/4.",
			})
			return
		}
	}

	if !stagedDocTypes[tx.DocType] {
		c.JSON(http.StatusConflict, gin.H{
			"success": false,
			"message": "Jenis dokumen ini tidak memakai tanda tangan bertahap.",
		})
		return
	}
	if tx.DocType == "TUG9_PEMAKAIAN" {
		c.JSON(http.StatusConflict, gin.H{
			"success": false,
			"message": "TUG-9 menggunakan konfirmasi tanda tangan QR tanpa unggahan gambar.",
		})
		return
	}
	if isTUG8VersionTwo(&tx) {
		c.JSON(http.StatusConflict, gin.H{
			"success": false,
			"message": "TUG-8 versi baru menggunakan konfirmasi tanda tangan digital tanpa unggahan gambar.",
		})
		return
	}
	if isTUG34VersionTwo(&tx) {
		c.JSON(http.StatusConflict, gin.H{
			"success": false,
			"message": "TUG 3/4 versi baru menggunakan konfirmasi tanda tangan digital tanpa unggahan gambar.",
		})
		return
	}

	ext, ok := validateImageUpload(c, maxSignatureBytes)
	if !ok {
		return
	}
	if ext == "webp" {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Berkas tanda tangan harus PNG atau JPEG.",
		})
		return
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Berkas tanda tangan tidak terbaca."})
		return
	}

	filename := fmt.Sprintf("%s-%s.%s", stage, uuid.NewString(), ext)
	dir := filepath.Join(storage.DirSignature, txUUID.String())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Gagal menyiapkan folder tanda tangan."})
		return
	}
	if err := c.SaveUploadedFile(fileHeader, filepath.Join(dir, filename)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Gagal menyimpan berkas tanda tangan: " + err.Error()})
		return
	}

	reference := storage.SignatureReference(txUUID.String(), filename)

	// Pilih RPC sesuai jenis dokumen dan status koreksi.
	function := "record_transaction_signature"
	isTug9V2 := tx.DocType == "TUG9_PEMAKAIAN" && tx.Tug9WorkflowVersion != nil && *tx.Tug9WorkflowVersion == 2
	isTug8V2 := isTUG8VersionTwo(&tx)
	switch {
	case isTug9V2:
		function = "record_tug9_signature"
	case isTug8V2:
		function = "record_tug8_signature_v2"
	case tx.Status == "NEEDS_CORRECTION":
		function = "record_transaction_correction_signature"
	}

	if _, err := callRPC(h.db, function, map[string]interface{}{
		"transaction_id":      txUUID.String(),
		"actor_id":            signerID.String(),
		"stage":               stage,
		"signature_reference": reference,
	}); err != nil {
		// Berkas yang gagal dicatat sebaiknya tidak tertinggal di disk.
		_ = os.Remove(filepath.Join(dir, filename))
		workflowError(c, err, "Tanda tangan belum dapat disimpan.")
		return
	}

	invalidateAfterWrite()

	if isFinalSignatureStage(&tx, stage) {
		var refreshed model.Transaction
		if err := h.baseTransactionQuery().First(&refreshed, "id = ?", txUUID).Error; err == nil {
			var published map[string]interface{}
			var err error
			if isTUG34VersionTwo(&tx) {
				published, err = h.publishTUG34TUG3(c, &refreshed)
			} else {
				published, err = h.publishTransaction(c, &refreshed)
			}
			if err == nil {
				invalidateAfterWrite()
				message := "Tanda tangan penerima berhasil disimpan dan PDF resmi diterbitkan."
				if isTUG34VersionTwo(&tx) {
					message = "Tanda tangan persetujuan dicatat dan PDF TUG-3 diterbitkan."
				}
				c.JSON(http.StatusOK, gin.H{
					"success":     true,
					"message":     message,
					"stage":       stage,
					"transaction": published,
				})
				return
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Tanda tangan berhasil disimpan.",
		"stage":   stage,
	})
}

// ConfirmDigitalSignature records an authenticated signer's confirmation without
// requiring a handwritten signature image.
func (h *TransactionHandler) ConfirmDigitalSignature(c *gin.Context) {
	txUUID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "ID transaksi tidak valid."})
		return
	}
	stage := strings.ToLower(strings.TrimSpace(c.Param("stage")))
	if !validSignatureStages[stage] {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Tahap tanda tangan tidak valid."})
		return
	}
	claims := currentClaims(c)
	if claims == nil || actorID(c) == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Identitas akun pada sesi tidak valid."})
		return
	}

	var tx model.Transaction
	if err := h.db.First(&tx, "id = ?", txUUID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Transaksi tidak ditemukan."})
		} else {
			_ = c.Error(err)
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Transaksi belum dapat dibaca."})
		}
		return
	}
	isTug9 := tx.DocType == "TUG9_PEMAKAIAN"
	isTug8 := tx.DocType == "TUG8_MUTASI_KELUAR"
	isTug34 := tx.DocType == "TUG3_4_PENERIMAAN"
	isTug9V2 := isTUG9VersionTwo(&tx)
	isTug8V2 := isTUG8VersionTwo(&tx)
	isTug34V2 := isTUG34VersionTwo(&tx)
	if !isTug9 && !isTug8 && !isTug34 {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "Konfirmasi tanda tangan digital tidak tersedia untuk alur dokumen ini."})
		return
	}
	if isTug34V2 && isTUG34SecondaryStage(stage) {
		if !h.canSignTUG34SecondaryStage(c, &tx, stage) {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "Tahap tanda tangan TUG-4 ini belum menjadi tugas akun Anda atau dokumennya belum siap."})
			return
		}
		placeholder, err := digitalSignaturePlaceholder()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Gagal menyiapkan catatan tanda tangan digital."})
			return
		}
		dir := filepath.Join(storage.DirSignature, txUUID.String())
		if err := os.MkdirAll(dir, 0o755); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Gagal menyiapkan catatan tanda tangan."})
			return
		}
		filename := fmt.Sprintf("%s-digital-%s.png", stage, uuid.NewString())
		absolutePath := filepath.Join(dir, filename)
		if err := os.WriteFile(absolutePath, placeholder, 0o600); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Gagal menyimpan catatan tanda tangan digital."})
			return
		}
		reference := storage.SignatureReference(txUUID.String(), filename)
		if err := h.recordTUG34SecondarySignature(c, &tx, *actorID(c), stage, reference, signerAccountName(claims)); err != nil {
			_ = os.Remove(absolutePath)
			workflowError(c, err, "Konfirmasi tanda tangan TUG-4 belum dapat disimpan.")
			return
		}
		invalidateAfterWrite()
		complete, err := h.tug34SecondarySignaturesComplete(tx.ID)
		if err != nil {
			_ = c.Error(err)
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Tanda tangan tercatat, tetapi status tanda tangan TUG-4 belum dapat dibaca."})
			return
		}
		if complete {
			c.JSON(http.StatusOK, gin.H{
				"success": true,
				"message": "Tanda tangan lima anggota TUG-4 lengkap. Manager dapat menerbitkan PDF TUG-4.",
				"stage":   stage,
			})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Konfirmasi tanda tangan TUG-4 tercatat atas nama akun yang login.",
			"stage":   stage,
		})
		return
	}
	activeStage := h.canSignStage(c, &tx)
	if activeStage == nil || *activeStage != stage {
		message := "Tahap tanda tangan ini belum menjadi giliran akun Anda."
		if isTug8V2 && tx.Tug8WorkflowStage != nil && *tx.Tug8WorkflowStage == stage {
			message = tug8SignerAssignmentMessage(stage)
		} else if isTug34V2 && tx.Tug9WorkflowStage != nil && *tx.Tug9WorkflowStage == stage {
			message = tug34SignerAssignmentMessage(stage)
		}
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": message})
		return
	}

	dir := filepath.Join(storage.DirSignature, txUUID.String())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Gagal menyiapkan catatan tanda tangan."})
		return
	}
	filename := fmt.Sprintf("%s-digital-%s.png", stage, uuid.NewString())
	absolutePath := filepath.Join(dir, filename)
	// Signature RPCs persist the authenticated actor and time; this transparent
	// pixel preserves the existing storage-reference contract without a drawn mark.
	var placeholder bytes.Buffer
	if err := png.Encode(&placeholder, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Gagal menyiapkan catatan tanda tangan digital."})
		return
	}
	if err := os.WriteFile(absolutePath, placeholder.Bytes(), 0o600); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Gagal menyimpan catatan tanda tangan digital."})
		return
	}

	reference := storage.SignatureReference(txUUID.String(), filename)
	function := "record_transaction_signature"
	switch {
	case isTug9V2:
		function = "record_tug9_signature"
	case isTug8V2:
		function = "record_tug8_signature_v2"
	case isTug34V2:
		function = "record_tug34_signature_v2"
	case tx.Status == "NEEDS_CORRECTION":
		function = "record_transaction_correction_signature"
	}
	payload := map[string]interface{}{
		"transaction_id":      txUUID.String(),
		"actor_id":            claims.ID,
		"stage":               stage,
		"signature_reference": reference,
	}
	recordSignature := func(db *gorm.DB) error {
		if _, err := callRPC(db, function, payload); err != nil {
			return err
		}
		if stage == "approval" {
			name := signerAccountName(claims)
			if name == "" {
				return fmt.Errorf("nama akun manager tidak tersedia untuk dokumen")
			}
			return db.Model(&model.Transaction{}).
				Where("id = ?", txUUID).
				Update("known_by_name", name).Error
		}
		return nil
	}
	var recordErr error
	if stage == "approval" {
		recordErr = h.db.Transaction(recordSignature)
	} else {
		recordErr = recordSignature(h.db)
	}
	if recordErr != nil {
		_ = os.Remove(absolutePath)
		workflowError(c, recordErr, "Konfirmasi tanda tangan belum dapat disimpan.")
		return
	}
	invalidateAfterWrite()

	if isFinalSignatureStage(&tx, stage) {
		var refreshed model.Transaction
		if err := h.baseTransactionQuery().First(&refreshed, "id = ?", txUUID).Error; err != nil {
			_ = c.Error(err)
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Tanda tangan tercatat, tetapi dokumen final belum dapat dimuat."})
			return
		}
		var published map[string]interface{}
		var err error
		if isTug34V2 {
			published, err = h.publishTUG34TUG3(c, &refreshed)
		} else {
			published, err = h.publishTransaction(c, &refreshed)
		}
		if err != nil {
			fallback := "Tanda tangan tercatat, tetapi PDF final belum dapat diterbitkan."
			if isTug34V2 {
				fallback = "Tanda tangan tercatat, tetapi PDF TUG-3 belum dapat diterbitkan."
			}
			workflowError(c, err, fallback)
			return
		}
		invalidateAfterWrite()
		message := "Tanda tangan terakhir tercatat dan PDF final dengan QR verifikasi telah diterbitkan."
		if isTug34V2 {
			message = "Persetujuan final tercatat dan PDF TUG-3 telah diterbitkan. Tanda tangan TUG-4 kini dapat dilengkapi."
		}
		c.JSON(http.StatusOK, gin.H{
			"success":     true,
			"message":     message,
			"stage":       stage,
			"transaction": published,
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Konfirmasi tanda tangan tercatat atas nama akun yang login.",
		"stage":   stage,
	})
}

func tug8SignerAssignmentMessage(stage string) string {
	switch stage {
	case "warehouse_head":
		return "Tanda tangan Kepala Gudang TUG-8 hanya dapat dilakukan akun sofyan.hartopo dengan role PIC Gudang dan cakupan gudang asal yang aktif."
	case "inspector":
		return "Akun belum memenuhi role Pemeriksa dan cakupan gudang asal yang diwajibkan. Minta administrator memeriksa role, gudang utama, dan penugasan Pemeriksa."
	case "recipient":
		return "Tahap penerimaan hanya dapat ditandatangani PIC Gudang tujuan dengan cakupan aktif, atau PIC global yang ditetapkan."
	case "approval":
		return "Akun Manager Anda belum ditugaskan pada gudang tujuan."
	default:
		return "Tahap tanda tangan ini belum menjadi giliran akun Anda."
	}
}

func tug34SignerAssignmentMessage(stage string) string {
	switch stage {
	case "warehouse_head":
		return "Tanda tangan Kepala Gudang TUG 3/4 hanya dapat dilakukan akun sofyan.hartopo dengan role PIC Gudang dan penugasan gudang penerima yang aktif."
	case "inspector":
		return "Akun belum memenuhi role Pemeriksa dan cakupan gudang penerima yang diwajibkan."
	case "recipient":
		return "Tahap penerimaan TUG-3/4 hanya dapat dilakukan oleh akun ber-role PIC Gudang yang tercakup pada gudang tujuan."
	case "approval":
		return "Akun Manager Anda belum ditugaskan pada gudang penerima."
	default:
		return "Tahap tanda tangan ini belum menjadi giliran akun Anda."
	}
}

func isFinalSignatureStage(tx *model.Transaction, stage string) bool {
	return (isTUG9VersionTwo(tx) || isTUG8VersionTwo(tx) || isTUG34VersionTwo(tx)) && stage == "approval"
}

func signerAccountName(claims *utils.JWTClaims) string {
	if claims == nil {
		return ""
	}
	if name := strings.TrimSpace(claims.FullName); name != "" {
		return name
	}
	return strings.TrimSpace(claims.Username)
}
