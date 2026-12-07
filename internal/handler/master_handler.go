package handler

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"letsgo-backend-go/internal/middleware"
	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/pkg/cache"
	"letsgo-backend-go/pkg/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type MasterHandler struct {
	db *gorm.DB
}

func NewMasterHandler(db *gorm.DB) *MasterHandler {
	return &MasterHandler{db: db}
}

func (h *MasterHandler) GetWarehouses(c *gin.Context) {
	warehouseID := c.Query("warehouse_id")
	cacheKey := "master_warehouses:" + warehouseID
	if cached, ok := cache.GlobalCache.Get(cacheKey); ok {
		c.JSON(http.StatusOK, gin.H{"success": true, "warehouses": cached, "cached": true})
		return
	}

	var warehouses []model.Warehouse
	query := h.db.Preload("Locations").Where("is_active = ?", true)
	if warehouseID != "" {
		query = query.Where("id = ?", warehouseID)
	}
	if err := query.Order("name").Find(&warehouses).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}

	cache.GlobalCache.Set(cacheKey, warehouses, 10*time.Minute)
	c.JSON(http.StatusOK, gin.H{"success": true, "warehouses": warehouses})
}

func (h *MasterHandler) GetVendors(c *gin.Context) {
	cacheKey := "master_vendors"
	if cached, ok := cache.GlobalCache.Get(cacheKey); ok {
		c.JSON(http.StatusOK, gin.H{"success": true, "vendors": cached, "cached": true})
		return
	}

	var vendors []model.Vendor
	if err := h.db.Where("is_active = ?", true).Order("name").Find(&vendors).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}

	cache.GlobalCache.Set(cacheKey, vendors, 10*time.Minute)
	c.JSON(http.StatusOK, gin.H{"success": true, "vendors": vendors})
}

func (h *MasterHandler) GetContracts(c *gin.Context) {
	contractType := c.Query("type")
	cacheKey := "master_contracts:" + contractType
	if cached, ok := cache.GlobalCache.Get(cacheKey); ok {
		c.JSON(http.StatusOK, gin.H{"success": true, "contracts": cached, "cached": true})
		return
	}

	query := h.db.Preload("Vendor").Order("contract_date DESC")
	if contractType != "" {
		query = query.Where("contract_type = ?", contractType)
	}

	var contracts []model.Contract
	if err := query.Find(&contracts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}

	cache.GlobalCache.Set(cacheKey, contracts, 10*time.Minute)
	c.JSON(http.StatusOK, gin.H{"success": true, "contracts": contracts})
}

func (h *MasterHandler) GetCategories(c *gin.Context) {
	cacheKey := "master_categories"
	if cached, ok := cache.GlobalCache.Get(cacheKey); ok {
		c.JSON(http.StatusOK, gin.H{"success": true, "categories": cached, "cached": true})
		return
	}

	var categories []model.ItemCategory
	if err := h.db.Order("name").Find(&categories).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}

	cache.GlobalCache.Set(cacheKey, categories, 15*time.Minute)
	c.JSON(http.StatusOK, gin.H{"success": true, "categories": categories})
}

func (h *MasterHandler) GetUnits(c *gin.Context) {
	cacheKey := "master_units"
	if cached, ok := cache.GlobalCache.Get(cacheKey); ok {
		c.JSON(http.StatusOK, gin.H{"success": true, "units": cached, "cached": true})
		return
	}

	var units []model.OperationalUnit
	if err := h.db.Preload("Warehouse").Where("is_active = ?", true).Order("unit_name").Find(&units).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}

	cache.GlobalCache.Set(cacheKey, units, 15*time.Minute)
	c.JSON(http.StatusOK, gin.H{"success": true, "units": units})
}

// GetOfficers menangani GET /api/master/officers.
// Mendukung filter `position` yang dicocokkan ke kolom position_type,
// sehingga daftar Pemeriksa pada form TUG tidak lagi berisi semua petugas.
func (h *MasterHandler) GetOfficers(c *gin.Context) {
	whID := c.Query("warehouse_id")
	position := strings.TrimSpace(c.Query("position"))
	cacheKey := "master_officers:" + whID + ":" + strings.ToUpper(position)
	if cached, ok := cache.GlobalCache.Get(cacheKey); ok {
		c.JSON(http.StatusOK, gin.H{"success": true, "officers": cached, "cached": true})
		return
	}

	var officers []model.WarehouseOfficer
	query := h.db.Preload("Warehouse").Where("is_active = ?", true)
	if whID != "" {
		query = query.Where("warehouse_id = ?", whID)
	}
	if position != "" {
		// Pencocokan tanpa memandang huruf besar/kecil dan spasi tepi.
		query = query.Where("UPPER(BTRIM(COALESCE(position_type, ''))) = ?", strings.ToUpper(position))
	}

	if err := query.Order("officer_name").Find(&officers).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}

	cache.GlobalCache.Set(cacheKey, officers, 10*time.Minute)
	c.JSON(http.StatusOK, gin.H{"success": true, "officers": officers})
}

