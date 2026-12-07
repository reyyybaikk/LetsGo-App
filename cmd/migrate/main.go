// Command migrate menjalankan berkas SQL migrasi pada database LetsGo.
//
// Pemakaian:
//
//	go run ./cmd/migrate                        # menjalankan semua *.sql di ./migrations secara berurutan
//	go run ./cmd/migrate migrations/001_x.sql   # menjalankan satu berkas tertentu
//
// Setiap berkas dijalankan dalam satu transaksi. Bila berkas memuat BEGIN/COMMIT
// sendiri, pernyataan itu tetap valid karena PostgreSQL memakai savepoint.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"letsgo-backend-go/internal/config"
	"letsgo-backend-go/internal/database"
)

func main() {
	cfg := config.LoadConfig()
	db := database.InitDB(cfg)
	if db == nil {
		log.Fatal("Database tidak tersedia. Periksa DATABASE_URL.")
	}

	files := os.Args[1:]
	if len(files) == 0 {
		matches, err := filepath.Glob(filepath.Join("migrations", "*.sql"))
		if err != nil {
			log.Fatalf("Gagal membaca direktori migrations: %v", err)
		}
		if len(matches) == 0 {
			log.Fatal("Tidak ada berkas migrasi di ./migrations")
		}
		sort.Strings(matches)
		files = matches
	}

	fmt.Printf("Menjalankan %d berkas migrasi...\n", len(files))
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			log.Fatalf("Gagal membaca %s: %v", file, err)
		}
		if strings.TrimSpace(string(content)) == "" {
			fmt.Printf("  LEWATI %s (kosong)\n", file)
			continue
		}

		if err := db.Exec(string(content)).Error; err != nil {
			log.Fatalf("Gagal menjalankan %s: %v", file, err)
		}
		fmt.Printf("  BERHASIL %s\n", file)
	}
	fmt.Println("Seluruh migrasi selesai.")
}
