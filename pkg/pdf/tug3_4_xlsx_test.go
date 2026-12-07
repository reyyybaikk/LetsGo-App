package pdf

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"regexp"
	"testing"

	"letsgo-backend-go/internal/documentverification"

	"github.com/xuri/excelize/v2"
)

func TestBuildTUG3Workbook(t *testing.T) {
	form := TUG3Form{
		DocumentNumber:    "Nomor : 001/TUG-3/UPKAL2/PLNND/2026",
		Warehouse:         "Gudang Barabai",
		Function:          "DISTRIBUSI",
		Work:              "Pemeliharaan Jaringan Distribusi",
		Date:              "18 November 2026",
		Vendor:            "PT. KARYA LISTRIK NUSANTARA",
		Contract:          "SPK-001/PLN/2026 Tgl. 01 November 2026",
		InspectorName:     "Norman",
		WarehouseHeadName: "Sofyan Hartopo",
		ManagerTitle:      "Team Leader Logistik",
		ManagerName:       "Sofyan Hartopo",
		Items: []TUG3Item{
			{
				Name:      "Kabel TIC 2x10 mm",
				Code:      "MTR-001",
				Unit:      "MTR",
				Quantity:  100,
				UnitPrice: 15000,
				Total:     1500000,
				Remark:    "Kondisi Baru",
			},
			{
				Name:      "Isolator Tarik 20 kV",
				Code:      "ISO-002",
				Unit:      "SET",
				Quantity:  10,
				UnitPrice: 250000,
				Total:     2500000,
				Remark:    "Lengkap",
			},
		},
	}

	data, err := buildTUG3Workbook(form)
	if err != nil {
		t.Fatalf("buildTUG3Workbook gagal: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("hasil XLSX TUG-3 kosong")
	}
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gagal membuka hasil TUG-3: %v", err)
	}
	defer workbook.Close()
	for cell, want := range map[string]string{
		"D25": "Sofyan Hartopo",
		"G25": "Norman",
	} {
		got, err := workbook.GetCellValue("TUG-3", cell)
		if err != nil {
			t.Fatalf("gagal membaca %s: %v", cell, err)
		}
		if got != want {
			t.Errorf("%s = %q; ingin %q", cell, got, want)
		}
	}
}

func TestBuildTUG4Workbook(t *testing.T) {
	form := TUG4Form{
		DocumentNumber: "Nomor : 001/TUG-4/UPKAL2/PLNND/2026",
		Warehouse:      "Gudang Barabai",
		DayDateText:    "Pada hari ini Rabu tanggal 18 November 2026, pemeriksa terdiri dari :",
		NarrationText:  "Telah mengadakan pemeriksaan atas barang-barang/spare parts milik PT PLN Services Kalimantan 2 yang diterima dari : PT. KARYA LISTRIK NUSANTARA.",
		Committee: []TUG4CommitteeMember{
			{Role: "Anggota1", Name: "Norman", Position: "Admin Logistik / PIC Gudang"},
			{Role: "Anggota2", Name: "Ahmad", Position: "Petugas Gudang"},
			{Role: "Anggota3", Name: "Budi", Position: "Teknisi Distribusi"},
			{Role: "Anggota4", Name: "Siti", Position: "Petugas Administrasi"},
			{Role: "Anggota5", Name: "Maolana", Position: "Operator"},
		},
		Items: []TUG4Item{
			{
				Name:     "Kabel TIC 2x10 mm",
				Code:     "MTR-001",
				Unit:     "MTR",
				Quantity: 100,
				Remark:   "Sesuai Spesifikasi",
			},
		},
		ApprovalName:  "Sofyan Hartopo",
		ApprovalTitle: "Team Leader Logistik",
	}

	data, err := buildTUG4Workbook(form)
	if err != nil {
		t.Fatalf("buildTUG4Workbook gagal: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("hasil XLSX TUG-4 kosong")
	}
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gagal membuka hasil TUG-4: %v", err)
	}
	defer workbook.Close()
	for cell, want := range map[string]string{
		"B16": "Norman",
		"B15": "Ahmad",
		"B14": "Budi",
		"B13": "Siti",
		"B12": "Maolana",
		"E33": "Sofyan Hartopo",
	} {
		got, err := workbook.GetCellValue("TUG-4", cell)
		if err != nil {
			t.Fatalf("gagal membaca %s: %v", cell, err)
		}
		if got != want {
			t.Errorf("%s = %q; ingin %q", cell, got, want)
		}
	}
}

