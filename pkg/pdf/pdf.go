// Package pdf menghasilkan dokumen PDF resmi (A4 potret) secara mandiri.
//
// Paket ini tidak memiliki dependensi eksternal: seluruh struktur PDF ditulis
// mentah (raw PDF 1.4) hanya dengan stdlib Go. Font yang dipakai adalah font
// standar PDF (Helvetica dan Helvetica-Bold) sehingga tidak ada font yang
// disematkan.
//
// Cakupan:
//   - header dokumen (judul, subjudul, nomor dokumen, meta 2 kolom)
//   - tabel multi-kolom dengan header yang diulang di setiap halaman
//   - catatan paragraf
//   - blok tanda tangan berbingkai dengan gambar PNG/JPEG opsional
//   - footer kecil di setiap halaman
package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// API publik
// ---------------------------------------------------------------------------

// Column mendefinisikan satu kolom tabel.
type Column struct {
	Header string
	Width  float64 // lebar relatif (bukan absolut); total akan dinormalisasi
	Align  string  // "left" | "center" | "right"; kosong berarti "left"
}

// Signature adalah satu blok tanda tangan di bagian bawah dokumen.
type Signature struct {
	Label     string // mis. "TTD Pemeriksa"
	Name      string // nama penanda tangan
	ImagePath string // path file PNG atau JPEG di disk; boleh kosong
	Signed    bool   // true bila sudah ditandatangani
}

// Document adalah satu dokumen yang akan dirender.
type Document struct {
	Title              string // judul besar di tengah atas
	Subtitle           string // baris di bawah judul (boleh kosong)
	DocNumber          string // nomor dokumen (boleh kosong)
	VerificationQRCode []byte
	Meta               [][2]string // pasangan [label, nilai] yang dirender 2 kolom
	Columns            []Column    // header tabel; bila kosong tabel tidak dirender
	Rows               [][]string  // baris tabel; jumlah sel disesuaikan ke jumlah kolom
	Notes              string      // paragraf catatan di bawah tabel (boleh kosong)
	Signatures         []Signature // blok tanda tangan
	Footer             string      // teks kecil di kaki setiap halaman (boleh kosong)
}

// Render menghasilkan byte PDF yang valid.
func Render(doc Document) ([]byte, error) {
	b := newBuilder()

	// Nomor objek tetap di awal dokumen.
	catalogNum := b.alloc()  // 1
	pagesNum := b.alloc()    // 2
	fontRegNum := b.alloc()  // 3
	fontBoldNum := b.alloc() // 4
	infoNum := b.alloc()     // 5

	b.putStr(fontRegNum, "<<\n/Type /Font\n/Subtype /Type1\n/BaseFont /Helvetica\n/Encoding /WinAnsiEncoding\n>>")
	b.putStr(fontBoldNum, "<<\n/Type /Font\n/Subtype /Type1\n/BaseFont /Helvetica-Bold\n/Encoding /WinAnsiEncoding\n>>")

	// --- Gambar tanda tangan (kegagalan tidak fatal) ---
	sigImages := make([]*imgResource, len(doc.Signatures))
	var used []*imgResource
	for i, sig := range doc.Signatures {
		if strings.TrimSpace(sig.ImagePath) == "" {
			continue
		}
		res, err := loadImage(sig.ImagePath)
		if err != nil || res == nil {
			continue
		}
		res.objNum = b.alloc()
		res.name = fmt.Sprintf("Im%d", len(used)+1)
		sigImages[i] = res
		used = append(used, res)
	}
	var verificationQR *imgResource
	if len(doc.VerificationQRCode) > 0 {
		var err error
		verificationQR, err = loadPNG(doc.VerificationQRCode)
		if err != nil {
			return nil, fmt.Errorf("pdf: QR verifikasi tidak valid: %w", err)
		}
		verificationQR.objNum = b.alloc()
		verificationQR.name = fmt.Sprintf("Im%d", len(used)+1)
		used = append(used, verificationQR)
	}

	// --- Layout halaman ---
	l := newLayout()
	l.drawHeader(doc)
	l.drawMeta(doc.Meta)
	if len(doc.Columns) > 0 {
		l.drawTable(doc.Columns, doc.Rows)
	}
	if strings.TrimSpace(doc.Notes) != "" {
		l.drawNotes(doc.Notes)
	}
	l.drawSignatures(doc.Signatures, sigImages)
	if verificationQR != nil {
		l.drawVerificationQRCode(verificationQR)
	}

	pageCount := l.pageCount()
	for i, page := range l.pages {
		l.drawFooter(page, doc.Footer, i+1, pageCount)
	}

	// --- Objek gambar ---
	for _, res := range used {
		b.put(res.objNum, res.object())
	}

	// --- Objek konten + halaman ---
	pageNums := make([]int, pageCount)
	for i, page := range l.pages {
		contentNum := b.alloc()
		b.put(contentNum, streamObject("", page.Bytes()))

		pageNum := b.alloc()
		pageNums[i] = pageNum
		b.putStr(pageNum, pageObject(pagesNum, contentNum, fontRegNum, fontBoldNum, used))
	}

	// --- Objek Pages ---
	var kids bytes.Buffer
	for _, n := range pageNums {
		fmt.Fprintf(&kids, "%d 0 R ", n)
	}
	b.putStr(pagesNum, fmt.Sprintf("<<\n/Type /Pages\n/Count %d\n/Kids [ %s]\n>>",
		pageCount, strings.TrimSpace(kids.String())))

	// --- Catalog & Info ---
	b.putStr(catalogNum, fmt.Sprintf("<<\n/Type /Catalog\n/Pages %d 0 R\n>>", pagesNum))
	b.putStr(infoNum, infoObject(doc))

	return b.serialize(), nil
}

