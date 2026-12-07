package pdf

import (
	"bytes"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"letsgo-backend-go/internal/documentverification"

	"github.com/xuri/excelize/v2"
)

func TestBuildTUG8WorkbookUsesTUG8SourceTemplate(t *testing.T) {
	form := TUG8Form{
		DocumentNumber:       "002/TUG-8/UPKAL2/PLNND/2026",
		SourceWarehouse:      "Gudang Utama",
		DestinationWarehouse: "Unit Layanan Banjarmasin",
		Work:                 "Perbaikan mesin",
		RequestBasis:         "REQ-001",
		Recipient:            "Budi Santoso",
		Function:             "Pemeliharaan",
		Date:                 "2026-11-10T00:00:00Z",
		Items:                []TUG8Item{{Quantity: 2, Unit: "pcs", Name: "Material", Code: "MAT-001", Amount: 250}},
		Total:                250,
		Approval:             TUG8Signer{Title: "Manager Unit Layanan Banjarmasin"},
	}

	data, err := buildTUG8Workbook(form)
	if err != nil {
		t.Fatalf("gagal membangun workbook TUG-8: %v", err)
	}
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gagal membuka hasil XLSX TUG-8: %v", err)
	}
	defer workbook.Close()

	assertCell := func(cell, expected string) {
		t.Helper()
		value, err := workbook.GetCellValue(tug8SheetName, cell)
		if err != nil {
			t.Fatalf("gagal membaca sel %s: %v", cell, err)
		}
		if value != expected {
			t.Errorf("%s = %q; ingin %q", cell, value, expected)
		}
	}
	assertCell("K1", "TUG-8")
	assertCell("A4", "DAFTAR PENGELUARAN (MUTASI) BARANG-BARANG")
	assertCell("A5", "Nomor : "+form.DocumentNumber)
	assertCell("A7", "Dari Gudang")
	assertCell("I7", "Dikeluarkan Ke")
	assertCell("C7", ": "+form.SourceWarehouse)
	assertCell("K7", ": "+form.DestinationWarehouse)
	assertCell("C8", ": "+form.Work)
	assertCell("K8", ": "+form.RequestBasis)
	assertCell("C9", ": "+form.Recipient)
	assertCell("K9", ": "+form.Function)
	assertCell("D13", "Material")
	assertCell("H13", "MAT-001")
	assertCell("I17", "10 November 2026")
	assertCell("A19", "Menyetujui,")
	assertCell("E19", "Kepala Gudang,")
	assertCell("H19", "Pemeriksa,")
	assertCell("J19", "Penerima,")
	assertCell("E20", "Team Leader Administrasi Logistik")
	assertCell("H20", "Petugas Gudang")
	assertCell("A20", "")
	assertCell("E26", "")

	layout, err := workbook.GetPageLayout(tug8SheetName)
	if err != nil {
		t.Fatalf("gagal membaca tata letak halaman TUG-8: %v", err)
	}
	if layout.FitToHeight == nil || *layout.FitToHeight != 0 ||
		layout.FitToWidth == nil || *layout.FitToWidth != 1 {
		t.Errorf("tata letak cetak TUG-8 tidak sesuai: %+v", layout)
	}

	printTitles, printArea := false, false
	for _, name := range workbook.GetDefinedName() {
		switch name.Name {
		case "_xlnm.Print_Titles":
			printTitles = name.Scope == tug9SheetName && name.RefersTo == "'TUG-9'!$1:$12"
		case "_xlnm.Print_Area":
			printArea = name.Scope == tug9SheetName && name.RefersTo == "'TUG-9'!$A$1:$K$27"
		}
	}
	if !printTitles || !printArea {
		t.Errorf("judul dan area cetak TUG-8 tidak sesuai: titles=%t area=%t", printTitles, printArea)
	}

	template, err := excelize.OpenReader(bytes.NewReader(tug8WorkbookTemplate))
	if err != nil {
		t.Fatalf("gagal membuka template sumber TUG-8: %v", err)
	}
	defer template.Close()
	templatePictures, err := template.GetPictures(tug8SheetName, "A1")
	if err != nil || len(templatePictures) != 1 {
		t.Fatalf("logo pada template TUG-8 tidak ditemukan: pictures=%d err=%v", len(templatePictures), err)
	}
	outputPictures, err := workbook.GetPictures(tug8SheetName, "A1")
	if err != nil || len(outputPictures) != 1 || !bytes.Equal(outputPictures[0].File, templatePictures[0].File) {
		t.Errorf("logo template TUG-8 harus dipertahankan: pictures=%d err=%v", len(outputPictures), err)
	}
	pictureCells, err := workbook.GetPictureCells(tug8SheetName)
	if err != nil {
		t.Fatal(err)
	}
	pictureAnchors := make(map[string]bool, len(pictureCells))
	for _, cell := range pictureCells {
		pictureAnchors[cell] = true
	}
	if len(pictureAnchors) != 2 || !pictureAnchors["A1"] || !pictureAnchors["A126"] {
		t.Errorf("logo sumber harus dipertahankan pada anchor template di luar area cetak: %v", pictureCells)
	}
	if index, err := workbook.GetSheetIndex(tug8SheetName); err != nil || index < 0 {
		t.Errorf("sheet template TUG-8 tidak ditemukan; index=%d err=%v", index, err)
	}
	for _, pair := range [][2]string{
		{"K1", "K1"}, {"A4", "A4"}, {"A5", "A5"}, {"A7", "A7"}, {"I7", "I7"}, {"A10", "A10"},
		{"A19", "A118"}, {"E19", "E118"}, {"H19", "H118"}, {"J19", "J118"},
		{"E20", "E119"}, {"H20", "H119"}, {"A21", "A120"}, {"A26", "A125"},
	} {
		outputCell, templateCell := pair[0], pair[1]
		templateStyle, err := template.GetCellStyle(tug8SheetName, templateCell)
		if err != nil {
			t.Fatalf("gagal membaca style sel %s template sumber: %v", templateCell, err)
		}
		outputStyle, err := workbook.GetCellStyle(tug8SheetName, outputCell)
		if err != nil || outputStyle != templateStyle {
			t.Errorf("style %s berubah dari sel template %s: got=%d want=%d err=%v", outputCell, templateCell, outputStyle, templateStyle, err)
		}
	}
	for _, pair := range [][2]int{{1, 1}, {4, 4}, {5, 5}, {7, 7}, {10, 10}, {19, 118}, {20, 119}, {21, 120}, {26, 125}} {
		outputRow, templateRow := pair[0], pair[1]
		templateHeight, err := template.GetRowHeight(tug8SheetName, templateRow)
		if err != nil {
			t.Fatalf("gagal membaca tinggi baris %d template sumber: %v", templateRow, err)
		}
		outputHeight, err := workbook.GetRowHeight(tug8SheetName, outputRow)
		if err != nil || outputHeight != templateHeight {
			t.Errorf("tinggi baris %d berubah dari baris template %d: got=%v want=%v err=%v", outputRow, templateRow, outputHeight, templateHeight, err)
		}
	}
}

