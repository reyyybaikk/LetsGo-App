package handler

import (
	"log/slog"
	"net/http"
	"strings"

	"letsgo-backend-go/pkg/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type TransactionHandler struct {
	db        *gorm.DB
	whacenter *whacenterClient
}

func NewTransactionHandler(db *gorm.DB) *TransactionHandler {
	return &TransactionHandler{db: db}
}

func NewTransactionHandlerWithWhatsApp(db *gorm.DB, config WhatsAppConfig) *TransactionHandler {
	return &TransactionHandler{
		db:        db,
		whacenter: newWhacenterClient(config),
	}
}

// ---------------------------------------------------------------------------
// Konstanta domain
// ---------------------------------------------------------------------------

// stagedDocTypes adalah jenis dokumen yang memakai alur bertahap
// (draft -> tanda tangan -> publikasi PDF resmi).
var stagedDocTypes = map[string]bool{
	"TUG3_4_PENERIMAAN":  true,
	"TUG8_MUTASI_KELUAR": true,
	"TUG9_PEMAKAIAN":     true,
	"TUG10_RETURN":       true,
}

// validSignatureStages adalah daftar putih tahap tanda tangan.
var validSignatureStages = map[string]bool{
	"inspector":          true,
	"recipient":          true,
	"warehouse_head":     true,
	"verification":       true,
	"approval":           true,
	"tug4_inspector":     true,
	"tug4_recipient":     true,
	"tug4_approval":      true,
	"committee_member_1": true,
	"committee_member_3": true,
	"committee_member_4": true,
	"committee_member_5": true,
}

// validDocTypes dan validStatuses dipakai untuk memvalidasi parameter kueri.
var validDocTypes = map[string]bool{
	"TUG3_4_PENERIMAAN":  true,
	"TUG5_PERMINTAAN":    true,
	"TUG8_MUTASI_KELUAR": true,
	"TUG81_MUTASI_MASUK": true,
	"TUG9_PEMAKAIAN":     true,
	"TUG10_RETURN":       true,
}

var validStatuses = map[string]bool{
	"DRAFT":            true,
	"SUBMITTED":        true,
	"VERIFIED":         true,
	"APPROVED":         true,
	"NEEDS_CORRECTION": true,
	"REJECTED":         true,
	"COMPLETED":        true,
	"CANCELLED":        true,
}

// editableTransactionFields membatasi kolom yang boleh diubah lewat PATCH/PUT.
var editableTransactionFields = map[string]bool{
	"transaction_date":         true,
	"target_unit_id":           true,
	"vendor_id":                true,
	"contract_id":              true,
	"request_reference":        true,
	"work_name":                true,
	"function_name":            true,
	"handed_over_by":           true,
	"recipient_name":           true,
	"inspector_name":           true,
	"photo_delivery_order_url": true,
	"notes":                    true,
}

// ---------------------------------------------------------------------------
// Utilitas internal
// ---------------------------------------------------------------------------

// sanitizeSearchTerm membuang karakter yang merusak sintaks filter PostgREST
// maupun LIKE, lalu membatasi panjangnya.
func sanitizeSearchTerm(raw string) string {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return ""
	}
	replacer := strings.NewReplacer(",", " ", "%", " ", "(", " ", ")", " ", "\\", " ")
	cleaned = replacer.Replace(cleaned)
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	if len([]rune(cleaned)) > 100 {
		cleaned = string([]rune(cleaned)[:100])
	}
	return cleaned
}

// currentClaims mengambil klaim JWT dari konteks.
func currentClaims(c *gin.Context) *utils.JWTClaims {
	value, ok := c.Get("user")
	if !ok {
		return nil
	}
	claims, _ := value.(*utils.JWTClaims)
	return claims
}

// actorID mengembalikan UUID pengguna yang sedang login.
func actorID(c *gin.Context) *uuid.UUID {
	claims := currentClaims(c)
	if claims == nil {
		return nil
	}
	parsed, err := uuid.Parse(claims.ID)
	if err != nil {
		return nil
	}
	return &parsed
}

// workflowError memetakan galat RPC PostgreSQL menjadi respons HTTP yang tepat.
// Fungsi RPC memakai ERRCODE P0001 untuk kesalahan aturan bisnis.
func workflowError(c *gin.Context, err error, fallback string) {
	_ = c.Error(err)
	message := err.Error()
	status := http.StatusInternalServerError
	responseMessage := fallback
	switch {
	case strings.Contains(message, "LibreOffice tidak ditemukan") ||
		strings.Contains(message, "program LibreOffice"):
		responseMessage = "Konverter PDF LibreOffice tidak tersedia di server. Instal LibreOffice Calc atau atur LIBREOFFICE_PATH."
	case strings.Contains(message, "P0001") || strings.Contains(message, "incomplete signatures"):
		status = http.StatusConflict
		responseMessage = humanizeRPCError(message, fallback)
	case strings.Contains(message, "catatan tanda tangan"):
		status = http.StatusConflict
		responseMessage = "Riwayat audit tanda tangan digital belum lengkap. Minta administrator memeriksa tahap tanda tangan yang belum tercatat sebelum menerbitkan dokumen."
	case strings.Contains(message, "invalid") || strings.Contains(message, "harus") ||
		strings.Contains(message, "wajib") || strings.Contains(message, "incomplete") ||
		strings.Contains(message, "tanggal transaksi TUG-8"):
		status = http.StatusBadRequest
		responseMessage = humanizeRPCError(message, fallback)
	}
	if status >= http.StatusInternalServerError {
		slog.Error("transaction workflow operation failed",
			"request_id", c.GetString("request_id"),
			"operation", fallback,
			"error", err,
		)
	}
	c.JSON(status, gin.H{"success": false, "message": responseMessage})
}

