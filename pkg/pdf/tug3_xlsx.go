package pdf

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"

	"github.com/xuri/excelize/v2"
)

//go:embed "Tamplate TUG/Template TUG-3.xlsx"
var tug3WorkbookTemplate []byte

const (
	tug3SheetName    = "TUG-3"
	tug3FirstItemRow = 13
	tug3LastItemRow  = 113
	tug3TotalRow     = 114
	tug3MaxItems     = 100
)

type TUG3Item struct {
	Name      string
	Code      string
	Unit      string
	Quantity  float64
	UnitPrice float64
	Total     float64
	Remark    string
}

type TUG3Form struct {
	DocumentNumber string
	Warehouse      string
	Function       string
	Work           string
	Date           string
	Vendor         string
	Contract       string
	Items          []TUG3Item
	Total          float64

	InspectorName     string
	InspectorSign     string
	WarehouseHeadName string
	Member4Name       string
	Member4Sign       string
	Member5Name       string
	Member5Sign       string
	ManagerTitle      string
	ManagerName       string
	ManagerSign       string
	DigitalSigners    []TUG34DigitalSigner
}

func buildTUG3Workbook(form TUG3Form) ([]byte, error) {
	if len(form.Items) == 0 || len(form.Items) > tug3MaxItems {
		return nil, fmt.Errorf("jumlah item TUG-3 harus antara 1 dan %d", tug3MaxItems)
	}

	workbook, err := excelize.OpenReader(bytes.NewReader(tug3WorkbookTemplate))
	if err != nil {
		return nil, fmt.Errorf("gagal membuka template XLSX TUG-3: %w", err)
	}
	defer workbook.Close()

	if err := workbook.RemovePageBreak(tug3SheetName, "J115"); err != nil {
		return nil, fmt.Errorf("gagal menghapus pemisah halaman horizontal template TUG-3: %w", err)
	}
	if err := workbook.RemovePageBreak(tug3SheetName, "A115"); err != nil {
		return nil, fmt.Errorf("gagal menghapus pemisah halaman vertikal template TUG-3: %w", err)
	}

	// Header Values
	_ = workbook.SetCellValue(tug3SheetName, "A5", form.DocumentNumber)
	_ = workbook.SetCellValue(tug3SheetName, "C7", form.Warehouse)
	_ = workbook.SetCellValue(tug3SheetName, "C8", form.Function)
	_ = workbook.SetCellValue(tug3SheetName, "I115", form.Function)
	_ = workbook.SetCellValue(tug3SheetName, "C9", form.Work)
	_ = workbook.SetCellValue(tug3SheetName, "H7", form.Date)
	_ = workbook.SetCellValue(tug3SheetName, "H8", form.Vendor)
	_ = workbook.SetCellValue(tug3SheetName, "H9", form.Contract)

	_ = workbook.SetCellValue(tug3SheetName, "A118", form.ManagerTitle)
	_ = workbook.SetCellValue(tug3SheetName, "A124", form.ManagerName)
	_ = workbook.SetCellValue(tug3SheetName, "D124", form.WarehouseHeadName)
	_ = workbook.SetCellValue(tug3SheetName, "G124", form.InspectorName)

	var calculatedTotal float64

	// Populate Items
	for i, item := range form.Items {
		row := tug3FirstItemRow + i
		total := item.Total
		if total == 0 {
			total = item.Quantity * item.UnitPrice
		}
		calculatedTotal += total

		_ = workbook.SetCellValue(tug3SheetName, fmt.Sprintf("A%d", row), i+1)
		_ = workbook.SetCellValue(tug3SheetName, fmt.Sprintf("B%d", row), item.Name)
		_ = workbook.SetCellValue(tug3SheetName, fmt.Sprintf("D%d", row), item.Code)
		_ = workbook.SetCellValue(tug3SheetName, fmt.Sprintf("E%d", row), item.Unit)
		_ = workbook.SetCellValue(tug3SheetName, fmt.Sprintf("F%d", row), item.Quantity)
		_ = workbook.SetCellValue(tug3SheetName, fmt.Sprintf("G%d", row), item.UnitPrice)
		_ = workbook.SetCellValue(tug3SheetName, fmt.Sprintf("H%d", row), total)
		_ = workbook.SetCellValue(tug3SheetName, fmt.Sprintf("I%d", row), item.Remark)
	}

	// Remove unpopulated item rows from bottom up to keep template clean
	for row := tug3LastItemRow; row >= tug3FirstItemRow+len(form.Items); row-- {
		_ = workbook.RemoveRow(tug3SheetName, row)
	}

	finalTotal := form.Total
	if finalTotal == 0 {
		finalTotal = calculatedTotal
	}
	// Row offset after removal
	removedRows := (tug3LastItemRow - (tug3FirstItemRow + len(form.Items)) + 1)
	currentTotalRow := tug3TotalRow - removedRows
	_ = workbook.SetCellValue(tug3SheetName, fmt.Sprintf("H%d", currentTotalRow), finalTotal)

	if err := addTUG3SignerQRCodes(
		workbook,
		form.DigitalSigners,
		119-removedRows,
		123-removedRows,
	); err != nil {
		return nil, err
	}

	fitToPage := true
	fitWidth, fitHeight, paperSize := 1, 0, 9
	orientation := "landscape"
	if err := workbook.SetSheetProps(tug3SheetName, &excelize.SheetPropsOptions{FitToPage: &fitToPage}); err != nil {
		return nil, fmt.Errorf("gagal mengatur skala halaman TUG-3: %w", err)
	}
	if err := workbook.SetPageLayout(tug3SheetName, &excelize.PageLayoutOptions{
		Size:        &paperSize,
		Orientation: &orientation,
		FitToWidth:  &fitWidth,
		FitToHeight: &fitHeight,
	}); err != nil {
		return nil, fmt.Errorf("gagal mengatur tata letak halaman TUG-3: %w", err)
	}
	printTitles := &excelize.DefinedName{
		Name:     "_xlnm.Print_Titles",
		RefersTo: "'TUG-3'!$1:$12",
		Scope:    tug3SheetName,
	}
	if err := workbook.SetDefinedName(printTitles); err != nil {
		return nil, fmt.Errorf("gagal mengatur judul berulang TUG-3: %w", err)
	}
	lastPrintRow := tug3TotalRow + 11 - removedRows
	printArea := &excelize.DefinedName{
		Name:     "_xlnm.Print_Area",
		RefersTo: fmt.Sprintf("'TUG-3'!$A$1:$I$%d", lastPrintRow),
		Scope:    tug3SheetName,
	}
	if err := workbook.SetDefinedName(printArea); err != nil {
		return nil, fmt.Errorf("gagal mengatur area cetak TUG-3: %w", err)
	}

	var buf bytes.Buffer
	if err := workbook.Write(&buf); err != nil {
		return nil, fmt.Errorf("gagal menyimpan workbook TUG-3: %w", err)
	}
	return buf.Bytes(), nil
}