// ---------------------------------------------------------------------------
// Konstanta halaman (A4 potret)
// ---------------------------------------------------------------------------

const (
	pageW    = 595.28
	pageH    = 841.89
	marginX  = 40.0
	marginY  = 40.0
	contentW = pageW - 2*marginX
)

// ---------------------------------------------------------------------------
// Escape & pengukuran teks
// ---------------------------------------------------------------------------

// sanitize membuang karakter non-ASCII (diganti '?') dan karakter kontrol
// (diganti spasi) agar encoding font standar (WinAnsi) tidak rusak.
func sanitize(s string) string {
	clean := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 || c < 32 || c == 127 {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			b.WriteByte(' ')
		case r >= 32 && r < 127:
			b.WriteRune(r)
		default:
			b.WriteByte('?')
		}
	}
	return b.String()
}

// escapePDF meng-escape string untuk sintaks literal string PDF.
func escapePDF(s string) string {
	s = sanitize(s)
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '\\', '(', ')':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// Lebar karakter font standar Adobe (1/1000 em) untuk kode 32..126.
var widthRegular = [95]int{
	278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 278, 278, 584, 584, 584, 556,
	1015, 667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778,
	667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 278, 278, 278, 469, 556,
	333, 556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556,
	556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500, 334, 260, 334, 584,
}

var widthBold = [95]int{
	278, 333, 474, 556, 556, 889, 722, 238, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 333, 333, 584, 584, 584, 611,
	975, 722, 722, 722, 722, 667, 611, 778, 722, 278, 556, 722, 611, 833, 722, 778,
	667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 333, 278, 333, 584, 556,
	333, 556, 611, 556, 611, 556, 333, 611, 611, 278, 278, 556, 278, 889, 611, 611,
	611, 611, 389, 556, 333, 611, 556, 778, 556, 556, 500, 389, 280, 389, 584,
}

// textWidth menghitung lebar teks (dalam point) untuk `size` dan ketebalan font.
// Masukan harus sudah melalui sanitize.
func textWidth(s string, size float64, bold bool) float64 {
	tbl := &widthRegular
	if bold {
		tbl = &widthBold
	}
	var total float64
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 32 || c > 126 {
			total += float64(tbl['?'-32])
			continue
		}
		total += float64(tbl[c-32])
	}
	return total * size / 1000.0
}