func TestTUG34WorkbooksEmbedOneVerificationQRCodePerDigitalSigner(t *testing.T) {
	stages := []struct {
		stage string
		label string
	}{
		{stage: "warehouse_head", label: "Kepala Gudang"},
		{stage: "inspector", label: "Pemeriksa"},
		{stage: "recipient", label: "Penerima"},
		{stage: "approval", label: "Manager"},
	}
	signers := make([]TUG34DigitalSigner, 0, len(stages))
	for _, stage := range stages {
		qr, err := documentverification.GenerateQRCode("https://verify.example.test/verify/" + stage.stage + "-token")
		if err != nil {
			t.Fatalf("GenerateQRCode(%q): %v", stage.stage, err)
		}
		signers = append(signers, TUG34DigitalSigner{
			Stage:              stage.stage,
			StageLabel:         stage.label,
			Name:               stage.label + " Name",
			Title:              stage.label + " Title",
			SignedAt:           "24 Nov 2026 10:00 WIB",
			VerificationQRCode: qr,
		})
	}

	t.Run("TUG-3", func(t *testing.T) {
		tug3Signers := []TUG34DigitalSigner{signers[0], signers[1], signers[3]}
		data, err := buildTUG3Workbook(TUG3Form{
			DocumentNumber: "TUG3-001",
			Items:          []TUG3Item{{Name: "Material", Quantity: 1}},
			DigitalSigners: signers,
		})
		if err != nil {
			t.Fatalf("buildTUG3Workbook(): %v", err)
		}
		assertTUG34SignerQRs(t, data, tug3SheetName, []string{"D20", "H20", "C20"}, tug3Signers)
		assertTUG34SignerQRsPresent(t, data, tug3SheetName, tug3Signers)
		assertTUG34SignerQRsAbsent(t, data, tug3SheetName, []TUG34DigitalSigner{signers[2]})
	})

	t.Run("TUG-4", func(t *testing.T) {
		tug4Signers := make([]TUG34DigitalSigner, 0, 6)
		for _, stage := range []struct {
			stage string
			label string
		}{
			{stage: "approval", label: "Manager"},
			{stage: "warehouse_head", label: "TL Logistik - Sofyan Hartopo"},
			{stage: "committee_member_1", label: "Anggota 1"},
			{stage: "committee_member_3", label: "Anggota 3"},
			{stage: "committee_member_4", label: "Anggota 4"},
			{stage: "committee_member_5", label: "Anggota 5"},
		} {
			qr, err := documentverification.GenerateQRCode("https://verify.example.test/verify/" + stage.stage + "-token")
			if err != nil {
				t.Fatalf("GenerateQRCode(%s): %v", stage.stage, err)
			}
			tug4Signers = append(tug4Signers, TUG34DigitalSigner{
				Stage:              stage.stage,
				StageLabel:         stage.label,
				Name:               stage.label,
				Title:              "Anggota",
				VerificationQRCode: qr,
			})
		}
		data, err := buildTUG4Workbook(TUG4Form{
			DocumentNumber: "TUG4-001",
			Items:          []TUG4Item{{Name: "Material", Quantity: 1}},
			DigitalSigners: tug4Signers,
		})
		if err != nil {
			t.Fatalf("buildTUG4Workbook(): %v", err)
		}
		assertTUG34SignerQRs(t, data, tug4SheetName, []string{"H12", "H13", "H14", "H15", "H16", "H17"}, tug4Signers)
		assertTUG34SignerQRsPresent(t, data, tug4SheetName, tug4Signers)
		workbook, err := excelize.OpenReader(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("OpenReader(): %v", err)
		}
		defer workbook.Close()
		for cell, want := range map[string]string{
			"A12": "1", "B12": "Manager", "D12": "Manager",
			"A13": "2", "B13": "TL Logistik - Sofyan Hartopo", "D13": "TL Logistik",
			"A14": "3", "B14": "Anggota 1",
			"A17": "6", "B17": "Anggota 5",
		} {
			got, err := workbook.GetCellValue(tug4SheetName, cell)
			if err != nil {
				t.Fatalf("GetCellValue(%s): %v", cell, err)
			}
			if got != want {
				t.Errorf("%s = %q; want %q", cell, got, want)
			}
		}
		oldApprovalName, err := workbook.GetCellValue(tug4SheetName, "E33")
		if err != nil {
			t.Fatalf("GetCellValue(E33): %v", err)
		}
		if oldApprovalName != "" {
			t.Errorf("old manager approval block still appears in E33: %q", oldApprovalName)
		}
		assertDefinedName(t, workbook, "_xlnm.Print_Area", tug4SheetName, "'TUG-4'!$A$1:$J$24")
	})
}

