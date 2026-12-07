package pdf

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"letsgo-backend-go/internal/documentverification"

	"github.com/xuri/excelize/v2"
)

func TestBuildTUG9WorkbookMovesFooterToFitItems(t *testing.T) {
	form := TUG9Form{
		DocumentNumber: "TUG9/2026/001",
		UnitRegion:     "Unit pelaksana",
		Unit:           "Unit tujuan",
		Work:           "Perbaikan mesin",
		RequestBasis:   "REQ-001",
		Recipient:      "Budi Santoso",
		Function:       "Pemeliharaan",
		Date:           "10-11-2026",
		Items: []TUG9Item{
			{Quantity: 2, Unit: "pcs", Name: "Material contoh", Code: "MAT-001", Amount: 250, Remark: "BAIK"},
			{Quantity: 1.5, Unit: "set", Name: "Komponen cadangan", Code: "PART-002", Amount: 125.5, Remark: "Catatan"},
		},
		Total: 375.5,
		Approval: TUG9Signer{
			Name:  "Manager Unit",
			Title: "Manager Unit Layanan Banjarmasin",
		},
		Inspector: TUG9Signer{
			Name:  "Petugas Pemeriksa",
			Title: "Team Leader Operasi UL Banjarmasin",
		},
		RecipientSign: TUG9Signer{
			Name:  "Budi Santoso",
			Title: "Petugas Lapangan",
		},
	}

	data, err := buildTUG9Workbook(form)
	if err != nil {
		t.Fatalf("buildTUG9Workbook gagal: %v", err)
	}
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gagal membuka hasil XLSX: %v", err)
	}
	defer workbook.Close()

	assertCell := func(cell, expected string) {
		t.Helper()
		value, err := workbook.GetCellValue(tug9SheetName, cell)
		if err != nil {
			t.Fatalf("gagal membaca sel %s: %v", cell, err)
		}
		if value != expected {
			t.Errorf("%s = %q; ingin %q", cell, value, expected)
		}
	}
	assertCell("C7", ": "+form.UnitRegion)
	assertCell("K7", ": "+form.Unit)
	assertCell("C8", ": "+form.Work)
	assertCell("K8", ": "+form.RequestBasis)
	assertCell("C9", ": "+form.Recipient)
	assertCell("K9", ": "+form.Function)
	assertCell("A13", "1")
	assertCell("B13", "2")
	assertCell("C13", "pcs")
	assertCell("D13", "Material contoh")
	assertCell("H13", "MAT-001")
	assertCell("K13", "BAIK")
	assertCell("A14", "2")
	assertCell("B14", "1.5")
	assertCell("D14", "Komponen cadangan")
	assertCell("H14", "PART-002")
	assertCell("H16", "Total :")
	assertCell("I16", "Rp 375.50")
	assertCell("I18", form.Date)
	assertCell("A27", "Manager Unit")
	assertCell("A20", "Menyetujui, Manager Unit Layanan Banjarmasin")
	assertCell("H20", "Pemeriksa, Team Leader Operasi UL Banjarmasin")
	assertCell("J20", "Penerima, Petugas Lapangan")
	assertCell("H27", "Petugas Pemeriksa")
	assertCell("J27", "Budi Santoso")
	assertCell("E27", "SOFYAN HARTOPO")
	for _, cell := range []string{"A27", "E27", "H27", "J27", "A20", "H20", "J20"} {
		styleID, err := workbook.GetCellStyle(tug9SheetName, cell)
		if err != nil {
			t.Fatalf("gagal membaca format sel %s: %v", cell, err)
		}
		style, err := workbook.GetStyle(styleID)
		if err != nil {
			t.Fatalf("gagal membaca gaya sel %s: %v", cell, err)
		}
		if style.Alignment == nil || style.Alignment.Horizontal != "center" {
			t.Errorf("isi sel %s tidak rata tengah: %+v", cell, style.Alignment)
		}
	}

	layout, err := workbook.GetPageLayout(tug9SheetName)
	if err != nil {
		t.Fatalf("gagal membaca tata letak halaman: %v", err)
	}
	if layout.Orientation == nil || *layout.Orientation != "landscape" {
		t.Errorf("orientasi halaman tidak landscape: %v", layout.Orientation)
	}
	if layout.FitToWidth == nil || *layout.FitToWidth != 1 || layout.FitToHeight == nil || *layout.FitToHeight != 0 {
		t.Errorf("skala halaman tidak disetel ke lebar 1 halaman dan tinggi bebas: %+v", layout)
	}

	names := workbook.GetDefinedName()
	printTitles, printArea := false, false
	for _, name := range names {
		switch name.Name {
		case "_xlnm.Print_Titles":
			printTitles = name.RefersTo == "'TUG-9'!$1:$12"
		case "_xlnm.Print_Area":
			printArea = name.RefersTo == "'TUG-9'!$A$1:$K$28"
		}
	}
	if !printTitles || !printArea {
		t.Errorf("judul dan area cetak dinamis tidak diatur: %+v", names)
	}
}

