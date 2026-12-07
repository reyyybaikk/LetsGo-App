package handler

import (
	"letsgo-backend-go/pkg/cache"
)

// Paket cache memakai satu map global. Kunci cache hampir selalu mengandung
// parameter kueri (warehouse_id, q, page, dst.) sehingga penghapusan harus
// dilakukan berdasarkan awalan kunci, bukan per kunci pasti.
//
// Setiap handler yang melakukan operasi tulis memanggil helper di bawah agar
// pengguna tidak menerima data lama dari cache.

// cachePrefixes adalah awalan kunci cache yang dipakai aplikasi ini.
var cachePrefixes = []string{
	"master_",
	"items:",
	"inventories:",
	"reorder_point:",
	"transactions:",
	"dashboard_summary:",
	"analytics_",
}

// invalidateMasterCache menghapus seluruh cache data master.
func invalidateMasterCache() {
	cache.GlobalCache.DeletePrefix("master_")
}

// invalidateAnalytics menghapus cache analitik monitoring.
func invalidateAnalytics() {
	cache.GlobalCache.DeletePrefix("analytics_")
}

// invalidateDashboard menghapus cache ringkasan dashboard.
func invalidateDashboard() {
	cache.GlobalCache.DeletePrefix("dashboard_summary:")
}

// invalidateInventoryCache menghapus cache inventori dan titik pemesanan ulang.
func invalidateInventoryCache() {
	cache.GlobalCache.DeletePrefix("inventories:")
	cache.GlobalCache.DeletePrefix("reorder_point:")
}

// invalidateTransactionCache menghapus cache daftar transaksi.
func invalidateTransactionCache() {
	cache.GlobalCache.DeletePrefix("transactions:")
}

// invalidateItemCache menghapus cache katalog item.
func invalidateItemCache() {
	cache.GlobalCache.DeletePrefix("items:")
}

// invalidateAfterWrite membersihkan seluruh cache yang bergantung pada data
// transaksi, stok, dan analitik. Dipanggil setelah transaksi dibuat, diubah,
// ditandatangani, atau dipublikasikan.
func invalidateAfterWrite() {
	invalidateTransactionCache()
	invalidateInventoryCache()
	invalidateDashboard()
	invalidateAnalytics()
	invalidateItemCache()
}
