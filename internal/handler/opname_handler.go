package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/pkg/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type OpnameHandler struct {
	db *gorm.DB
}

func NewOpnameHandler(db *gorm.DB) *OpnameHandler {
	return &OpnameHandler{db: db}
}

func (h *OpnameHandler) GetOpnames(c *gin.Context) {
	warehouseID := c.Query("warehouse_id")
	query := h.db.Model(&model.StockOpname{}).
		Preload("Warehouse").
		Preload("Items.Item").
		Order("opname_date DESC")

	if warehouseID != "" {
		query = query.Where("warehouse_id = ?", warehouseID)
	}

	var list []model.StockOpname
	if err := query.Limit(50).Find(&list).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "opnames": list})
}

type SubmitOpnameItemReq struct {
	ItemID           string  `json:"item_id" binding:"required"`
	SystemQty        float64 `json:"system_qty"`
	PhysicalQty      float64 `json:"physical_qty"`
	Notes            string  `json:"notes"`
	PhotoEvidenceURL string  `json:"photo_evidence_url"`
}

type SubmitOpnameReq struct {
	WarehouseID string                `json:"warehouse_id" binding:"required"`
	AuditorName string                `json:"auditor_name"`
	OpnameDate  string                `json:"opname_date"`
	AuditDate   string                `json:"audit_date"`
	Notes       string                `json:"notes"`
	Items       []SubmitOpnameItemReq `json:"items" binding:"required"`
}

// SubmitOpname menangani POST /api/opname/submit.
//
// Penomoran dokumen dan penyimpanan rincian dilakukan oleh fungsi PostgreSQL
// submit_stock_opname sehingga penomoran opname tetap unik dan atomik.
func (h *OpnameHandler) SubmitOpname(c *gin.Context) {
	var req SubmitOpnameReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}

	if _, err := uuid.Parse(strings.TrimSpace(req.WarehouseID)); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Warehouse ID tidak valid"})
		return
	}
	if len(req.Items) == 0 || len(req.Items) > 1000 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Stok opname harus memuat 1 sampai 1000 item."})
		return
	}

	opnameDate := strings.TrimSpace(req.OpnameDate)
	if opnameDate == "" {
		opnameDate = strings.TrimSpace(req.AuditDate)
	}
	if opnameDate == "" {
		opnameDate = time.Now().Format("2006-01-02")
	}

	auditorName := strings.TrimSpace(req.AuditorName)
	actorID := ""
	if value, ok := c.Get("user"); ok {
		if claims, ok := value.(*utils.JWTClaims); ok {
			if auditorName == "" {
				auditorName = claims.FullName
			}
			actorID = claims.ID
		}
	}

	items := make([]map[string]interface{}, 0, len(req.Items))
	for _, item := range req.Items {
		if _, err := uuid.Parse(strings.TrimSpace(item.ItemID)); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "ID material pada rincian opname tidak valid."})
			return
		}
		if item.PhysicalQty < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Jumlah fisik tidak boleh negatif."})
			return
		}
		entry := map[string]interface{}{
			"item_id":      strings.TrimSpace(item.ItemID),
			"physical_qty": item.PhysicalQty,
		}
		if item.Notes != "" {
			entry["notes"] = item.Notes
		}
		if item.PhotoEvidenceURL != "" {
			entry["photo_evidence_url"] = item.PhotoEvidenceURL
		}
		items = append(items, entry)
	}

	payload := map[string]interface{}{
		"warehouse_id": strings.TrimSpace(req.WarehouseID),
		"opname_date":  opnameDate,
		"items":        items,
	}
	if auditorName != "" {
		payload["auditor_name"] = auditorName
	}
	if actorID != "" {
		payload["auditor_id"] = actorID
	}
	if notes := strings.TrimSpace(req.Notes); notes != "" {
		payload["notes"] = notes
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Gagal menyiapkan data opname."})
		return
	}

	var result *string
	if err := h.db.Raw("SELECT submit_stock_opname(?::jsonb)::text", string(raw)).Scan(&result).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Gagal menyimpan opname: " + err.Error()})
		return
	}

	opname := map[string]interface{}{}
	if result != nil && *result != "" {
		_ = json.Unmarshal([]byte(*result), &opname)
	}

	invalidateInventoryCache()
	invalidateDashboard()
	invalidateAnalytics()

	opnameNumber := ""
	if value, ok := opname["opname_number"].(string); ok {
		opnameNumber = value
	}

	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"message": fmt.Sprintf("Audit Stok Opname %s berhasil disimpan.", opnameNumber),
		"opname":  opname,
	})
}