func TestBuildTUG9WorkbookPreservesTemplateForMaximumItems(t *testing.T) {
	form := TUG9Form{Items: make([]TUG9Item, tug9MaxItems)}
	data, err := buildTUG9Workbook(form)
	if err != nil {
		t.Fatalf("buildTUG9Workbook untuk batas item gagal: %v", err)
	}
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gagal membuka hasil XLSX: %v", err)
	}
	defer workbook.Close()

	value, err := workbook.GetCellValue(tug9SheetName, "H114")
	if err != nil {
		t.Fatal(err)
	}
	if value != "Total :" {
		t.Fatalf("baris total berubah untuk %d item: H114=%q", tug9MaxItems, value)
	}
	lastItem, err := workbook.GetCellValue(tug9SheetName, "A112")
	if err != nil {
		t.Fatal(err)
	}
	if lastItem != strconv.Itoa(tug9MaxItems) {
		t.Fatalf("baris item terakhir = %q; ingin %d", lastItem, tug9MaxItems)
	}
}

func TestBuildTUG9WorkbookRejectsInvalidItemCounts(t *testing.T) {
	for _, count := range []int{0, tug9MaxItems + 1} {
		_, err := buildTUG9Workbook(TUG9Form{Items: make([]TUG9Item, count)})
		if err == nil {
			t.Errorf("jumlah %d item seharusnya ditolak", count)
		}
	}
}

func TestBuildTUG9WorkbookPlacesSignaturesInsideTemplateBlocks(t *testing.T) {
	imagePath := filepath.Join(t.TempDir(), "approval.png")
	makePNG(t, imagePath, 64, 32)

	data, err := buildTUG9Workbook(TUG9Form{
		Items:         []TUG9Item{{Name: "Material"}},
		Approval:      TUG9Signer{ImagePath: imagePath},
		WarehouseHead: TUG9Signer{ImagePath: imagePath},
		Inspector:     TUG9Signer{ImagePath: imagePath},
		Verification:  TUG9Signer{ImagePath: imagePath},
		RecipientSign: TUG9Signer{ImagePath: imagePath},
	})
	if err != nil {
		t.Fatalf("gagal menambahkan gambar tanda tangan: %v", err)
	}
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gagal membuka hasil XLSX: %v", err)
	}
	defer workbook.Close()

	xlsx, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("gagal membaca struktur XLSX: %v", err)
	}
	type anchor struct {
		From struct {
			Col    int `xml:"col"`
			ColOff int `xml:"colOff"`
			Row    int `xml:"row"`
			RowOff int `xml:"rowOff"`
		} `xml:"from"`
		Picture struct {
			NonVisual struct {
				Properties struct {
					Description string `xml:"descr,attr"`
				} `xml:"cNvPr"`
			} `xml:"nvPicPr"`
		} `xml:"pic"`
	}
	type drawing struct {
		Anchors []anchor `xml:"twoCellAnchor"`
	}
	var signatureAnchors = make(map[string]anchor)
	for _, file := range xlsx.File {
		if !strings.HasPrefix(file.Name, "xl/drawings/drawing") || !strings.HasSuffix(file.Name, ".xml") {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			t.Fatalf("gagal membuka %s: %v", file.Name, err)
		}
		content, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatalf("gagal membaca %s: %v", file.Name, err)
		}
		var current drawing
		if err := xml.Unmarshal(content, &current); err != nil {
			t.Fatalf("gagal membaca anchor pada %s: %v", file.Name, err)
		}
		for _, candidate := range current.Anchors {
			if strings.HasPrefix(candidate.Picture.NonVisual.Properties.Description, "Tanda tangan ") {
				signatureAnchors[candidate.Picture.NonVisual.Properties.Description] = candidate
			}
		}
	}

	for _, expected := range []struct {
		name string
		col  int
		x    int
		y    int
	}{
		{"approval", 0, 149, 14},
		{"warehouse head", 4, 164, 14},
		{"inspector", 7, 110, 3},
		{"verification", 7, 110, 33},
		{"recipient", 9, 168, 14},
	} {
		placed, ok := signatureAnchors["Tanda tangan "+expected.name]
		if !ok {
			t.Errorf("anchor tanda tangan %s tidak ditemukan", expected.name)
			continue
		}
		if placed.From.Col < expected.col || placed.From.Col > expected.col+3 {
			t.Errorf("anchor %s berada di kolom %d, di luar blok template mulai kolom %d", expected.name, placed.From.Col, expected.col)
		}
		globalX := placed.From.ColOff / 9525
		for column := expected.col; column < placed.From.Col; column++ {
			columnName, err := excelize.ColumnNumberToName(column + 1)
			if err != nil {
				t.Fatal(err)
			}
			width, err := workbook.GetColWidth(tug9SheetName, columnName)
			if err != nil {
				t.Fatal(err)
			}
			globalX += tug9ColumnWidthPixels(width)
		}
		globalY := placed.From.RowOff / 9525
		if placed.From.Row < 20 || placed.From.Row > 22 {
			t.Errorf("anchor %s berada di baris %d, di luar area tanda tangan template", expected.name, placed.From.Row)
		}
		globalY += (placed.From.Row - 20) * 20
		if globalX != expected.x || globalY != expected.y {
			t.Errorf("posisi tanda tangan %s = %d/%d px; ingin %d/%d px", expected.name, globalX, globalY, expected.x, expected.y)
		}
	}
	if len(signatureAnchors) != 5 {
		t.Errorf("ditemukan %d anchor tanda tangan; ingin 5", len(signatureAnchors))
	}
}