func TestTUG4WorkbookAcceptsFiveDigitalSigners(t *testing.T) {
	stages := []struct {
		stage string
		label string
	}{
		{stage: "warehouse_head", label: "Kepala Gudang / Anggota 2"},
		{stage: "committee_member_1", label: "Anggota 1"},
		{stage: "committee_member_3", label: "Anggota 3"},
		{stage: "committee_member_4", label: "Anggota 4"},
		{stage: "committee_member_5", label: "Anggota 5"},
	}
	signers := make([]TUG34DigitalSigner, 0, len(stages))
	for _, stage := range stages {
		qr, err := documentverification.GenerateQRCode("https://verify.example.test/verify/" + stage.stage + "-token")
		if err != nil {
			t.Fatalf("GenerateQRCode(%q): %v", stage.stage, err)
		}
		signers = append(signers, TUG34DigitalSigner{
			Stage: stage.stage, StageLabel: stage.label, Name: stage.label + " Name", Title: stage.label + " Title",
			SignedAt: "24 Nov 2026 10:00 WIB", VerificationQRCode: qr,
		})
	}

	data, err := buildTUG4Workbook(TUG4Form{
		DocumentNumber: "TUG4-001",
		Items:          []TUG4Item{{Name: "Material", Quantity: 1}},
		DigitalSigners: signers,
	})
	if err != nil {
		t.Fatalf("buildTUG4Workbook(): %v", err)
	}
	assertTUG34SignerQRs(t, data, tug4SheetName, []string{"H12", "H13", "H14", "H15", "H16"}, signers)
}

func assertTUG34SignerQRsPresent(t *testing.T, data []byte, sheet string, signers []TUG34DigitalSigner) {
	t.Helper()
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("OpenReader(): %v", err)
	}
	defer workbook.Close()
	cells, err := workbook.GetPictureCells(sheet)
	if err != nil {
		t.Fatalf("GetPictureCells(): %v", err)
	}
	found := 0
	for _, signer := range signers {
		for _, cell := range cells {
			pictures, err := workbook.GetPictures(sheet, cell)
			if err != nil {
				t.Fatalf("GetPictures(%s): %v", cell, err)
			}
			for _, picture := range pictures {
				if bytes.Equal(picture.File, signer.VerificationQRCode) {
					found++
					break
				}
			}
		}
	}
	if found != len(signers) {
		t.Fatalf("jumlah QR tanda tangan yang tertanam = %d; ingin %d (anchors=%v)", found, len(signers), cells)
	}
}

func TestTUG34WorkbooksFitTemplatePage(t *testing.T) {
	qr, err := documentverification.GenerateQRCode("https://verify.example.test/verify/document-token")
	if err != nil {
		t.Fatalf("GenerateQRCode(): %v", err)
	}

	t.Run("TUG-3", func(t *testing.T) {
		data, err := buildTUG3Workbook(TUG3Form{
			Items: []TUG3Item{{Name: "Material", Quantity: 1}},
		})
		if err != nil {
			t.Fatalf("buildTUG3Workbook(): %v", err)
		}
		assertDocumentQRCodeAbsent(t, data, tug3SheetName, qr)
		assertTUG3PrintLayout(t, data)
		assertNoManualTUG3RowBreaks(t, data)
	})

	t.Run("TUG-4", func(t *testing.T) {
		data, err := buildTUG4Workbook(TUG4Form{
			Items:              []TUG4Item{{Name: "Material", Quantity: 1}},
			VerificationQRCode: qr,
		})
		if err != nil {
			t.Fatalf("buildTUG4Workbook(): %v", err)
		}
		assertDocumentQRCode(t, data, tug4SheetName, "H1", qr)
		assertTUG4PrintLayout(t, data)
	})
}