func TestBuildTUG8WorkbookUsesTransactionSignersInTemplateSlots(t *testing.T) {
	data, err := buildTUG8Workbook(TUG8Form{
		DocumentNumber:       "005/TUG-8/UPKAL2/PLNND/2026",
		SourceWarehouse:      "Gudang Asal",
		DestinationWarehouse: "Gudang Tujuan",
		Date:                 "2026-11-16",
		Items:                []TUG8Item{{Quantity: 1, Unit: "pcs", Name: "Material", Amount: 1}},
		Approval:             TUG8Signer{Name: "Manager Tujuan", Title: "Manager Unit"},
		WarehouseHead:        TUG8Signer{Name: " sofyan hartopo ", Title: "Jabatan dari role_title"},
		Inspector:            TUG8Signer{Name: "Pemeriksa Asal", Title: "Team Leader Operasi"},
		RecipientSign:        TUG8Signer{Name: "PIC Gudang Tujuan", Title: "Petugas Gudang Tujuan"},
	})
	if err != nil {
		t.Fatalf("gagal membangun workbook TUG-8: %v", err)
	}
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gagal membuka hasil XLSX TUG-8: %v", err)
	}
	defer workbook.Close()

	for cell, want := range map[string]string{
		"A26": "Manager Tujuan",
		"E26": "sofyan hartopo",
		"H26": "Pemeriksa Asal",
		"J26": "PIC Gudang Tujuan",
		"A20": "Manager Unit",
		"E20": "Team Leader Administrasi Logistik",
		"H20": "Team Leader Operasi",
		"J20": "Petugas Gudang Tujuan",
	} {
		got, err := workbook.GetCellValue(tug8SheetName, cell)
		if err != nil {
			t.Fatalf("gagal membaca nama penanda tangan di %s: %v", cell, err)
		}
		if got != want {
			t.Errorf("%s = %q; ingin %q", cell, got, want)
		}
	}
	if height, err := workbook.GetRowHeight(tug8SheetName, 20); err != nil || height < 42 {
		t.Errorf("baris jabatan harus cukup tinggi untuk teks di atas barcode: height=%v err=%v", height, err)
	}
}

