package pdf

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// makePNG menulis PNG kecil (dengan kanal alpha) ke path dan mengembalikannya.
func makePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{
				R: uint8(x * 255 / max(w-1, 1)),
				G: uint8(y * 255 / max(h-1, 1)),
				B: 120,
				A: 220, // sengaja transparan sebagian untuk menguji komposit
			})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("buat PNG: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode PNG: %v", err)
	}
}

// makeJPEG menulis JPEG kecil ke path.
func makeJPEG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 20, G: uint8(x * 4), B: uint8(y * 4), A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("buat JPEG: %v", err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode JPEG: %v", err)
	}
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// buildDoc menyusun dokumen uji: judul, subjudul, nomor, meta, tabel panjang
// (lebih dari satu halaman), catatan, dan 4 blok tanda tangan.
func buildDoc(imgPath, jpegPath, missing string) Document {
	rows := make([][]string, 0, 70)
	for i := 1; i <= 70; i++ {
		rows = append(rows, []string{
			fmt.Sprintf("INV-%04d", i),
			fmt.Sprintf("Barang contoh nomor %d dengan nama agak panjang", i),
			fmt.Sprintf("%d", i*3),
			fmt.Sprintf("Rp %d", i*125000),
			fmt.Sprintf("2026-%02d-%02d", (i%12)+1, (i%27)+1),
		})
	}

	return Document{
		Title:     "SURAT KETERANGAN PEMERIKSAAN BARANG",
		Subtitle:  "Unit Logistik dan Pergudangan — Cabang Makassar",
		DocNumber: "SK/2026/XI/00123",
		Meta: [][2]string{
			{"Nomor Dokumen", "SK/2026/XI/00123"},
			{"Tanggal", "10 November 2026"},
			{"Pemeriksa", "Budi Santoso (NIP 19900101-2015-001)"},
			{"Lokasi", "Gudang Utama, Jalan Perintis Kemerdekaan No. 10, Makassar, Sulawesi Selatan"},
			{"Status", "Selesai (diverifikasi)"},
		},
		Columns: []Column{
			{Header: "Kode", Width: 1.2},
			{Header: "Nama Barang", Width: 4.0},
			{Header: "Qty", Width: 0.8, Align: "right"},
			{Header: "Nilai", Width: 1.6, Align: "right"},
			{Header: "Tanggal", Width: 1.4, Align: "center"},
		},
		Rows: rows,
		Notes: "Catatan: dokumen ini dibuat secara otomatis oleh sistem dan sah tanpa tanda tangan basah. " +
			"Periksa kembali kesesuaian jumlah barang fisik dengan data pada tabel di atas sebelum " +
			"dilakukan serah terima. Segala perbedaan wajib dilaporkan dalam 2x24 jam kerja. " +
			"Ketentuan lain mengikuti SOP pergudangan yang berlaku.",
		Signatures: []Signature{
			{Label: "Dibuat oleh", Name: "Andi Pratama", Signed: true},
			{Label: "Diperiksa oleh", Name: "Budi Santoso", ImagePath: imgPath, Signed: true},
			{Label: "Disetujui oleh", Name: "Citra Dewi", ImagePath: jpegPath},
			{Label: "Mengetahui", Name: "Dedi Kurniawan", ImagePath: missing},
		},
		Footer: "Let's Go App — dokumen dihasilkan otomatis, tanpa tanda tangan digital tersertifikasi.",
	}
}

