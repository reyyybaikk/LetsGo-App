package database

import (
	"context"
	"log"
	"net/url"
	"strings"
	"time"

	"letsgo-backend-go/internal/config"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var DB *gorm.DB

func InitDB(cfg *config.Config) *gorm.DB {
	if cfg.DatabaseURL == "" {
		log.Println("WARNING: DATABASE_URL kosong. Mode mock / Supabase REST.")
		return nil
	}

	gormConfig := &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	}

	databaseURL := normalizeSupabaseURL(cfg.DatabaseURL)
	db, err := gorm.Open(postgres.Open(databaseURL), gormConfig)
	if err != nil {
		log.Printf("Gagal koneksi ke PostgreSQL: %v\n", err)
		return nil
	}

	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("Gagal mengambil instance SQL DB: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		log.Printf("Gagal melakukan ping ke PostgreSQL: %v\n", err)
		_ = sqlDB.Close()
		return nil
	}

	// Connection Pool Optimization (Sangat Efisien & Mengurangi Handshake Latency)
	sqlDB.SetMaxIdleConns(20)
	sqlDB.SetMaxOpenConns(50)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)
	sqlDB.SetConnMaxIdleTime(10 * time.Minute)

	log.Println("✅ Terhubung langsung ke PostgreSQL Supabase via GORM Connection Pool")
	DB = db
	return db
}

// normalizeSupabaseURL uses Supabase's pooler when a direct database hostname
// is configured. The pooler is more reliable for local networks and IPv4-only
// environments where db.<project>.supabase.co may not resolve.
func normalizeSupabaseURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || !strings.HasPrefix(u.Hostname(), "db.") || !strings.HasSuffix(u.Hostname(), ".supabase.co") {
		return disablePreparedStatementCache(raw)
	}
	projectRef := strings.TrimSuffix(strings.TrimPrefix(u.Hostname(), "db."), ".supabase.co")
	if projectRef == "" || u.User == nil {
		return raw
	}
	password, _ := u.User.Password()
	u.User = url.UserPassword("postgres."+projectRef, password)
	u.Host = "aws-0-ap-southeast-1.pooler.supabase.com:6543"
	return disablePreparedStatementCache(u.String())
}

// Supabase's transaction pooler can reuse a backend connection for a different
// client connection. pgx's named prepared statements then collide with an
// existing statement, producing PostgreSQL error 42P05. Simple query mode
// avoids that pooler incompatibility.
func disablePreparedStatementCache(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	query := u.Query()
	query.Set("default_query_exec_mode", "exec")
	u.RawQuery = query.Encode()
	return u.String()
}
