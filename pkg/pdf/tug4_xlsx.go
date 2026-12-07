package pdf

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"strings"

	"github.com/xuri/excelize/v2"
)

//go:embed "Tamplate TUG/Template TUG-4.xlsx"
var tug4WorkbookTemplate []byte

const (
	tug4SheetName    = "TUG-4"
	tug4FirstItemRow = 24
	tug4LastItemRow  = 124
	tug4MaxItems     = 100
)

type TUG4CommitteeMember struct {
	Role     string // "Anggota1", "Anggota2", "Anggota3", "Anggota4", "Anggota5"
	Name     string
	Position string
	SignPath string
}

type TUG4Item struct {
	Name     string
	Code     string
	Unit     string
	Quantity float64
	Remark   string
}

type TUG4Form struct {
	DocumentNumber     string
	Warehouse          string
	DayDateText        string // e.g. "Pada hari ini Rabu tanggal 18 November 2026, pemeriksa terdiri dari :"
	NarrationText      string // Narasi berita acara pemeriksaan
	Committee          []TUG4CommitteeMember
	Items              []TUG4Item
	ApprovalName       string
	ApprovalTitle      string
	ApprovalSign       string
	VerificationQRCode []byte
	DigitalSigners     []TUG34DigitalSigner
}

func buildTUG4Workbook(form TUG4Form) ([]byte, error) {
	if len(form.Items) == 0 || len(form.Items) > tug4MaxItems {
		return nil, fmt.Errorf("jumlah item TUG-4 harus antara 1 dan %d", tug4MaxItems)
	}

	workbook, err := excelize.OpenReader(bytes.NewReader(tug4WorkbookTemplate))
	if err != nil {
		return nil, fmt.Errorf("gagal membuka template XLSX TUG-4: %w", err)
	}
	defer workbook.Close()

	// Header Values
	_ = workbook.SetCellValue(tug4SheetName, "A7", form.DocumentNumber)
	_ = workbook.SetCellValue(tug4SheetName, "H4", form.Warehouse)
	if form.DayDateText != "" {
		_ = workbook.SetCellValue(tug4SheetName, "A9", form.DayDateText)
	}
	if form.NarrationText != "" {
		_ = workbook.SetCellValue(tug4SheetName, "A18", form.NarrationText)
	}
	if form.ApprovalName != "" {
		_ = workbook.SetCellValue(tug4SheetName, "E133", form.ApprovalName)
	}
	if form.ApprovalTitle != "" {
		_ = workbook.SetCellValue(tug4SheetName, "E127", form.ApprovalTitle)
	}

	// Committee mapping
	for _, m := range form.Committee {
		switch m.Role {
		case "Anggota5":
			_ = workbook.SetCellValue(tug4SheetName, "B12", m.Name)
			_ = workbook.SetCellValue(tug4SheetName, "D12", m.Position)
		case "Anggota4":
			_ = workbook.SetCellValue(tug4SheetName, "B13", m.Name)
			_ = workbook.SetCellValue(tug4SheetName, "D13", m.Position)
		case "Anggota3":
			_ = workbook.SetCellValue(tug4SheetName, "B14", m.Name)
			_ = workbook.SetCellValue(tug4SheetName, "D14", m.Position)
		case "Anggota2":
			_ = workbook.SetCellValue(tug4SheetName, "B15", m.Name)
			_ = workbook.SetCellValue(tug4SheetName, "D15", m.Position)
		case "Anggota1":
			_ = workbook.SetCellValue(tug4SheetName, "B16", m.Name)
			_ = workbook.SetCellValue(tug4SheetName, "D16", m.Position)
		}
	}

	hasCommitteeSigners := false
	for _, signer := range form.DigitalSigners {
		if strings.HasPrefix(signer.Stage, "committee_member_") {
			hasCommitteeSigners = true
			break
		}
	}
	if hasCommitteeSigners {
		for row := 126; row <= 133; row++ {
			if err := workbook.SetCellStr(tug4SheetName, fmt.Sprintf("E%d", row), ""); err != nil {
				return nil, fmt.Errorf("gagal menghapus blok approval TUG-4 lama: %w", err)
			}
		}
	}

	// Populate Items
	for i, item := range form.Items {
		row := tug4FirstItemRow + i
		_ = workbook.SetCellValue(tug4SheetName, fmt.Sprintf("A%d", row), i+1)
		_ = workbook.SetCellValue(tug4SheetName, fmt.Sprintf("B%d", row), item.Name)
		_ = workbook.SetCellValue(tug4SheetName, fmt.Sprintf("E%d", row), item.Code)
		_ = workbook.SetCellValue(tug4SheetName, fmt.Sprintf("F%d", row), item.Quantity)
		_ = workbook.SetCellValue(tug4SheetName, fmt.Sprintf("H%d", row), item.Remark)
	}

	// Remove unpopulated item rows from bottom up
	for row := tug4LastItemRow; row >= tug4FirstItemRow+len(form.Items); row-- {
		_ = workbook.RemoveRow(tug4SheetName, row)
	}

	removedRows := tug4LastItemRow - (tug4FirstItemRow + len(form.Items)) + 1
	digitalSignatureStartRow := tug4LastItemRow + 14 - removedRows
	if hasCommitteeSigners {
		if err := addTUG4OrderedSignerRows(workbook, form.DigitalSigners); err != nil {
			return nil, err
		}
	} else if err := addTUG34DigitalSignaturePanel(
		workbook,
		tug4SheetName,
		digitalSignatureStartRow,
		"J",
		[][2]string{{"A", "C"}, {"D", "E"}, {"F", "G"}, {"H", "J"}},
		form.DigitalSigners,
	); err != nil {
		return nil, err
	}
	if err := addTUG34DocumentQRCode(workbook, tug4SheetName, "H1", form.VerificationQRCode, 36); err != nil {
		return nil, err
	}

	fitToPage := true
	fitWidth, fitHeight, paperSize := 1, 0, 9
	orientation := "portrait"
	if err := workbook.SetSheetProps(tug4SheetName, &excelize.SheetPropsOptions{FitToPage: &fitToPage}); err != nil {
		return nil, fmt.Errorf("gagal mengatur skala halaman TUG-4: %w", err)
	}
	if err := workbook.SetPageLayout(tug4SheetName, &excelize.PageLayoutOptions{
		Size:        &paperSize,
		Orientation: &orientation,
		FitToWidth:  &fitWidth,
		FitToHeight: &fitHeight,
	}); err != nil {
		return nil, fmt.Errorf("gagal mengatur tata letak halaman TUG-4: %w", err)
	}
	if err := workbook.SetDefinedName(&excelize.DefinedName{
		Name:     "_xlnm.Print_Titles",
		RefersTo: "'TUG-4'!$1:$23",
		Scope:    tug4SheetName,
	}); err != nil {
		return nil, fmt.Errorf("gagal mengatur judul berulang TUG-4: %w", err)
	}
	lastPrintRow := tug4LastItemRow + 10 - removedRows
	if hasCommitteeSigners {
		lastPrintRow = tug4FirstItemRow + len(form.Items) - 1
		if lastPrintRow < 17 {
			lastPrintRow = 17
		}
	} else if len(form.DigitalSigners) > 0 {
		panelCount := (len(form.DigitalSigners) + 3) / 4
		lastPrintRow = digitalSignatureStartRow + panelCount*7 - 2
	}
	if err := workbook.SetDefinedName(&excelize.DefinedName{
		Name:     "_xlnm.Print_Area",
		RefersTo: fmt.Sprintf("'TUG-4'!$A$1:$J$%d", lastPrintRow),
		Scope:    tug4SheetName,
	}); err != nil {
		return nil, fmt.Errorf("gagal mengatur area cetak TUG-4: %w", err)
	}

	var buf bytes.Buffer
	if err := workbook.Write(&buf); err != nil {
		return nil, fmt.Errorf("gagal menyimpan workbook TUG-4: %w", err)
	}
	return buf.Bytes(), nil
}