// truncate memotong teks yang melebihi maxW dan menambahkan "..." di akhir.
func truncate(s string, maxW, size float64, bold bool) string {
	if maxW <= 0 {
		return ""
	}
	if textWidth(s, size, bold) <= maxW {
		return s
	}
	const ellipsis = "..."
	if textWidth(ellipsis, size, bold) > maxW {
		return ""
	}
	r := []rune(s)
	for len(r) > 0 && textWidth(string(r)+ellipsis, size, bold) > maxW {
		r = r[:len(r)-1]
	}
	return string(r) + ellipsis
}

// wrapText membagi teks menjadi beberapa baris yang muat pada maxW.
func wrapText(s string, maxW, size float64, bold bool) []string {
	words := strings.Fields(sanitize(s))
	if len(words) == 0 {
		return []string{""}
	}
	var lines []string
	cur := ""
	for _, w := range words {
		cand := w
		if cur != "" {
			cand = cur + " " + w
		}
		if textWidth(cand, size, bold) <= maxW {
			cur = cand
			continue
		}
		if cur != "" {
			lines = append(lines, truncate(cur, maxW, size, bold))
			cur = ""
		}
		if textWidth(w, size, bold) > maxW {
			lines = append(lines, truncate(w, maxW, size, bold))
		} else {
			cur = w
		}
	}
	if cur != "" {
		lines = append(lines, truncate(cur, maxW, size, bold))
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	return lines
}

// alignOffset menghitung pergeseran X sesuai perataan.
func alignOffset(align string, width, avail float64) float64 {
	switch strings.ToLower(strings.TrimSpace(align)) {
	case "center":
		return (avail - width) / 2
	case "right":
		return avail - width
	default:
		return 0
	}
}

// ---------------------------------------------------------------------------
// Operasi grafis pada content stream
// ---------------------------------------------------------------------------

func textOp(buf *bytes.Buffer, x, y float64, s, font string, size, gray float64) {
	if s == "" {
		return
	}
	fmt.Fprintf(buf, "BT %.2f %.2f Td /%s %.2f Tf %.3f g (%s) Tj ET\n",
		x, y, font, size, gray, escapePDF(s))
}

func fillRect(buf *bytes.Buffer, x, y, w, h, gray float64) {
	if w <= 0 || h <= 0 {
		return
	}
	fmt.Fprintf(buf, "%.3f g\n%.2f %.2f %.2f %.2f re f\n", gray, x, y, w, h)
}

func strokeRect(buf *bytes.Buffer, x, y, w, h float64) {
	if w <= 0 || h <= 0 {
		return
	}
	fmt.Fprintf(buf, "0.2 G 0.6 w\n%.2f %.2f %.2f %.2f re S\n0 G\n", x, y, w, h)
}

func hLine(buf *bytes.Buffer, x1, x2, y float64) {
	fmt.Fprintf(buf, "0.6 G 0.7 w\n%.2f %.2f m %.2f %.2f l S\n0 G\n", x1, y, x2, y)
}

func drawImageOp(buf *bytes.Buffer, name string, x, y, w, h float64) {
	if name == "" || w <= 0 || h <= 0 {
		return
	}
	fmt.Fprintf(buf, "q\n%.2f 0 0 %.2f %.2f %.2f cm\n/%s Do\nQ\n", w, h, x, y, name)
}

// ---------------------------------------------------------------------------
// Layout halaman
// ---------------------------------------------------------------------------

type layout struct {
	pages []*bytes.Buffer
	cur   *bytes.Buffer
	y     float64 // posisi atas konten berikutnya
}

func newLayout() *layout {
	l := &layout{}
	l.newPage()
	return l
}

func (l *layout) newPage() {
	l.cur = &bytes.Buffer{}
	l.pages = append(l.pages, l.cur)
	l.y = pageH - marginY
}

func (l *layout) pageCount() int { return len(l.pages) }

// need memastikan tersedia `h` point ruang vertikal; pindah halaman bila tidak.
func (l *layout) need(h float64) {
	if l.y-h < marginY {
		l.newPage()
	}
}

// text menggambar teks satu baris (terpotong bila melebihi avail).
func (l *layout) text(x, y float64, s, font string, size, gray, avail float64, align string) {
	s = sanitize(s)
	if avail > 0 {
		s = truncate(s, avail, size, font == fontBoldName)
	}
	w := textWidth(s, size, font == fontBoldName)
	textOp(l.cur, x+alignOffset(align, w, avail), y, s, font, size, gray)
}

const (
	fontRegularName = "F1"
	fontBoldName    = "F2"
)

func (l *layout) drawHeader(doc Document) {
	hasAny := false

	if strings.TrimSpace(doc.Title) != "" {
		lines := wrapText(doc.Title, contentW, 15, true)
		for _, ln := range lines {
			l.need(20)
			l.text(marginX, l.y-13, ln, fontBoldName, 15, 0, contentW, "center")
			l.y -= 20
		}
		hasAny = true
	}

	if strings.TrimSpace(doc.Subtitle) != "" {
		lines := wrapText(doc.Subtitle, contentW, 11, false)
		for _, ln := range lines {
			l.need(15)
			l.text(marginX, l.y-10, ln, fontRegularName, 11, 0.25, contentW, "center")
			l.y -= 15
		}
		hasAny = true
	}

	if strings.TrimSpace(doc.DocNumber) != "" {
		l.need(14)
		l.text(marginX, l.y-9, "Nomor: "+sanitize(doc.DocNumber), fontRegularName, 10, 0.15, contentW, "center")
		l.y -= 14
		hasAny = true
	}

	if hasAny {
		l.need(12)
		hLine(l.cur, marginX, pageW-marginX, l.y-7)
		l.y -= 12
	}
}

func (l *layout) drawMeta(meta [][2]string) {
	if len(meta) == 0 {
		return
	}
	const labelW = 140.0
	valueX := marginX + labelW
	valueW := contentW - labelW

	for _, kv := range meta {
		label := kv[0]
		value := kv[1]
		lines := wrapText(value, valueW, 10, false)
		h := float64(len(lines))*13 + 2
		l.need(h)
		top := l.y
		l.text(marginX, top-10, label, fontBoldName, 10, 0, labelW-6, "left")
		for i, ln := range lines {
			textOp(l.cur, valueX, top-10-float64(i)*13, ln, fontRegularName, 10, 0)
		}
		l.y = top - h
	}
	l.y -= 6
}

func normalizedWidths(cols []Column) []float64 {
	widths := make([]float64, len(cols))
	var sum float64
	for i, c := range cols {
		w := c.Width
		if w <= 0 {
			w = 1
		}
		widths[i] = w
		sum += w
	}
	if sum <= 0 {
		sum = float64(len(cols))
	}
	for i := range widths {
		widths[i] = widths[i] / sum * contentW
	}
	return widths
}

func colOffset(widths []float64, i int) float64 {
	x := marginX
	for j := 0; j < i; j++ {
		x += widths[j]
	}
	return x
}

func (l *layout) drawTable(cols []Column, rows [][]string) {
	const (
		padX     = 4.0
		padY     = 4.0
		cellSize = 9.0
		lineH    = cellSize * 1.25
	)

	widths := normalizedWidths(cols)

	headLines := make([][]string, len(cols))
	maxHeadLines := 1
	for i, c := range cols {
		headLines[i] = wrapText(c.Header, widths[i]-2*padX, cellSize, true)
		if len(headLines[i]) > maxHeadLines {
			maxHeadLines = len(headLines[i])
		}
	}
	headH := float64(maxHeadLines)*lineH + 2*padY

	drawHead := func() {
		l.need(headH)
		top := l.y
		fillRect(l.cur, marginX, top-headH, contentW, headH, 0.87)
		for i := range cols {
			x := colOffset(widths, i)
			for j, ln := range headLines[i] {
				y := top - padY - cellSize - float64(j)*lineH
				l.text(x+padX, y, ln, fontBoldName, cellSize, 0, widths[i]-2*padX, cols[i].Align)
			}
			strokeRect(l.cur, x, top-headH, widths[i], headH)
		}
		l.y = top - headH
	}

	drawHead()

	for r, row := range rows {
		cells := make([]string, len(cols))
		for i := range cols {
			if i < len(row) {
				cells[i] = row[i]
			}
		}

		cellLines := make([][]string, len(cols))
		maxLines := 1
		for i := range cols {
			cellLines[i] = wrapText(cells[i], widths[i]-2*padX, cellSize, false)
			if len(cellLines[i]) > maxLines {
				maxLines = len(cellLines[i])
			}
		}
		rowH := float64(maxLines)*lineH + 2*padY

		if l.y-rowH < marginY {
			// Pindah halaman dan gambar ulang header tabel.
			l.newPage()
			drawHead()
		}

		top := l.y
		if r%2 == 1 {
			fillRect(l.cur, marginX, top-rowH, contentW, rowH, 0.965)
		}
		for i := range cols {
			x := colOffset(widths, i)
			for j, ln := range cellLines[i] {
				y := top - padY - cellSize - float64(j)*lineH
				l.text(x+padX, y, ln, fontRegularName, cellSize, 0, widths[i]-2*padX, cols[i].Align)
			}
			strokeRect(l.cur, x, top-rowH, widths[i], rowH)
		}
		l.y = top - rowH
	}

	l.y -= 10
}

func (l *layout) drawNotes(notes string) {
	lines := wrapText(notes, contentW, 9.5, false)
	h := 16 + float64(len(lines))*12 + 6
	l.need(h)
	l.y -= 4
	l.text(marginX, l.y-11, "Catatan", fontBoldName, 10, 0, contentW, "left")
	l.y -= 16
	for _, ln := range lines {
		l.need(12)
		textOp(l.cur, marginX, l.y-9.5, ln, fontRegularName, 9.5, 0.15)
		l.y -= 12
	}
	l.y -= 6
}

func (l *layout) drawSignatures(sigs []Signature, imgs []*imgResource) {
	if len(sigs) == 0 {
		return
	}
	const (
		perRow  = 2
		gap     = 20.0
		boxH    = 55.0
		blockH  = 12 + boxH + 16
		rowGap  = 16.0
		labelSz = 9.0
		nameSz  = 10.0
	)
	blockW := (contentW - gap*float64(perRow-1)) / float64(perRow)

	for i := 0; i < len(sigs); i += perRow {
		n := perRow
		if len(sigs)-i < n {
			n = len(sigs) - i
		}
		l.need(blockH + rowGap)
		top := l.y

		for j := 0; j < n; j++ {
			idx := i + j
			sig := sigs[idx]
			bx := marginX + float64(j)*(blockW+gap)

			// Label di atas kotak.
			l.text(bx, top-labelSz, sig.Label, fontRegularName, labelSz, 0.15, blockW, "center")

			boxTop := top - 12
			boxY := boxTop - boxH
			fillRect(l.cur, bx, boxY, blockW, boxH, 0.985)
			strokeRect(l.cur, bx, boxY, blockW, boxH)

			// Gambar (bila ada) di dalam kotak.
			if res := imgs[idx]; res != nil {
				availW := blockW - 12
				availH := boxH - 10
				scale := availW / float64(res.width)
				if s2 := availH / float64(res.height); s2 < scale {
					scale = s2
				}
				dw := float64(res.width) * scale
				dh := float64(res.height) * scale
				drawImageOp(l.cur, res.name, bx+(blockW-dw)/2, boxY+(boxH-dh)/2, dw, dh)
			} else if sig.Signed {
				l.text(bx+4, boxY+boxH/2-3, "(ditandatangani)", fontRegularName, 8.5, 0.4, blockW-8, "center")
			}

			// Nama di bawah kotak.
			l.text(bx, boxY-12, sig.Name, fontBoldName, nameSz, 0, blockW, "center")
		}

		l.y = top - blockH - rowGap
	}
}

func (l *layout) drawVerificationQRCode(qr *imgResource) {
	const size = 58.0
	l.need(size + 16)
	top := l.y
	drawImageOp(l.cur, qr.name, marginX, top-size, size, size)
	l.text(marginX+size+12, top-17, "Pindai untuk verifikasi dokumen", fontBoldName, 9, 0, contentW-size-12, "left")
	l.y = top - size - 12
}

func (l *layout) drawFooter(buf *bytes.Buffer, footer string, page, total int) {
	y := marginY - 16
	if strings.TrimSpace(footer) != "" {
		f := sanitize(footer)
		textOp(buf, marginX, y, truncate(f, contentW-90, 8, false), fontRegularName, 8, 0.45)
	}
	label := fmt.Sprintf("Halaman %d dari %d", page, total)
	w := textWidth(label, 8, false)
	textOp(buf, pageW-marginX-w, y, label, fontRegularName, 8, 0.45)
}

// ---------------------------------------------------------------------------
// Gambar
// ---------------------------------------------------------------------------

type imgResource struct {
	objNum int
	name   string
	width  int
	height int
	filter string
	cs     string
	data   []byte
}

func (r *imgResource) object() []byte {
	extra := fmt.Sprintf("/Type /XObject\n/Subtype /Image\n/Width %d\n/Height %d\n/ColorSpace %s\n/BitsPerComponent 8\n/Filter /%s",
		r.width, r.height, r.cs, r.filter)
	return streamObject(extra, r.data)
}

// loadImage membaca PNG atau JPEG dari disk. PNG didekode penuh dan diubah
// menjadi data RGB mentah (alpha dikompositkan ke latar putih); JPEG dipakai
// mentah dengan filter /DCTDecode.
func loadImage(path string) (*imgResource, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("pdf: berkas gambar kosong: %s", path)
	}

	switch detectFormat(raw, path) {
	case "png":
		return loadPNG(raw)
	case "jpeg":
		return loadJPEG(raw)
	default:
		return nil, fmt.Errorf("pdf: format gambar tidak didukung: %s", path)
	}
}