func addTUG3SignerQRCodes(
	workbook *excelize.File,
	signers []TUG34DigitalSigner,
	signatureFirstRow int,
	signatureLastRow int,
) error {
	signatureAreas := map[string][2]string{
		"approval":       {"A", "C"},
		"warehouse_head": {"D", "F"},
		"inspector":      {"G", "I"},
	}
	seenStages := make(map[string]bool, len(signers))
	for _, signer := range signers {
		if signer.Stage == "recipient" {
			continue
		}
		if seenStages[signer.Stage] {
			return fmt.Errorf("tanda tangan digital TUG-3 %s tercatat lebih dari sekali", signer.Stage)
		}
		seenStages[signer.Stage] = true
		area, exists := signatureAreas[signer.Stage]
		if !exists {
			return fmt.Errorf("tahap tanda tangan digital TUG-3 tidak dikenal: %s", signer.Stage)
		}
		if err := addTUG34QRCodeInArea(
			workbook,
			tug3SheetName,
			signatureFirstRow,
			signatureLastRow,
			area[0],
			area[1],
			signer,
			64,
			false,
		); err != nil {
			return err
		}
	}
	return nil
}

func RenderTUG3Form(ctx context.Context, form TUG3Form) ([]byte, error) {
	xlsxBytes, err := buildTUG3Workbook(form)
	if err != nil {
		return nil, err
	}
	return convertTUGWorkbookToPDF(ctx, xlsxBytes, "TUG-3")
}