func TestRenderDokumenPanjang(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "ttd.png")
	jpegPath := filepath.Join(dir, "ttd.jpg")
	makePNG(t, imgPath, 64, 32)
	makeJPEG(t, jpegPath, 48, 24)

	doc := buildDoc(imgPath, jpegPath, filepath.Join(dir, "tidak-ada.png"))

	out, err := Render(doc)
	if err != nil {
		t.Fatalf("Render gagal: %v", err)
	}
	if len(out) == 0 {
		t.Fatal("Render menghasilkan data kosong")
	}

	// Header & trailer.
	if !bytes.HasPrefix(out, []byte("%PDF-1.4")) {
		t.Errorf("PDF tidak diawali %%PDF-1.4: %q", out[:min(16, len(out))])
	}
	trimmed := bytes.TrimRight(out, "\r\n \t")
	if !bytes.HasSuffix(trimmed, []byte("%%EOF")) {
		t.Errorf("PDF tidak diakhiri %%EOF")
	}

	s := string(out)

	// Struktur objek wajib.
	for _, want := range []string{"/Type /Catalog", "/Type /Pages", "trailer", "startxref", "xref"} {
		if !strings.Contains(s, want) {
			t.Errorf("PDF tidak memuat %q", want)
		}
	}

	// Konsistensi jumlah halaman.
	countRe := regexp.MustCompile(`/Type /Pages\s*/Count (\d+)`)
	m := countRe.FindStringSubmatch(s)
	if m == nil {
		// Objek Pages diakhiri baris baru; coba pola lebih longgar.
		countRe = regexp.MustCompile(`/Count (\d+)`)
		m = countRe.FindStringSubmatch(s)
	}
	if m == nil {
		t.Fatal("tidak menemukan /Count pada objek /Pages")
	}
	declared, err := strconv.Atoi(m[1])
	if err != nil {
		t.Fatalf("nilai /Count tidak valid: %q", m[1])
	}
	actual := strings.Count(s, "/Type /Page\n") + strings.Count(s, "/Type /Page ") + strings.Count(s, "/Type /Page\r")

	if declared != actual {
		t.Errorf("/Count = %d tidak konsisten dengan jumlah objek /Type /Page = %d", declared, actual)
	}
	if declared < 2 {
		t.Errorf("dokumen uji seharusnya lebih dari satu halaman, dapat %d", declared)
	}

	// Gambar tersemat (PNG -> FlateDecode, JPEG -> DCTDecode).
	if !strings.Contains(s, "/Filter /FlateDecode") {
		t.Error("PNG tidak tersemat sebagai /FlateDecode")
	}
	if !strings.Contains(s, "/Filter /DCTDecode") {
		t.Error("JPEG tidak tersemat sebagai /DCTDecode")
	}
	if !strings.Contains(s, "/Subtype /Image") {
		t.Error("tidak ada objek gambar XObject")
	}

	// Offset xref harus menunjuk tepat ke kata kunci "xref".
	idx := strings.Index(s, "startxref")
	if idx < 0 {
		t.Fatal("startxref tidak ditemukan")
	}
	var xrefOff int
	if _, err := fmt.Sscanf(strings.TrimSpace(s[idx+len("startxref"):]), "%d", &xrefOff); err != nil {
		t.Fatalf("offset startxref tidak valid: %v", err)
	}
	if xrefOff <= 0 || xrefOff >= len(out) {
		t.Fatalf("offset startxref di luar rentang: %d", xrefOff)
	}
	if !strings.HasPrefix(s[xrefOff:], "xref") {
		t.Errorf("startxref (%d) tidak menunjuk ke tabel xref: %q", xrefOff, s[xrefOff:min(xrefOff+20, len(s))])
	}

	// Setiap entri xref harus menunjuk ke "N 0 obj" yang benar.
	body := s[xrefOff:]
	// Baris pertama adalah kata kunci "xref"; baris kedua adalah header
	// "0 <jumlah-entri>" (termasuk entri bebas objek 0).
	nl := strings.Index(body, "\n")
	if nl < 0 || strings.TrimSpace(body[:nl]) != "xref" {
		t.Fatalf("bagian xref tidak valid: %q", body[:min(nl+1, len(body))])
	}
	rest := body[nl+1:]
	nl2 := strings.Index(rest, "\n")
	if nl2 < 0 {
		t.Fatal("header xref tidak lengkap")
	}
	header := strings.Fields(strings.TrimSpace(rest[:nl2]))
	if len(header) != 2 || header[0] != "0" {
		t.Fatalf("header xref tidak valid: %q", rest[:nl2])
	}
	total, _ := strconv.Atoi(header[1])
	entries := make([]string, 0, total)
	start := nl + 1 + nl2 + 1
	for i := 0; i < total; i++ {
		e := start + i*20
		if e+19 > len(body) {
			t.Fatalf("tabel xref terpotong pada entri %d", i)
		}
		entries = append(entries, body[e:e+19])
	}
	if entries[0] != "0000000000 65535 f " {
		t.Errorf("entri xref 0 tidak valid: %q", entries[0])
	}
	for i := 1; i < total; i++ {
		off, err := strconv.Atoi(strings.TrimSpace(entries[i][:10]))
		if err != nil {
			t.Fatalf("offset xref entri %d tidak valid: %q", i, entries[i])
		}
		if off <= 0 || off >= len(out) {
			t.Fatalf("offset xref entri %d di luar rentang: %d", i, off)
		}
		want := fmt.Sprintf("%d 0 obj", i)
		if !strings.HasPrefix(s[off:], want) {
			t.Errorf("xref entri %d menunjuk ke %q, seharusnya %q", i, s[off:min(off+16, len(s))], want)
		}
	}

	// Escape teks.
	if got := escapePDF(`a(b)c\d`); got != `a\(b\)c\\d` {
		t.Errorf("escapePDF salah: %q", got)
	}
	if got := escapePDF("café — 你好"); got != "caf? ? ??" {
		t.Errorf("sanitasi non-ASCII salah: %q", got)
	}

	// Truncate harus memotong dengan "..." dan tetap muat.
	long := strings.Repeat("X", 200)
	cut := truncate(long, 60, 9, false)
	if !strings.HasSuffix(cut, "...") {
		t.Errorf("truncate tidak menambahkan '...': %q", cut)
	}
	if w := textWidth(cut, 9, false); w > 60.0001 {
		t.Errorf("hasil truncate terlalu lebar: %.2f", w)
	}
	if truncate("pendek", 60, 9, false) != "pendek" {
		t.Error("truncate mengubah teks yang sudah muat")
	}

	// Tulis hasil agar dapat diperiksa manusia.
	outDir := filepath.Join("out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("buat direktori out: %v", err)
	}
	outPath := filepath.Join(outDir, "contoh.pdf")
	if err := os.WriteFile(outPath, out, 0o644); err != nil {
		t.Fatalf("tulis contoh.pdf: %v", err)
	}
	abs, _ := filepath.Abs(outPath)
	t.Logf("contoh.pdf ditulis ke %s (%d byte, %d halaman)", abs, len(out), declared)
}