func TestRenderTUG3FormIncludesOnlyThreeSignerQRCodes(t *testing.T) {
	if _, err := findWindowsLibreOffice(); err != nil {
		t.Skip("LibreOffice tidak terpasang di lingkungan tes")
	}
	form := TUG3Form{
		Items: []TUG3Item{{Name: "Material", Quantity: 1}},
	}
	withoutQRCode, err := RenderTUG3Form(context.Background(), form)
	if err != nil {
		t.Fatalf("RenderTUG3Form() tanpa QR: %v", err)
	}
	for _, signer := range []struct {
		stage string
		name  string
	}{
		{stage: "warehouse_head", name: "Kepala Gudang"},
		{stage: "inspector", name: "Pemeriksa"},
		{stage: "recipient", name: "Penerima"},
		{stage: "approval", name: "Manager"},
	} {
		signerQR, err := documentverification.GenerateQRCode("https://verify.example.test/verify/" + signer.stage + "-token")
		if err != nil {
			t.Fatalf("GenerateQRCode(%s): %v", signer.stage, err)
		}
		form.DigitalSigners = append(form.DigitalSigners, TUG34DigitalSigner{
			Stage: signer.stage, StageLabel: signer.name, Name: signer.name, VerificationQRCode: signerQR,
		})
	}
	withQRCode, err := RenderTUG3Form(context.Background(), form)
	if err != nil {
		t.Fatalf("RenderTUG3Form() dengan QR: %v", err)
	}
	withImages := bytes.Count(withQRCode, []byte("/Subtype/Image"))
	withoutImages := bytes.Count(withoutQRCode, []byte("/Subtype/Image"))
	pages := regexp.MustCompile(`/Type/Page\b`).FindAll(withQRCode, -1)
	if got := withImages - withoutImages; got != 3 {
		t.Fatalf("PDF TUG-3 seharusnya hanya menambahkan tiga QR tanda tangan, tanpa QR dokumen atau penerima: added images=%d, pages=%d, sizes=%d/%d",
			got, len(pages), len(withQRCode), len(withoutQRCode))
	}
	if len(pages) != 1 {
		t.Fatalf("PDF TUG-3 satu item seharusnya satu halaman setelah pemadatan template; didapat %d", len(pages))
	}
}

func assertDocumentQRCodeAbsent(t *testing.T, data []byte, sheet string, unwanted []byte) {
	t.Helper()
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("OpenReader(): %v", err)
	}
	defer workbook.Close()
	cells, err := workbook.GetPictureCells(sheet)
	if err != nil {
		t.Fatalf("GetPictureCells(): %v", err)
	}
	for _, cell := range cells {
		pictures, err := workbook.GetPictures(sheet, cell)
		if err != nil {
			t.Fatalf("GetPictures(%s): %v", cell, err)
		}
		for _, picture := range pictures {
			if bytes.Equal(picture.File, unwanted) {
				t.Fatalf("QR verifikasi dokumen TUG-3 tidak boleh ditambahkan pada %s!%s", sheet, cell)
			}
		}
	}
}

func assertTUG34SignerQRsAbsent(t *testing.T, data []byte, sheet string, signers []TUG34DigitalSigner) {
	t.Helper()
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("OpenReader(): %v", err)
	}
	defer workbook.Close()
	cells, err := workbook.GetPictureCells(sheet)
	if err != nil {
		t.Fatalf("GetPictureCells(): %v", err)
	}
	for _, signer := range signers {
		for _, cell := range cells {
			pictures, err := workbook.GetPictures(sheet, cell)
			if err != nil {
				t.Fatalf("GetPictures(%s): %v", cell, err)
			}
			for _, picture := range pictures {
				if bytes.Equal(picture.File, signer.VerificationQRCode) {
					t.Fatalf("QR tanda tangan %s tidak boleh ditambahkan pada %s!%s", signer.StageLabel, sheet, cell)
				}
			}
		}
	}
}

func assertDocumentQRCode(t *testing.T, data []byte, sheet, cell string, expected []byte) {
	t.Helper()
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("OpenReader(): %v", err)
	}
	defer workbook.Close()
	pictures, err := workbook.GetPictures(sheet, cell)
	if err != nil {
		t.Fatalf("GetPictures(%s!%s): %v", sheet, cell, err)
	}
	for _, picture := range pictures {
		if bytes.Equal(picture.File, expected) {
			return
		}
	}
	t.Fatalf("QR verifikasi dokumen tidak ditemukan pada %s!%s", sheet, cell)
}