func detectFormat(raw []byte, path string) string {
	if len(raw) >= 8 && bytes.Equal(raw[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}) {
		return "png"
	}
	if len(raw) >= 3 && raw[0] == 0xFF && raw[1] == 0xD8 && raw[2] == 0xFF {
		return "jpeg"
	}
	lower := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lower, ".png"):
		return "png"
	case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"):
		return "jpeg"
	}
	return ""
}

// loadPNG mendekode PNG lalu menyematkannya sebagai stream /FlateDecode
// dengan /ColorSpace /DeviceRGB. Semua model warna (grayscale, palet, RGBA)
// dikonversi ke RGB 8-bit; alpha dikompositkan ke latar putih.
func loadPNG(raw []byte) (*imgResource, error) {
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("pdf: PNG tanpa dimensi valid")
	}

	opaque := isOpaquePNG(src)

	pix := make([]byte, 0, w*h*3)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			if opaque || c.A == 255 {
				pix = append(pix, c.R, c.G, c.B)
				continue
			}
			// Komposit ke latar putih: out = c*a + 255*(1-a).
			pix = append(pix, composite(c.R, c.A), composite(c.G, c.A), composite(c.B, c.A))
		}
	}

	var comp bytes.Buffer
	zw := zlib.NewWriter(&comp)
	if _, err := zw.Write(pix); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}

	return &imgResource{
		width:  w,
		height: h,
		filter: "FlateDecode",
		cs:     "/DeviceRGB",
		data:   comp.Bytes(),
	}, nil
}

