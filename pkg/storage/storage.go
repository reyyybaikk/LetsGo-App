// Package storage memusatkan konvensi penyimpanan berkas LetsGo.
//
// Aplikasi menyimpan referensi berformat `storage://<bucket>/<path>` di kolom
// database (agar kompatibel dengan RPC Postgres yang memvalidasi pola tersebut),
// namun berkas fisiknya disimpan pada filesystem lokal di bawah ./uploads dan
// disajikan lewat rute statis /uploads.
//
// Package ini menerjemahkan referensi tersebut menjadi URL publik yang dapat
// langsung dipakai klien Android.
package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// Prefix referensi yang disimpan di kolom database.
	RefSignature  = "storage://transaction-signatures/"
	RefDocument   = "storage://transaction-documents/"
	RefInspection = "storage://transaction-inspection/"

	// Lokasi fisik relatif terhadap working directory proses.
	DirSignature  = "uploads/signatures"
	DirDocument   = "uploads/documents"
	DirInspection = "uploads/inspections"
)

// AllDirs mengembalikan seluruh direktori yang harus ada saat startup.
func AllDirs() []string {
	return []string{DirSignature, DirDocument, DirInspection}
}

// EnsureDirs membuat seluruh direktori unggahan bila belum ada.
// Dipanggil sekali saat server start agar penyimpanan berkas tidak pernah
// gagal hanya karena direktori belum dibuat.
func EnsureDirs() error {
	for _, dir := range AllDirs() {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("gagal membuat direktori %s: %w", dir, err)
		}
	}
	return nil
}

// SignatureReference membentuk referensi tanda tangan sesuai pola yang
// divalidasi oleh RPC record_transaction_signature / record_tug9_signature.
func SignatureReference(transactionID, filename string) string {
	return RefSignature + transactionID + "/" + filename
}

// DocumentReference membentuk referensi dokumen PDF resmi.
func DocumentReference(transactionID, filename string) string {
	return RefDocument + transactionID + "/" + filename
}

// InspectionReference membentuk referensi foto inspeksi.
func InspectionReference(transactionID, filename string) string {
	return RefInspection + transactionID + "/" + filename
}

// LocalPath mengubah referensi storage:// menjadi path fisik di disk.
// Mengembalikan string kosong bila referensi tidak dikenali.
func LocalPath(reference string) string {
	switch {
	case strings.HasPrefix(reference, RefSignature):
		return filepath.Join(DirSignature, strings.TrimPrefix(reference, RefSignature))
	case strings.HasPrefix(reference, RefDocument):
		return filepath.Join(DirDocument, strings.TrimPrefix(reference, RefDocument))
	case strings.HasPrefix(reference, RefInspection):
		return filepath.Join(DirInspection, strings.TrimPrefix(reference, RefInspection))
	default:
		return ""
	}
}

// SignedURL mengubah referensi storage:// menjadi URL absolut yang dapat
// dibuka perangkat Android. Nilai yang sudah berupa URL http/https atau yang
// tidak dikenali dikembalikan apa adanya agar aman terhadap data lama.
func SignedURL(reference, baseURL string) string {
	if reference == "" {
		return ""
	}
	if strings.HasPrefix(reference, "http://") || strings.HasPrefix(reference, "https://") {
		return reference
	}

	var rel string
	switch {
	case strings.HasPrefix(reference, RefSignature):
		rel = "uploads/signatures/" + strings.TrimPrefix(reference, RefSignature)
	case strings.HasPrefix(reference, RefDocument):
		rel = "uploads/documents/" + strings.TrimPrefix(reference, RefDocument)
	case strings.HasPrefix(reference, RefInspection):
		rel = "uploads/inspections/" + strings.TrimPrefix(reference, RefInspection)
	default:
		return reference
	}

	return strings.TrimRight(baseURL, "/") + "/" + rel
}

// SignedURLPtr adalah varian SignedURL untuk kolom bertipe *string.
func SignedURLPtr(reference *string, baseURL string) *string {
	if reference == nil || *reference == "" {
		return nil
	}
	out := SignedURL(*reference, baseURL)
	if out == "" {
		return nil
	}
	return &out
}