func TestBuildTUG8WorkbookEmbedsOneVerificationQRCodePerSigner(t *testing.T) {
	makeQR := func(stage string) []byte {
		t.Helper()
		qr, err := documentverification.GenerateQRCode("https://verify.example.test/verify/" + stage + "-opaque-token")
		if err != nil {
			t.Fatal(err)
		}
		return qr
	}
	qrs := map[string][]byte{
		"approval":       makeQR("approval"),
		"warehouse_head": makeQR("warehouse_head"),
		"inspector":      makeQR("inspector"),
		"recipient":      makeQR("recipient"),
	}
	data, err := buildTUG8Workbook(TUG8Form{
		DocumentNumber:       "004/TUG-8/UPKAL2/PLNND/2026",
		SourceWarehouse:      "Gudang Utama",
		DestinationWarehouse: "Gudang Tujuan",
		Date:                 "2026-11-10",
		Items:                []TUG8Item{{Quantity: 1, Unit: "pcs", Name: "Material", Amount: 1}},
		Approval:             TUG8Signer{Name: "Manager", VerificationQRCode: qrs["approval"]},
		WarehouseHead:        TUG8Signer{Name: "Kepala Gudang", VerificationQRCode: qrs["warehouse_head"]},
		Inspector:            TUG8Signer{Name: "Pemeriksa", VerificationQRCode: qrs["inspector"]},
		RecipientSign:        TUG8Signer{Name: "Penerima", VerificationQRCode: qrs["recipient"]},
	})
	if err != nil {
		t.Fatalf("gagal membangun workbook TUG-8: %v", err)
	}
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gagal membuka hasil XLSX TUG-8: %v", err)
	}
	defer workbook.Close()

	cells, err := workbook.GetPictureCells(tug8SheetName)
	if err != nil {
		t.Fatalf("gagal membaca gambar QR TUG-8: %v", err)
	}
	expected := map[string][]byte{
		"B23": qrs["approval"],
		"F23": qrs["warehouse_head"],
		"H23": qrs["inspector"],
		"K23": qrs["recipient"],
	}
	for cell, expectedQR := range expected {
		pictures, err := workbook.GetPictures(tug8SheetName, cell)
		if err != nil {
			t.Fatalf("gagal membaca QR pada sel %s: %v", cell, err)
		}
		found := false
		for _, picture := range pictures {
			if bytes.Equal(picture.File, expectedQR) {
				found = true
			}
		}
		if !found {
			t.Errorf("QR penanda tangan tidak ditemukan di sel %s; anchor gambar: %v", cell, cells)
		}
	}
}