// composite mengompositkan kanal warna c dengan alpha a ke latar putih.
func composite(c, a uint8) uint8 {
	v := (int(c)*int(a) + 255*(255-int(a)) + 127) / 255
	if v > 255 {
		v = 255
	}
	return uint8(v)
}

func isOpaquePNG(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return o.Opaque()
	}
	switch img.ColorModel() {
	case color.GrayModel, color.Gray16Model, color.RGBAModel, color.RGBA64Model:
		return false
	default:
		return true
	}
}

// loadJPEG menyematkan data JPEG mentah dengan filter /DCTDecode.
func loadJPEG(raw []byte) (*imgResource, error) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, fmt.Errorf("pdf: JPEG tanpa dimensi valid")
	}

	cs := "/DeviceRGB"
	switch cfg.ColorModel {
	case color.GrayModel:
		cs = "/DeviceGray"
	case color.CMYKModel:
		return nil, fmt.Errorf("pdf: JPEG CMYK tidak didukung")
	}

	// Buang ekor setelah penanda EOI agar stream tetap rapi.
	if end := bytes.LastIndexByte(raw, 0xD9); end > 0 {
		raw = raw[:end+1]
	}

	return &imgResource{
		width:  cfg.Width,
		height: cfg.Height,
		filter: "DCTDecode",
		cs:     cs,
		data:   raw,
	}, nil
}