// defaultFunctionOptions dipakai bila tabel contracts belum memiliki data division.
var defaultFunctionOptions = []string{
	"PEMBANGKITAN",
	"DISTRIBUSI",
	"TRANSMISI DAN GARDU INDUK",
	"PELAYANAN PELANGGAN",
	"BEYOND KWH",
}

// defaultWorkOptions mengikuti daftar pekerjaan baku pada form TUG.
var defaultWorkOptions = []string{
	"Pelayanan Teknik",
	"Pemeliharaan Distribusi",
	"Operasi Gardu Induk & Transmisi",
	"Ground Patrol & Inspeksi",
	"Rabas-Rabas Pohon (ROW)",
	"Operasi Pembangkit Tersebar",
	"Beyond kWh & Layanan Khusus",
}

// GetFunctionsWorks menangani GET /api/master/functions-works.
// Respons memakai key `functions` dan `works` yang dibaca langsung oleh
// dropdown form TUG 4, TUG 8, TUG 9, TUG 10, dan layar cetak QR.
func (h *MasterHandler) GetFunctionsWorks(c *gin.Context) {
	cacheKey := "master_functions_works_v2"
	if cached, ok := cache.GlobalCache.Get(cacheKey); ok {
		c.JSON(http.StatusOK, cached)
		return
	}

	// `functions` diambil dari kolom division pada tabel contracts.
	var functions []string
	h.db.Table("contracts").
		Distinct().
		Where("division IS NOT NULL AND BTRIM(division) <> ''").
		Order("division").
		Pluck("division", &functions)

	cleaned := make([]string, 0, len(functions))
	for _, f := range functions {
		if v := strings.TrimSpace(f); v != "" {
			cleaned = append(cleaned, v)
		}
	}
	if len(cleaned) == 0 {
		cleaned = defaultFunctionOptions
	}

	// `works` memakai daftar baku, tetapi tetap ditambah nilai work_name yang
	// sudah pernah dipakai transaksi agar tidak ada pilihan yang hilang.
	var usedWorks []string
	h.db.Table("transactions").
		Distinct().
		Where("work_name IS NOT NULL AND BTRIM(work_name) <> ''").
		Order("work_name").
		Pluck("work_name", &usedWorks)

	works := make([]string, 0, len(defaultWorkOptions)+len(usedWorks))
	seen := make(map[string]bool, len(defaultWorkOptions)+len(usedWorks))
	for _, w := range append(append([]string{}, defaultWorkOptions...), usedWorks...) {
		v := strings.TrimSpace(w)
		if v == "" || seen[strings.ToLower(v)] {
			continue
		}
		seen[strings.ToLower(v)] = true
		works = append(works, v)
	}

	result := gin.H{
		"success":   true,
		"functions": cleaned,
		"works":     works,
	}
	cache.GlobalCache.Set(cacheKey, result, 15*time.Minute)
	c.JSON(http.StatusOK, result)
}

func (h *MasterHandler) GetDashboardSummary(c *gin.Context) {
	reqWhID := c.Query("warehouse_id")
	var userWarehouseID string
	var isGlobal bool = true
	if claims, ok := c.Get("user"); ok {
		jwtClaims := claims.(*utils.JWTClaims)
		isGlobal = middleware.IsGlobalRole(jwtClaims)
		if jwtClaims.WarehouseID != nil {
			userWarehouseID = *jwtClaims.WarehouseID
		}
	}

	effectiveWhID := userWarehouseID
	if isGlobal && reqWhID != "" {
		effectiveWhID = reqWhID
	}

	cacheKey := fmt.Sprintf("dashboard_summary:%t:%s", isGlobal, effectiveWhID)
	if cached, ok := cache.GlobalCache.Get(cacheKey); ok {
		c.JSON(http.StatusOK, cached)
		return
	}

	var totalItems int64
	var totalTransactions int64
	var pendingApprovals int64

	// Jalankan ketiga query COUNT(*) secara paralel dengan goroutine untuk memangkas latency RTT
	var wg sync.WaitGroup
	wg.Add(3)

	go func() {
		defer wg.Done()
		h.db.Model(&model.Item{}).Where("is_active = ?", true).Count(&totalItems)
	}()

	go func() {
		defer wg.Done()
		txQuery := h.db.Model(&model.Transaction{})
		if effectiveWhID != "" {
			txQuery = txQuery.Where("source_warehouse_id = ? OR target_warehouse_id = ?", effectiveWhID, effectiveWhID)
		}
		txQuery.Count(&totalTransactions)
	}()

	go func() {
		defer wg.Done()
		h.db.Model(&model.Transaction{}).Where("status = ?", "SUBMITTED").Count(&pendingApprovals)
	}()

	wg.Wait()

	result := gin.H{
		"success": true,
		"summary": gin.H{
			"total_items":        totalItems,
			"total_transactions": totalTransactions,
			"pending_approvals":  pendingApprovals,
		},
	}

	cache.GlobalCache.Set(cacheKey, result, 1*time.Minute)
	c.JSON(http.StatusOK, result)
}

