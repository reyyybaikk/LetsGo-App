package main

import (
	"log"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"letsgo-backend-go/internal/config"
	"letsgo-backend-go/internal/database"
	"letsgo-backend-go/internal/handler"
	"letsgo-backend-go/internal/middleware"
	"letsgo-backend-go/pkg/storage"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

func main() {
	cfg := config.LoadConfig()
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	if cfg.GinMode == "release" {
		gin.SetMode(gin.ReleaseMode)
	}

	trustedProxies := splitCSV(cfg.TrustedProxies)
	r := gin.New()
	if err := r.SetTrustedProxies(trustedProxies); err != nil {
		log.Fatalf("TRUSTED_PROXIES tidak valid: %v", err)
	}
	r.Use(middleware.RequestID(), middleware.AccessLog(), middleware.Recovery())

	// Pastikan seluruh direktori unggahan tersedia sejak awal. Sebelumnya
	// direktori tanda tangan dan inspeksi tidak pernah dibuat sehingga
	// penyimpanan berkas gagal tanpa terdeteksi.
	if err := storage.EnsureDirs(); err != nil {
		log.Fatalf("Gagal menyiapkan direktori unggahan: %v", err)
	}

	db := database.InitDB(cfg)

	// Native Android clients do not need CORS. Browser access is enabled only
	// for explicitly configured, exact HTTP(S) origins.
	if allowOrigins, err := config.ParseCORSOrigins(cfg.CorsOrigins); err != nil {
		log.Fatalf("CORS_ORIGINS tidak valid: %v", err)
	} else if len(allowOrigins) > 0 {
		r.Use(cors.New(cors.Config{
			AllowOrigins:     allowOrigins,
			AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
			AllowHeaders:     []string{"Origin", "Content-Type", "Accept", "Authorization", "Idempotency-Key"},
			ExposeHeaders:    []string{"Content-Length", "Content-Disposition", "X-Request-ID"},
			AllowCredentials: false,
			MaxAge:           12 * time.Hour,
		}))
	}

	// Static route untuk file upload
	r.Static("/uploads", "./uploads")

	// Health Check Root
	r.GET("/", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "ONLINE",
			"app":     "Lets Go Monitoring REST API (Golang Native Edition)",
			"company": "PT PLN Services Kalimantan 2",
			"version": "2.0.0",
			"runtime": "Golang Gin + GORM",
			"time":    time.Now().Format(time.RFC3339),
		})
	})

	// Handlers
	authH := handler.NewAuthHandler(db, cfg)
	masterH := handler.NewMasterHandler(db)
	itemH := handler.NewItemHandler(db)
	invH := handler.NewInventoryHandler(db)
	txH := handler.NewTransactionHandlerWithWhatsApp(db, handler.WhatsAppConfig{
		DeviceID:  cfg.WhacenterDeviceID,
		Recipient: cfg.WhacenterRecipient,
	})
	verificationH := handler.NewDocumentVerificationHandler(db)
	recipientSigningH := handler.NewRecipientSigningHandler(db, txH, handler.RecipientSigningOptions{
		BaseURL:      cfg.RecipientSigningBaseURL,
		Secret:       cfg.RecipientSigningSecret,
		WebhookURL:   cfg.RecipientOTPWebhookURL,
		WebhookToken: cfg.RecipientOTPWebhookToken,
		ConsentText:  cfg.RecipientConsentText,
	})
	opnameH := handler.NewOpnameHandler(db)
	uploadH := handler.NewUploadHandler()

	r.GET("/verify/:token", verificationH.DocumentVerificationPage)
	r.GET("/api/public/document-verifications/:token", verificationH.GetPublicDocumentVerification)
	r.GET("/recipient/sign/", recipientSigningH.Page)
	r.GET("/recipient/signing.js", recipientSigningH.Script)

	api := r.Group("/api")
	api.Use(middleware.RequireDatabase(db))
	publicRecipientSigning := api.Group("/public/recipient-signing")
	publicRecipientSigning.Use(middleware.NewRequestRateLimiter(30, time.Minute, 10000).Middleware())
	{
		publicRecipientSigning.POST("/context", recipientSigningH.Context)
		publicRecipientSigning.POST("/otp", recipientSigningH.RequestOTP)
		publicRecipientSigning.POST("/verify", recipientSigningH.VerifyOTP)
		publicRecipientSigning.POST("/profiles", recipientSigningH.Profiles)
		publicRecipientSigning.POST("/confirm", recipientSigningH.Confirm)
	}

	// Public Auth Routes
	authRoutes := api.Group("/auth")
	{
		loginLimiter := middleware.NewLoginRateLimiter(5, 15*time.Minute, 10000)
		authRoutes.POST("/login", loginLimiter.Middleware(), authH.Login)
	}

	// Protected Routes
	protected := api.Group("")
	protected.Use(middleware.AuthMiddleware(cfg), middleware.WarehouseScope())
	{
		// Auth Self & Admin
		protected.GET("/auth/me", authH.GetMe)
		protected.POST("/auth/change-password", authH.ChangePassword)
		protected.POST("/auth/provision-warehouse-officers", middleware.RequireRoles("admin"), authH.ProvisionWarehouseOfficers)
		protected.POST("/auth/reset-pending-warehouse-officer-passwords", middleware.RequireRoles("admin"), authH.ResetPendingWarehouseOfficerPasswords)

		// Upload
		protected.POST("/upload", uploadH.UploadFile)

		// Master Data
		master := protected.Group("/master")
		{
			master.GET("/warehouses", masterH.GetWarehouses)
			master.GET("/vendors", masterH.GetVendors)
			master.GET("/categories", masterH.GetCategories)
			master.GET("/units", masterH.GetUnits)
			master.GET("/contracts", masterH.GetContracts)
			master.GET("/officers", masterH.GetOfficers)
			master.GET("/functions-works", masterH.GetFunctionsWorks)
			master.GET("/dashboard-summary", masterH.GetDashboardSummary)
			master.GET("/monitoring-analytics", masterH.GetMonitoringAnalytics)

			// Admin Master Creation
			master.POST("/units/create", middleware.RequireRoles("admin"), masterH.CreateUnit)
			master.POST("/vendors/create", middleware.RequireRoles("admin"), masterH.CreateVendor)
		}

		// Items (Katalog & Scanner)
		items := protected.Group("/items")
		{
			items.GET("", itemH.SearchItems)
			items.GET("/:code", itemH.GetItemByCode)
			items.POST("/create", middleware.RequireRoles("admin"), itemH.CreateItem)
		}

		// Inventories & ROP
		inv := protected.Group("/inventories")
		{
			inv.GET("", invH.GetInventories)
			inv.GET("/reorder-point", invH.GetReorderPoint)
			inv.GET("/export-stock-xlsx", invH.ExportStockXlsx)
			inv.GET("/reorder-point/export-xlsx", invH.ExportReorderPointXlsx)
		}

		// Transactions (TUG 4, 5, 8, 9, 10)
		tx := protected.Group("/transactions")
		{
			// Rute statis didaftarkan lebih dulu agar tidak tertelan oleh /:id.
			tx.GET("/export-xlsx", txH.ExportTransactionsXlsx)
			tx.POST("/create", txH.CreateTransaction)
			tx.POST("/approval", middleware.RequireRoles("admin", "manager"), txH.ApproveTransaction)

			tx.GET("", txH.GetTransactions)
			tx.GET("/:id", txH.GetTransactionDetail)
			tx.GET("/:id/qr", txH.GetTransactionQr)

			// Workflow & Approval
			tx.POST("/:id/workflow", txH.WorkflowAction)
			tx.POST("/:id/recipient-signing-link", middleware.NewRequestRateLimiter(10, time.Minute, 10000).Middleware(), recipientSigningH.CreateLink)
			tx.POST("/:id/signatures/:stage", txH.UploadSignature)
			tx.POST("/:id/signatures/:stage/confirm", txH.ConfirmDigitalSignature)
			tx.POST("/:id/photo", txH.UploadInspectionPhoto)
			tx.PUT("/:id", txH.UpdateTransaction)
			tx.PATCH("/:id", txH.UpdateTransaction)
			tx.POST("/:id/cancel", txH.CancelTransaction)
			tx.DELETE("/:id", txH.CancelTransaction)
		}

		// Stock Opname
		opname := protected.Group("/opname")
		{
			opname.GET("", opnameH.GetOpnames)
			opname.POST("/submit", middleware.RequireRoles("admin", "manager", "pic_gudang", "pemeriksa"), opnameH.SubmitOpname)
		}
	}

	log.Printf("⚡ LETS GO GOLANG API AKTIF DI PORT: %s\n", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatalf("Server gagal dijalankan: %v", err)
	}
}

func splitCSV(value string) []string {
	result := make([]string, 0)
	for _, part := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}