// humanizeRPCError memberi pesan berbahasa Indonesia untuk galat RPC yang umum.
func humanizeRPCError(raw, fallback string) string {
	switch {
	case strings.Contains(raw, "not an active inspector for the source warehouse"):
		return "Akun belum memenuhi role Pemeriksa dan cakupan gudang asal yang diwajibkan. Minta administrator memeriksa role, gudang utama, dan penugasan Pemeriksa."
	case strings.Contains(raw, "not the designated TUG-8 warehouse head"):
		return "Tanda tangan Kepala Gudang TUG-8 hanya dapat dilakukan akun sofyan.hartopo."
	case strings.Contains(raw, "not an active head of the source warehouse"):
		return "Akun Anda belum memiliki penugasan PIC Gudang aktif pada gudang asal."
	case strings.Contains(raw, "not an active receiving warehouse PIC"):
		return "Tahap penerimaan hanya dapat ditandatangani PIC Gudang tujuan dengan cakupan aktif, atau PIC global yang ditetapkan."
	case strings.Contains(raw, "not an authorized TUG-8 recipient"):
		return "Tahap penerimaan hanya dapat ditandatangani PIC Gudang tujuan dengan cakupan aktif, atau PIC global yang ditetapkan."
	case strings.Contains(raw, "Manager is not assigned to the destination warehouse"):
		return "Akun Manager Anda belum ditugaskan pada gudang tujuan."
	case strings.Contains(raw, "not found"):
		return "Transaksi tidak ditemukan."
	case strings.Contains(raw, "already been signed"):
		return "Tahap tanda tangan ini sudah ditandatangani."
	case strings.Contains(raw, "not allowed at the current workflow stage"):
		return "Tanda tangan tidak diizinkan pada tahap ini."
	case strings.Contains(raw, "out of order"), strings.Contains(raw, "incomplete or the action is out of order"):
		return "Urutan tahap workflow tidak sesuai atau kelengkapan dokumen belum terpenuhi."
	case strings.Contains(raw, "Signature stage or reference is invalid"):
		return "Tahap tanda tangan tidak valid."
	case strings.Contains(raw, "Required transaction data"):
		return "Data transaksi dan tanda tangan Pemeriksa serta Penerima belum lengkap."
	case strings.Contains(raw, "no longer a draft"):
		return "Transaksi ini bukan lagi berstatus draf."
	case strings.Contains(raw, "Cancellation reason"):
		return "Alasan pembatalan harus 3 sampai 1000 karakter."
	case strings.Contains(raw, "must contain between 1 and 100 items"):
		return "Transaksi harus memuat 1 sampai 100 item."
	case strings.Contains(raw, "not ready to be published"):
		return "Dokumen belum siap dipublikasikan."
	case strings.Contains(raw, "incomplete signatures"):
		return "Tanda tangan QR wajib belum lengkap: " + strings.TrimSpace(strings.TrimPrefix(raw, "incomplete signatures:"))
	case strings.Contains(raw, "tanggal transaksi TUG-8"):
		return "Tanggal transaksi TUG-8 tidak valid. Periksa kembali tanggal transaksi."
	case strings.Contains(raw, "Correction requirements"):
		return "Persyaratan koreksi belum terpenuhi."
	default:
		return fallback
	}
}

// callRPC memanggil fungsi PostgreSQL yang menerima satu payload JSONB.
func callRPC(db *gorm.DB, function string, payload map[string]interface{}) (map[string]interface{}, error) {
	raw, err := jsonMarshal(payload)
	if err != nil {
		return nil, err
	}

	var result *string
	if err := db.Raw("SELECT "+function+"(?::jsonb)::text", raw).Scan(&result).Error; err != nil {
		return nil, err
	}
	if result == nil || *result == "" {
		return map[string]interface{}{}, nil
	}

	out := map[string]interface{}{}
	if err := jsonUnmarshal(*result, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// warehouseScoped menerapkan batasan gudang untuk pengguna non-global.
func (h *TransactionHandler) warehouseScoped(c *gin.Context) (string, bool) {
	warehouseID := c.Query("warehouse_id")
	claims := currentClaims(c)
	if claims == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Sesi tidak valid."})
		return "", false
	}
	return warehouseID, true
}
