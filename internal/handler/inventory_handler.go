package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/pkg/cache"

	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

type InventoryHandler struct {
	db *gorm.DB
}

func NewInventoryHandler(db *gorm.DB) *InventoryHandler {
	return &InventoryHandler{db: db}
}

func (h *InventoryHandler) GetInventories(c *gin.Context) {
	warehouseID := c.Query("warehouse_id")
	search := c.Query("q")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "30"))

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 500 {
		limit = 30
	}
	offset := (page - 1) * limit

	cacheKey := fmt.Sprintf("inventories:%s:%s:%d:%d", warehouseID, search, page, limit)
	if cached, ok := cache.GlobalCache.Get(cacheKey); ok {
		c.JSON(http.StatusOK, cached)
		return
	}

	buildQuery := func() *gorm.DB {
		q := h.db.Model(&model.Inventory{})
		if warehouseID != "" {
			q = q.Where("inventories.warehouse_id = ?", warehouseID)
		}
		if search != "" {
			s := "%" + search + "%"
			q = q.Joins("JOIN items ON items.id = inventories.item_id").
				Where("items.name ILIKE ? OR items.item_code ILIKE ?", s, s)
		}
		return q
	}

	var total int64
	var inventories []model.Inventory
	var findErr error

	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		buildQuery().Count(&total)
	}()

	go func() {
		defer wg.Done()
		dataQuery := buildQuery().
			Preload("Warehouse").
			Preload("Item.Category")
		findErr = dataQuery.Order("inventories.current_stock DESC").Offset(offset).Limit(limit).Find(&inventories).Error
	}()

	wg.Wait()

	if findErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": findErr.Error()})
		return
	}

	response := gin.H{
		"success":     true,
		"total":       total,
		"page":        page,
		"limit":       limit,
		"inventories": inventories,
	}
	cache.GlobalCache.Set(cacheKey, response, 30*time.Second)
	c.JSON(http.StatusOK, response)
}

func (h *InventoryHandler) GetReorderPoint(c *gin.Context) {
	warehouseID := c.Query("warehouse_id")
	search := c.Query("q")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))

	if page < 1 {
		page = 1
	}
	offset := (page - 1) * limit

	query := h.db.Model(&model.Inventory{}).
		Preload("Warehouse").
		Preload("Item").
		Joins("JOIN items ON items.id = inventories.item_id")

	if warehouseID != "" {
		query = query.Where("inventories.warehouse_id = ?", warehouseID)
	}

	if search != "" {
		s := "%" + search + "%"
		query = query.Where("items.name ILIKE ? OR items.item_code ILIKE ?", s, s)
	}

	var total int64
	query.Count(&total)

	var list []model.Inventory
	if err := query.Order("inventories.procurement_request DESC").Offset(offset).Limit(limit).Find(&list).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}

	// Struktur respons mengikuti kontrak yang dibaca DTO Android
	// (ReorderPointItemDto). Nama kolom database seperti current_stock dan
	// avg_monthly_usage sengaja dipetakan ke stock_akhir dan rata2_pemakaian
	// agar nilainya tidak lagi jatuh ke nilai default 0 di sisi klien.
	type RopFormatted struct {
		No              int     `json:"no"`
		ID              string  `json:"id"`
		WarehouseID     string  `json:"warehouse_id"`
		WarehouseName   string  `json:"warehouse_name"`
		ItemID          string  `json:"item_id"`
		ItemCode        string  `json:"item_code"`
		ItemDescription string  `json:"item_description"`
		UnitOfMeasure   string  `json:"unit_of_measure"`
		StockAkhir      float64 `json:"stock_akhir"`
		Rata2Pemakaian  float64 `json:"rata2_pemakaian"`
		SafetyStock     float64 `json:"safety_stock"`
		Keterangan      string  `json:"keterangan"`
		Pengajuan       float64 `json:"pengajuan"`
		HargaSatuan     float64 `json:"harga_satuan"`
		RpPengajuan     float64 `json:"rp_pengajuan"`
	}

	formatted := make([]RopFormatted, 0, len(list))
	for idx, row := range list {
		price := 0.0
		code := "-"
		name := "-"
		uom := "pcs"
		if row.Item != nil {
			price = row.Item.StandardPrice
			if row.Item.ItemCode != "" {
				code = row.Item.ItemCode
			}
			if row.Item.Name != "" {
				name = row.Item.Name
			}
			if row.Item.UnitOfMeasure != "" {
				uom = row.Item.UnitOfMeasure
			}
		}

		whName := "-"
		if row.Warehouse != nil && row.Warehouse.Name != "" {
			whName = row.Warehouse.Name
		}

		pengajuan := row.ProcurementRequest

		// Keterangan diprioritaskan dari catatan inventori; bila kosong
		// dihitung dari kondisi stok.
		keterangan := ""
		if row.Notes != nil {
			keterangan = strings.TrimSpace(*row.Notes)
		}
		if keterangan == "" {
			if pengajuan > 0 || row.CurrentStock <= row.SafetyStock {
				keterangan = "ORDER SEGERA"
			} else {
				keterangan = "STOCK CUKUP"
			}
		}

		formatted = append(formatted, RopFormatted{
			No:              offset + idx + 1,
			ID:              row.ID.String(),
			WarehouseID:     row.WarehouseID.String(),
			WarehouseName:   whName,
			ItemID:          row.ItemID.String(),
			ItemCode:        code,
			ItemDescription: name,
			UnitOfMeasure:   uom,
			StockAkhir:      row.CurrentStock,
			Rata2Pemakaian:  row.AvgMonthlyUsage,
			SafetyStock:     row.SafetyStock,
			Keterangan:      keterangan,
			Pengajuan:       pengajuan,
			HargaSatuan:     price,
			RpPengajuan:     pengajuan * price,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"total":   total,
		"page":    page,
		"limit":   limit,
		"data":    formatted,
	})
}