func assertTUG3PrintLayout(t *testing.T, data []byte) {
	t.Helper()
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("OpenReader(): %v", err)
	}
	defer workbook.Close()
	layout, err := workbook.GetPageLayout(tug3SheetName)
	if err != nil {
		t.Fatalf("GetPageLayout(): %v", err)
	}
	if layout.Orientation == nil || *layout.Orientation != "landscape" ||
		layout.FitToWidth == nil || *layout.FitToWidth != 1 ||
		layout.FitToHeight == nil || *layout.FitToHeight != 0 {
		t.Fatalf("tata letak cetak TUG-3 tidak sesuai template: %+v", layout)
	}
	assertDefinedName(t, workbook, "_xlnm.Print_Titles", tug3SheetName, "'TUG-3'!$1:$12")
	assertDefinedName(t, workbook, "_xlnm.Print_Area", tug3SheetName, "'TUG-3'!$A$1:$I$25")
}

func assertTUG4PrintLayout(t *testing.T, data []byte) {
	t.Helper()
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("OpenReader(): %v", err)
	}
	defer workbook.Close()
	layout, err := workbook.GetPageLayout(tug4SheetName)
	if err != nil {
		t.Fatalf("GetPageLayout(): %v", err)
	}
	if layout.Orientation == nil || *layout.Orientation != "portrait" ||
		layout.FitToWidth == nil || *layout.FitToWidth != 1 ||
		layout.FitToHeight == nil || *layout.FitToHeight != 0 {
		t.Fatalf("tata letak cetak TUG-4 tidak sesuai template: %+v", layout)
	}
	assertDefinedName(t, workbook, "_xlnm.Print_Titles", tug4SheetName, "'TUG-4'!$1:$23")
	assertDefinedName(t, workbook, "_xlnm.Print_Area", tug4SheetName, "'TUG-4'!$A$1:$J$34")
}

func assertDefinedName(t *testing.T, workbook *excelize.File, name, scope, refersTo string) {
	t.Helper()
	for _, definedName := range workbook.GetDefinedName() {
		if definedName.Name == name && definedName.Scope == scope {
			if definedName.RefersTo != refersTo {
				t.Fatalf("%s refers to %q; want %q", name, definedName.RefersTo, refersTo)
			}
			return
		}
	}
	t.Fatalf("defined name %s untuk %s tidak ditemukan", name, scope)
}

func assertNoManualTUG3RowBreaks(t *testing.T, data []byte) {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("zip.NewReader(): %v", err)
	}
	for _, file := range archive.File {
		if file.Name != "xl/worksheets/sheet1.xml" {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			t.Fatalf("Open worksheet XML: %v", err)
		}
		var sheet struct {
			RowBreaks *struct {
				Breaks []struct {
					ID int `xml:"id,attr"`
				} `xml:"brk"`
			} `xml:"rowBreaks"`
			ColBreaks *struct {
				Breaks []struct {
					ID int `xml:"id,attr"`
				} `xml:"brk"`
			} `xml:"colBreaks"`
		}
		decodeErr := xml.NewDecoder(reader).Decode(&sheet)
		closeErr := reader.Close()
		if decodeErr != nil {
			t.Fatalf("decode worksheet XML: %v", decodeErr)
		}
		if closeErr != nil && closeErr != io.EOF {
			t.Fatalf("close worksheet XML: %v", closeErr)
		}
		if sheet.RowBreaks != nil && len(sheet.RowBreaks.Breaks) > 0 {
			t.Fatalf("pemisah halaman baris template TUG-3 masih ada: %+v", sheet.RowBreaks.Breaks)
		}
		if sheet.ColBreaks != nil && len(sheet.ColBreaks.Breaks) > 0 {
			t.Fatalf("pemisah halaman kolom template TUG-3 masih ada: %+v", sheet.ColBreaks.Breaks)
		}
		return
	}
	t.Fatal("worksheet XML TUG-3 tidak ditemukan")
}

func assertTUG34SignerQRs(t *testing.T, data []byte, sheet string, cells []string, signers []TUG34DigitalSigner) {
	t.Helper()
	workbook, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("OpenReader(): %v", err)
	}
	defer workbook.Close()
	anchorCells, err := workbook.GetPictureCells(sheet)
	if err != nil {
		t.Fatalf("GetPictureCells(): %v", err)
	}

	for index, cell := range cells {
		pictures, err := workbook.GetPictures(sheet, cell)
		if err != nil {
			t.Fatalf("GetPictures(%s): %v", cell, err)
		}
		found := false
		for _, picture := range pictures {
			if bytes.Equal(picture.File, signers[index].VerificationQRCode) {
				found = true
			}
		}
		if !found {
			t.Errorf("QR penanda tangan %s tidak ditemukan di %s!%s; anchors=%v", signers[index].StageLabel, sheet, cell, anchorCells)
		}
	}
}