// ---------------------------------------------------------------------------
// Penulisan berkas PDF
// ---------------------------------------------------------------------------

type builder struct {
	objs [][]byte
}

func newBuilder() *builder { return &builder{} }

func (b *builder) alloc() int {
	b.objs = append(b.objs, nil)
	return len(b.objs)
}

func (b *builder) put(num int, body []byte) { b.objs[num-1] = body }

func (b *builder) putStr(num int, body string) { b.objs[num-1] = []byte(body) }

func streamObject(extra string, data []byte) []byte {
	var buf bytes.Buffer
	buf.WriteString("<<\n")
	fmt.Fprintf(&buf, "/Length %d", len(data))
	if extra != "" {
		buf.WriteString("\n")
		buf.WriteString(extra)
	}
	buf.WriteString("\n>>\nstream\n")
	buf.Write(data)
	buf.WriteString("\nendstream")
	return buf.Bytes()
}

func pageObject(parent, content, f1, f2 int, imgs []*imgResource) string {
	var xobj strings.Builder
	for _, r := range imgs {
		fmt.Fprintf(&xobj, "/%s %d 0 R ", r.name, r.objNum)
	}
	var res strings.Builder
	res.WriteString("/Resources <<\n")
	fmt.Fprintf(&res, "/Font << /%s %d 0 R /%s %d 0 R >>\n", fontRegularName, f1, fontBoldName, f2)
	if xobj.Len() > 0 {
		fmt.Fprintf(&res, "/XObject << %s>>\n", xobj.String())
	}
	res.WriteString("/ProcSet [/PDF /Text /ImageB /ImageC /ImageI]\n")
	res.WriteString(">>")

	return fmt.Sprintf("<<\n/Type /Page\n/Parent %d 0 R\n/MediaBox [0 0 %.2f %.2f]\n%s\n/Contents %d 0 R\n>>",
		parent, pageW, pageH, res.String(), content)
}

func infoObject(doc Document) string {
	now := time.Now()
	return fmt.Sprintf("<<\n/Producer (LetsGo PDF Generator)\n/Title (%s)\n/CreationDate (D:%s)\n>>",
		escapePDF(doc.Title), now.Format("20060102150405-07'00'"))
}

func (b *builder) serialize() []byte {
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	out.WriteString("%\xE2\xE3\xCF\xD3\n")

	offsets := make([]int, len(b.objs)+1)
	for i, body := range b.objs {
		offsets[i+1] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n", i+1)
		out.Write(body)
		out.WriteString("\nendobj\n")
	}

	xrefPos := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n", len(b.objs)+1)
	out.WriteString("0000000000 65535 f \n")
	for i := 1; i <= len(b.objs); i++ {
		fmt.Fprintf(&out, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&out, "trailer\n<<\n/Size %d\n/Root 1 0 R\n/Info 5 0 R\n>>\nstartxref\n%d\n%%%%EOF\n",
		len(b.objs)+1, xrefPos)

	return out.Bytes()
}