func TestRenderDokumenMinimal(t *testing.T) {
	// Dokumen tanpa tabel, tanpa meta, tanpa tanda tangan tidak boleh error.
	out, err := Render(Document{Title: "Kosong"})
	if err != nil {
		t.Fatalf("Render dokumen minimal gagal: %v", err)
	}
	if !bytes.HasPrefix(out, []byte("%PDF-1.4")) {
		t.Error("PDF minimal tidak diawali %PDF-1.4")
	}
	if !strings.Contains(string(out), "/Count 1") {
		t.Error("dokumen minimal seharusnya 1 halaman")
	}

	// Kolom ada tetapi baris kosong -> header tabel tetap dirender.
	out2, err := Render(Document{
		Columns: []Column{{Header: "A", Width: 1}, {Header: "B", Width: 1}},
	})
	if err != nil {
		t.Fatalf("Render header saja gagal: %v", err)
	}
	if !strings.Contains(string(out2), "/Count 1") {
		t.Error("dokumen header saja seharusnya 1 halaman")
	}
}

func TestKolomKosongTanpaTabel(t *testing.T) {
	out, err := Render(Document{
		Title: "Tanpa Tabel",
		Rows:  [][]string{{"a", "b"}},
		Notes: "catatan",
	})
	if err != nil {
		t.Fatalf("Render gagal: %v", err)
	}
	if strings.Contains(string(out), " re S\n") {
		t.Error("tabel/kotak seharusnya tidak dirender bila Columns kosong")
	}
}

func TestGambarRusakTidakError(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "rusak.png")
	if err := os.WriteFile(bad, []byte("bukan gambar sama sekali"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := Render(Document{
		Title:      "Gambar Rusak",
		Signatures: []Signature{{Label: "TTD", Name: "Nama", ImagePath: bad}},
	})
	if err != nil {
		t.Fatalf("gambar rusak tidak boleh menggagalkan Render: %v", err)
	}
	if !bytes.HasPrefix(out, []byte("%PDF-1.4")) {
		t.Error("hasil bukan PDF valid")
	}
}

func TestRenderIncludesVerificationQRCode(t *testing.T) {
	qrPath := filepath.Join(t.TempDir(), "verification.png")
	makePNG(t, qrPath, 64, 64)
	qr, err := os.ReadFile(qrPath)
	if err != nil {
		t.Fatal(err)
	}

	output, err := Render(Document{
		Title:              "Dokumen Resmi",
		VerificationQRCode: qr,
	})
	if err != nil {
		t.Fatalf("gagal merender QR verifikasi PDF: %v", err)
	}
	if !bytes.Contains(output, []byte("/Subtype /Image")) {
		t.Fatal("gambar QR tidak disematkan ke PDF")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
