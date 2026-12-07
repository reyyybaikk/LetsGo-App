package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"letsgo-backend-go/internal/config"
	"letsgo-backend-go/internal/database"
)

// Berkas SQL yang berisi skrip optimasi indeks. Daftar ini dicoba berurutan
// karena sebelumnya perintah ini hanya menunjuk satu berkas yang tidak ada
// sehingga selalu gagal.
var candidateFiles = []string{
	filepath.Join("migrations", "002_performance_indexes.sql"),
}

func main() {
	cfg := config.LoadConfig()
	db := database.InitDB(cfg)
	if db == nil {
		log.Fatal("DB failed")
	}

	var path string
	for _, candidate := range candidateFiles {
		if _, err := os.Stat(candidate); err == nil {
			path = candidate
			break
		}
	}
	if path == "" {
		log.Fatalf("Berkas SQL optimasi tidak ditemukan. Dicari: %v", candidateFiles)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		log.Fatalf("Read file error: %v", err)
	}

	if res := db.Exec(string(content)); res.Error != nil {
		log.Fatalf("Exec index optimization error: %v", res.Error)
	}

	fmt.Printf("✅ Berhasil mengaplikasikan seluruh indeks database optimasi dari %s\n", path)
}