func (h *MasterHandler) GetMonitoringAnalytics(c *gin.Context) {
	whID := c.Query("warehouse_id")
	cacheKey := "analytics_" + whID
	if cached, ok := cache.GlobalCache.Get(cacheKey); ok {
		if rawStr, ok := cached.(string); ok {
			c.Header("Content-Type", "application/json")
			c.String(http.StatusOK, rawStr)
			return
		}
		c.JSON(http.StatusOK, cached)
		return
	}

	var rawJSON string
	var err error
	if whID != "" {
		err = h.db.Raw("SELECT get_monitoring_dashboard_analytics(?::uuid)::text", whID).Scan(&rawJSON).Error
	} else {
		err = h.db.Raw("SELECT get_monitoring_dashboard_analytics(NULL)::text").Scan(&rawJSON).Error
	}

	if err != nil || rawJSON == "" {
		fallback := gin.H{
			"success": true,
			"summary": gin.H{
				"total_items":          0,
				"critical_stock_count": 0,
				"pending_tugs":         0,
				"total_asset_value":    0,
			},
			"monthly_usage":     []interface{}{},
			"fast_moving_items": []interface{}{},
			"usage_by_function": []interface{}{},
		}
		cache.GlobalCache.Set(cacheKey, fallback, 1*time.Minute)
		c.JSON(http.StatusOK, fallback)
		return
	}

	cache.GlobalCache.Set(cacheKey, rawJSON, 3*time.Minute)

	c.Header("Content-Type", "application/json")
	c.String(http.StatusOK, rawJSON)
}

// CreateUnitRequest payload untuk POST /api/master/units/create
type CreateUnitRequest struct {
	WarehouseID  *string `json:"warehouse_id"`
	UnitName     string  `json:"unit_name" binding:"required"`
	JobType      *string `json:"job_type"`
	FunctionName *string `json:"function_name"`
}

// CreateUnit menangani POST /api/master/units/create
func (h *MasterHandler) CreateUnit(c *gin.Context) {
	var req CreateUnitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Nama unit (unit_name) wajib diisi."})
		return
	}

	unitName := strings.TrimSpace(req.UnitName)
	var whUUID *uuid.UUID
	if req.WarehouseID != nil && *req.WarehouseID != "" {
		u, err := uuid.Parse(*req.WarehouseID)
		if err == nil {
			whUUID = &u
		}
	}

	unit := model.OperationalUnit{
		ID:           uuid.New(),
		WarehouseID:  whUUID,
		UnitName:     unitName,
		JobType:      req.JobType,
		FunctionName: req.FunctionName,
		IsActive:     true,
		CreatedAt:    time.Now(),
	}

	if err := h.db.Create(&unit).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Gagal menambahkan unit operasional: " + err.Error()})
		return
	}

	cache.GlobalCache.Delete("master_units")
	invalidateAnalytics()

	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"message": "Unit operasional berhasil dibuat.",
		"unit":    unit,
	})
}

// CreateVendorRequest payload untuk POST /api/master/vendors/create.
// Frontend mengirim `phone`, sementara sebagian klien lain memakai
// `phone_number`; keduanya diterima agar nomor telepon tidak pernah hilang.
type CreateVendorRequest struct {
	Name        string  `json:"name" binding:"required"`
	Address     *string `json:"address"`
	Phone       *string `json:"phone"`
	PhoneNumber *string `json:"phone_number"`
	Email       *string `json:"email"`
}

// resolvedPhone memilih nomor telepon dari salah satu key yang dikirim klien.
func (r CreateVendorRequest) resolvedPhone() *string {
	for _, candidate := range []*string{r.Phone, r.PhoneNumber} {
		if candidate != nil && strings.TrimSpace(*candidate) != "" {
			return candidate
		}
	}
	return nil
}

// CreateVendor menangani POST /api/master/vendors/create
func (h *MasterHandler) CreateVendor(c *gin.Context) {
	var req CreateVendorRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Nama vendor (name) wajib diisi."})
		return
	}

	vendorName := strings.TrimSpace(req.Name)
	vendor := model.Vendor{
		ID:        uuid.New(),
		Name:      vendorName,
		Address:   req.Address,
		Phone:     req.resolvedPhone(),
		Email:     req.Email,
		IsActive:  true,
		CreatedAt: time.Now(),
	}

	if err := h.db.Create(&vendor).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Gagal menambahkan vendor: " + err.Error()})
		return
	}

	cache.GlobalCache.Delete("master_vendors")
	invalidateAnalytics()

	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"message": "Vendor berhasil ditambahkan.",
		"vendor":  vendor,
	})
}