func TestBuildTUG8WorkbookDoesNotShrinkMaximumItemsToOnePage(t *testing.T) {
	data, err := buildTUG8Workbook(TUG8Form{
		DocumentNumber:       "003/TUG-8/UPKAL2/PLNND/2026",
		SourceWarehouse:      "Gudang Utama",
		DestinationWarehouse: "Gudang Tujuan",
		Date:                 "2026-11-10",
		Items:                make([]TUG8Item, tug9MaxItems),
	})
	if err != nil {
		t.Fatalf("gagal membangun workbook TUG-8 maksimum: %v", err)
	}
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gagal membuka hasil XLSX TUG-8: %v", err)
	}
	defer workbook.Close()

	layout, err := workbook.GetPageLayout(tug8SheetName)
	if err != nil {
		t.Fatalf("gagal membaca tata letak halaman TUG-8: %v", err)
	}
	if layout.FitToHeight == nil || *layout.FitToHeight != 0 {
		t.Errorf("100 item tidak boleh diperkecil paksa ke satu halaman: %+v", layout)
	}
}

func TestBuildTUG8WorkbookRejectsInvalidDate(t *testing.T) {
	_, err := buildTUG8Workbook(TUG8Form{
		DocumentNumber:       "002/TUG-8/UPKAL2/PLNND/2026",
		SourceWarehouse:      "Gudang Utama",
		DestinationWarehouse: "Gudang Tujuan",
		Date:                 "10-11-2026",
		Items:                []TUG8Item{{Name: "Material"}},
	})
	if err == nil || !strings.Contains(err.Error(), "tanggal transaksi TUG-8") {
		t.Fatalf("tanggal TUG-8 tidak valid harus menghasilkan error yang jelas, didapat %v", err)
	}
}

func TestFormatTUG8DateAcceptsDateAndRFC3339Timestamp(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "2026-11-16", want: "16 November 2026"},
		{input: "2026-11-16T00:00:00Z", want: "16 November 2026"},
		{input: "2026-11-16T00:00:00+08:00", want: "16 November 2026"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := formatTUG8Date(tt.input)
			if err != nil {
				t.Fatalf("formatTUG8Date(%q): %v", tt.input, err)
			}
			if got != tt.want {
				t.Errorf("formatTUG8Date(%q) = %q; want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestRenderTUG8FormConvertsTheDerivedXLSXToPDF(t *testing.T) {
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

	makeQR := func(stage string) []byte {
		t.Helper()
		qr, err := documentverification.GenerateQRCode("https://verify.example.test/verify/" + stage + "-opaque-token")
		if err != nil {
			t.Fatal(err)
		}
		return qr
	}
	output, err := RenderTUG8Form(t.Context(), TUG8Form{
		DocumentNumber:       "002/TUG-8/UPKAL2/PLNND/2026",
		SourceWarehouse:      "Gudang Utama",
		DestinationWarehouse: "Unit Layanan Banjarmasin",
		Date:                 "2026-11-10",
		Items:                []TUG8Item{{Quantity: 1, Unit: "pcs", Name: "Material", Amount: 1}},
		Approval:             TUG8Signer{Name: "Manager", VerificationQRCode: makeQR("approval")},
		WarehouseHead:        TUG8Signer{Name: "Kepala Gudang", VerificationQRCode: makeQR("warehouse_head")},
		Inspector:            TUG8Signer{Name: "Pemeriksa", VerificationQRCode: makeQR("inspector")},
		RecipientSign:        TUG8Signer{Name: "Penerima", VerificationQRCode: makeQR("recipient")},
	})
	if err != nil {
		t.Fatalf("gagal mengonversi XLSX TUG-8 menjadi PDF: %v", err)
	}
	if !bytes.HasPrefix(output, []byte("%PDF-")) {
		t.Fatal("hasil konversi TUG-8 bukan PDF")
	}
	if pages := regexp.MustCompile(`/Type\s*/Page\b`).FindAll(output, -1); len(pages) < 1 {
		t.Error("PDF TUG-8 dari template tidak memiliki halaman")
	}
	if images := regexp.MustCompile(`/Subtype\s*/Image\b`).FindAll(output, -1); len(images) < 5 {
		t.Errorf("PDF TUG-8 harus menyertakan logo template dan 4 QR penanda tangan; didapat %d gambar", len(images))
	}
}