func (h *InventoryHandler) ExportStockXlsx(c *gin.Context) {
	warehouseID := c.Query("warehouse_id")
	search := strings.TrimSpace(c.Query("q"))

	query := h.db.Model(&model.Inventory{}).
		Preload("Warehouse").
		Preload("Item.Category")

	if warehouseID != "" {
		query = query.Where("inventories.warehouse_id = ?", warehouseID)
	}

	// Filter pencarian diterapkan agar hasil Excel sesuai kata kunci pengguna.
	if search != "" {
		s := "%" + search + "%"
		query = query.Joins("JOIN items ON items.id = inventories.item_id").
			Where("items.name ILIKE ? OR items.item_code ILIKE ?", s, s)
	}

	var inventories []model.Inventory
	query.Order("inventories.current_stock DESC").Find(&inventories)

	f := excelize.NewFile()
	sheetName := "Data Persediaan"
	f.SetSheetName("Sheet1", sheetName)

	headers := []string{"No", "Gudang", "Kode Barang", "Nama Material", "Kategori", "Satuan", "Stok Saat Ini", "Safety Stock", "Harga Standar", "Total Nilai Persediaan"}
	for colIdx, hText := range headers {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 1)
		f.SetCellValue(sheetName, cell, hText)
	}

	for rowIdx, inv := range inventories {
		r := rowIdx + 2
		whName := "-"
		if inv.Warehouse != nil {
			whName = inv.Warehouse.Name
		}
		itemCode := "-"
		itemName := "-"
		catName := "Material Logistik"
		uom := "pcs"
		price := 0.0
		if inv.Item != nil {
			itemCode = inv.Item.ItemCode
			itemName = inv.Item.Name
			uom = inv.Item.UnitOfMeasure
			price = inv.Item.StandardPrice
			if inv.Item.Category != nil {
				catName = inv.Item.Category.Name
			}
		}

		f.SetCellValue(sheetName, fmt.Sprintf("A%d", r), rowIdx+1)
		f.SetCellValue(sheetName, fmt.Sprintf("B%d", r), whName)
		f.SetCellValue(sheetName, fmt.Sprintf("C%d", r), itemCode)
		f.SetCellValue(sheetName, fmt.Sprintf("D%d", r), itemName)
		f.SetCellValue(sheetName, fmt.Sprintf("E%d", r), catName)
		f.SetCellValue(sheetName, fmt.Sprintf("F%d", r), uom)
		f.SetCellValue(sheetName, fmt.Sprintf("G%d", r), inv.CurrentStock)
		f.SetCellValue(sheetName, fmt.Sprintf("H%d", r), inv.SafetyStock)
		f.SetCellValue(sheetName, fmt.Sprintf("I%d", r), price)
		f.SetCellValue(sheetName, fmt.Sprintf("J%d", r), inv.CurrentStock*price)
	}

	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=Monitoring_Persediaan_%d.xlsx", time.Now().Unix()))

	_ = f.Write(c.Writer)
}