func addTUG4OrderedSignerRows(workbook *excelize.File, signers []TUG34DigitalSigner) error {
	stageOrder := []string{
		"approval",
		"warehouse_head",
		"committee_member_1",
		"committee_member_3",
		"committee_member_4",
		"committee_member_5",
	}
	byStage := make(map[string]TUG34DigitalSigner, len(signers))
	for _, signer := range signers {
		byStage[signer.Stage] = signer
	}

	ordered := make([]TUG34DigitalSigner, 0, len(stageOrder))
	seenNames := make(map[string]bool, len(stageOrder))
	for _, stage := range stageOrder {
		signer, exists := byStage[stage]
		if !exists {
			continue
		}
		name := strings.TrimSpace(signer.Name)
		if name == "" || len(signer.VerificationQRCode) == 0 {
			return fmt.Errorf("nama atau QR penanda tangan TUG-4 tahap %s belum lengkap", stage)
		}
		normalizedName := strings.ToLower(name)
		if seenNames[normalizedName] {
			continue
		}
		seenNames[normalizedName] = true
		switch stage {
		case "approval":
			signer.Title = "Manager"
		case "warehouse_head":
			signer.Title = "TL Logistik"
		}
		ordered = append(ordered, signer)
	}
	if len(ordered) == 0 {
		return fmt.Errorf("tidak ada tanda tangan digital TUG-4 untuk ditampilkan")
	}
	if len(ordered) > 6 {
		return fmt.Errorf("jumlah penanda tangan TUG-4 melebihi enam orang")
	}

	for column := 1; column <= 10; column++ {
		columnName, err := excelize.ColumnNumberToName(column)
		if err != nil {
			return fmt.Errorf("gagal menentukan sel daftar penanda tangan TUG-4: %w", err)
		}
		styleID, err := workbook.GetCellStyle(tug4SheetName, fmt.Sprintf("%s16", columnName))
		if err != nil {
			return fmt.Errorf("gagal membaca format daftar penanda tangan TUG-4: %w", err)
		}
		cell := fmt.Sprintf("%s17", columnName)
		if err := workbook.SetCellStyle(tug4SheetName, cell, cell, styleID); err != nil {
			return fmt.Errorf("gagal mengatur format daftar penanda tangan TUG-4: %w", err)
		}
	}

	for row := 12; row <= 17; row++ {
		for _, column := range []string{"A", "B", "D"} {
			if err := workbook.SetCellStr(tug4SheetName, fmt.Sprintf("%s%d", column, row), ""); err != nil {
				return fmt.Errorf("gagal membersihkan daftar penanda tangan TUG-4: %w", err)
			}
		}
	}

	for index, signer := range ordered {
		row := 12 + index
		if err := workbook.SetRowHeight(tug4SheetName, row, 50); err != nil {
			return fmt.Errorf("gagal mengatur tinggi baris penanda tangan TUG-4: %w", err)
		}
		if err := workbook.SetCellValue(tug4SheetName, fmt.Sprintf("A%d", row), index+1); err != nil {
			return fmt.Errorf("gagal mengurutkan penanda tangan TUG-4: %w", err)
		}
		if err := workbook.SetCellValue(tug4SheetName, fmt.Sprintf("B%d", row), signer.Name); err != nil {
			return fmt.Errorf("gagal mengisi nama penanda tangan TUG-4: %w", err)
		}
		if err := workbook.SetCellValue(tug4SheetName, fmt.Sprintf("D%d", row), signer.Title); err != nil {
			return fmt.Errorf("gagal mengisi jabatan penanda tangan TUG-4: %w", err)
		}
		if err := addTUG34QRCodeInArea(
			workbook,
			tug4SheetName,
			row,
			row,
			"G",
			"J",
			signer,
			64,
			false,
		); err != nil {
			return err
		}
	}
	return nil
}

func RenderTUG4Form(ctx context.Context, form TUG4Form) ([]byte, error) {
	xlsxBytes, err := buildTUG4Workbook(form)
	if err != nil {
		return nil, err
	}
	return convertTUGWorkbookToPDF(ctx, xlsxBytes, "TUG-4")
}