func TestBuildTUG9WorkbookEmbedsVerificationQRCode(t *testing.T) {
	qrs := map[string][]byte{}
	qrHashes := map[[32]byte]bool{}
	for _, stage := range []string{"approval", "warehouse_head", "inspector", "recipient"} {
		qr, err := documentverification.GenerateQRCode("https://verify.example.test/verify/" + stage + "-opaque-token")
		if err != nil {
			t.Fatal(err)
		}
		hash := sha256.Sum256(qr)
		if qrHashes[hash] {
			t.Fatalf("QR tahap %s tidak unik", stage)
		}
		qrHashes[hash] = true
		qrs[stage] = qr
	}

	data, err := buildTUG9Workbook(TUG9Form{
		Items: []TUG9Item{{Name: "Material"}},
		Approval: TUG9Signer{
			Name:               "Manager",
			Title:              "Manager Unit Layanan Banjarmasin",
			VerificationQRCode: qrs["approval"],
		},
		WarehouseHead: TUG9Signer{
			Name:               "Kepala Gudang",
			VerificationQRCode: qrs["warehouse_head"],
		},
		Inspector: TUG9Signer{
			Name:               "Pemeriksa",
			Title:              "Team Leader Operasi UL Banjarmasin",
			VerificationQRCode: qrs["inspector"],
		},
		RecipientSign: TUG9Signer{
			Name:               "Penerima",
			Title:              "Petugas Lapangan",
			VerificationQRCode: qrs["recipient"],
		},
	})
	if err != nil {
		t.Fatalf("gagal menyematkan QR pada template TUG-9: %v", err)
	}
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gagal membuka hasil XLSX: %v", err)
	}
	defer workbook.Close()

	cells, err := workbook.GetPictureCells(tug9SheetName)
	if err != nil {
		t.Fatal(err)
	}
	expectedCells := map[string]bool{
		"B23": false,
		"F23": false,
		"H23": false,
		"K23": false,
	}
	for _, cell := range cells {
		if _, ok := expectedCells[cell]; ok {
			expectedCells[cell] = true
		}
	}
	for cell, found := range expectedCells {
		if !found {
			t.Errorf("QR verifikasi penanda tangan tidak berada di sel %s: %v", cell, cells)
		}
	}
	xlsx, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	qrPictureCount := 0
	qrDescriptions := map[string]bool{
		"QR verifikasi tanda tangan - approval":       false,
		"QR verifikasi tanda tangan - warehouse_head": false,
		"QR verifikasi tanda tangan - inspector":      false,
		"QR verifikasi tanda tangan - recipient":      false,
	}
	for _, file := range xlsx.File {
		if !strings.HasPrefix(file.Name, "xl/drawings/drawing") || !strings.HasSuffix(file.Name, ".xml") {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			t.Fatalf("gagal membuka %s: %v", file.Name, err)
		}
		content, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatalf("gagal membaca %s: %v", file.Name, err)
		}
		qrPictureCount += strings.Count(string(content), "QR verifikasi tanda tangan - ")
		for description := range qrDescriptions {
			if strings.Contains(string(content), `descr="`+description+`"`) {
				qrDescriptions[description] = true
			}
		}
	}
	if qrPictureCount != 4 {
		t.Errorf("ditemukan %d objek QR penanda tangan; ingin 4", qrPictureCount)
	}
	for description, found := range qrDescriptions {
		if !found {
			t.Errorf("objek %q tidak ditemukan di XLSX", description)
		}
	}
	heading, err := workbook.GetCellValue(tug9SheetName, "A19")
	if err != nil {
		t.Fatal(err)
	}
	if heading != "Menyetujui, Manager Unit Layanan Banjarmasin" {
		t.Errorf("jabatan penyetuju = %q", heading)
	}
	for cell, expected := range map[string]string{
		"H19": "Pemeriksa, Team Leader Operasi UL Banjarmasin",
		"J19": "Penerima, Petugas Lapangan",
	} {
		value, err := workbook.GetCellValue(tug9SheetName, cell)
		if err != nil {
			t.Fatal(err)
		}
		if value != expected {
			t.Errorf("%s = %q; ingin %q", cell, value, expected)
		}
	}
}