// ExportReorderPointXlsx menangani GET /api/inventories/reorder-point/export-xlsx.
//
// Sebelumnya rute ini diarahkan ke ExportStockXlsx sehingga berkas yang diunduh
// berisi stok persediaan, bukan rencana pengadaan. Handler ini menghasilkan
// berkas dengan kolom perencanaan pengadaan yang benar.
func (h *InventoryHandler) ExportReorderPointXlsx(c *gin.Context) {
	warehouseID := c.Query("warehouse_id")
	search := strings.TrimSpace(c.Query("q"))

	query := h.db.Model(&model.Inventory{}).
		Preload("Warehouse").
		Preload("Item")

	if warehouseID != "" {
		query = query.Where("inventories.warehouse_id = ?", warehouseID)
	}
	if search != "" {
		s := "%" + search + "%"
		query = query.Joins("JOIN items ON items.id = inventories.item_id").
			Where("items.name ILIKE ? OR items.item_code ILIKE ?", s, s)
	}

	var list []model.Inventory
	if err := query.Order("inventories.procurement_request DESC").Limit(1000).Find(&list).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}

	f := excelize.NewFile()
	sheetName := "Rencana Pengadaan"
	f.SetSheetName("Sheet1", sheetName)

	headers := []string{
		"NO", "KODE MATERIAL", "ITEM DESCRIPTION", "SATUAN", "STOCK AKHIR",
		"RATA2 PEMAKAIAN", "SAFETY STOCK", "KETERANGAN", "PENGAJUAN",
		"HARGA SATUAN (RP)", "RP. PENGAJUAN",
	}
	for colIdx, hText := range headers {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 1)
		f.SetCellValue(sheetName, cell, hText)
	}

	for idx, row := range list {
		r := idx + 2

		itemCode := "-"
		itemName := "-"
		uom := "pcs"
		price := 0.0
		if row.Item != nil {
			if row.Item.ItemCode != "" {
				itemCode = row.Item.ItemCode
			}
			if row.Item.Name != "" {
				itemName = row.Item.Name
			}
			if row.Item.UnitOfMeasure != "" {
				uom = row.Item.UnitOfMeasure
			}
			price = row.Item.StandardPrice
		}

		pengajuan := row.ProcurementRequest
		keterangan := ""
		if row.Notes != nil {
			keterangan = strings.TrimSpace(*row.Notes)
		}
		if keterangan == "" {
			if pengajuan > 0 || row.CurrentStock <= row.SafetyStock {
				keterangan = "ORDER SEGERA"
			} else {
				keterangan = "STOCK CUKUP"
			}
		}

		f.SetCellValue(sheetName, fmt.Sprintf("A%d", r), idx+1)
		f.SetCellValue(sheetName, fmt.Sprintf("B%d", r), itemCode)
		f.SetCellValue(sheetName, fmt.Sprintf("C%d", r), itemName)
		f.SetCellValue(sheetName, fmt.Sprintf("D%d", r), uom)
		f.SetCellValue(sheetName, fmt.Sprintf("E%d", r), row.CurrentStock)
		f.SetCellValue(sheetName, fmt.Sprintf("F%d", r), row.AvgMonthlyUsage)
		f.SetCellValue(sheetName, fmt.Sprintf("G%d", r), row.SafetyStock)
		f.SetCellValue(sheetName, fmt.Sprintf("H%d", r), keterangan)
		f.SetCellValue(sheetName, fmt.Sprintf("I%d", r), pengajuan)
		f.SetCellValue(sheetName, fmt.Sprintf("J%d", r), price)
		f.SetCellValue(sheetName, fmt.Sprintf("K%d", r), pengajuan*price)
	}

	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=Rencana_Pengadaan_%d.xlsx", time.Now().Unix()))

	_ = f.Write(c.Writer)
}