func TestConvertTUG9WorkbookToPDFReportsMissingLibreOffice(t *testing.T) {
	t.Setenv(libreOfficePathEnv, filepath.Join(t.TempDir(), "missing-soffice"))
	_, err := convertTUG9WorkbookToPDF(t.Context(), []byte("xlsx"))
	if err == nil || !strings.Contains(err.Error(), "LibreOffice") {
		t.Fatalf("ingin error eksplisit ketika LibreOffice tidak tersedia; didapat %v", err)
	}
}

func TestRenderTUG9FormRequiresItems(t *testing.T) {
	_, err := RenderTUG9Form(t.Context(), TUG9Form{})
	if err == nil {
		t.Fatal("form TUG-9 tanpa item harus ditolak")
	}
}

func TestRenderTUG9FormUsesLibreOfficeWhenAvailable(t *testing.T) {
	executable := strings.TrimSpace(os.Getenv(libreOfficePathEnv))
	if executable == "" {
		if _, err := exec.LookPath("soffice"); err != nil {
			if _, err := exec.LookPath("libreoffice"); err != nil {
				if _, err := findWindowsLibreOffice(); err != nil {
					t.Skip("LibreOffice tidak terpasang di lingkungan tes")
				}
			}
		}
	}

	qrs := map[string][]byte{}
	for _, stage := range []string{"approval", "warehouse_head", "inspector", "recipient"} {
		qr, err := documentverification.GenerateQRCode("https://verify.example.test/verify/" + stage + "-opaque-token")
		if err != nil {
			t.Fatal(err)
		}
		qrs[stage] = qr
	}
	output, err := RenderTUG9Form(t.Context(), TUG9Form{
		Items: []TUG9Item{{Quantity: 1, Unit: "pcs", Name: "Material", Amount: 1}},
		Approval: TUG9Signer{
			Name:               "Manager",
			Title:              "Manager Unit Layanan Banjarmasin",
			VerificationQRCode: qrs["approval"],
		},
		WarehouseHead: TUG9Signer{
			Name:               "Kepala Gudang",
			VerificationQRCode: qrs["warehouse_head"],
		},
		Inspector: TUG9Signer{
			Name:               "Pemeriksa",
			VerificationQRCode: qrs["inspector"],
		},
		RecipientSign: TUG9Signer{
			Name:               "Penerima",
			VerificationQRCode: qrs["recipient"],
		},
	})
	if err != nil {
		t.Fatalf("render TUG-9 via LibreOffice gagal: %v", err)
	}
	if !bytes.HasPrefix(output, []byte("%PDF-")) {
		t.Fatal("hasil konversi bukan PDF")
	}
	if count := bytes.Count(output, []byte("/Subtype/Image")); count < 4 {
		t.Errorf("PDF hanya memiliki %d objek gambar; ingin setidaknya 4 QR per penanda tangan", count)
	}
}
