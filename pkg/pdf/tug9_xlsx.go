package pdf

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

//go:embed tug9_form_template.xlsx
var tug9WorkbookTemplate []byte

const (
	tug9SheetName             = "TUG-9"
	tug9FirstItemRow          = 13
	tug9LastItemRow           = 112
	tug9TotalRow              = 114
	tug9DateRow               = 116
	tug9ApprovalHeadingRow    = 118
	tug9SignatureNameRow      = 125
	tug9LastTemplateRow       = 126
	libreOfficePathEnv        = "LIBREOFFICE_PATH"
	libreOfficeConvertTimeout = 60 * time.Second
)

func buildTUG9Workbook(form TUG9Form) ([]byte, error) {
	return buildTUG9WorkbookWithOptions(form, false)
}

func buildTUG9WorkbookWithOptions(form TUG9Form, preserveSignerCaptions bool) ([]byte, error) {
	return buildTUGWorkbookUsingTemplate(form, preserveSignerCaptions, tug9WorkbookTemplate, "TUG-9")
}

func buildTUGWorkbookUsingTemplate(form TUG9Form, preserveSignerCaptions bool, template []byte, documentType string) ([]byte, error) {
	if len(form.Items) == 0 || len(form.Items) > tug9MaxItems {
		return nil, fmt.Errorf("jumlah item %s harus antara 1 dan %d", documentType, tug9MaxItems)
	}

	workbook, err := excelize.OpenReader(bytes.NewReader(template))
	if err != nil {
		return nil, fmt.Errorf("gagal membuka template XLSX %s: %w", documentType, err)
	}
	defer workbook.Close()

	sheetIndex, err := workbook.GetSheetIndex(tug9SheetName)
	if err != nil {
		return nil, fmt.Errorf("gagal mencari sheet template %s: %w", documentType, err)
	}
	if sheetIndex < 0 {
		return nil, fmt.Errorf("sheet %q tidak ditemukan di template %s", tug9SheetName, documentType)
	}

	footerOffset := tug9MaxItems - len(form.Items)
	for row := tug9LastItemRow; row >= tug9FirstItemRow+len(form.Items); row-- {
		if err := workbook.RemoveRow(tug9SheetName, row); err != nil {
			return nil, fmt.Errorf("gagal menyesuaikan baris item %s %d: %w", documentType, row, err)
		}
	}

	fields := map[string]interface{}{
		"C7": cleanTUG9Text(form.UnitRegion),
		"K7": cleanTUG9Text(form.Unit),
		"C8": cleanTUG9Text(form.Work),
		"K8": cleanTUG9Text(form.RequestBasis),
		"C9": cleanTUG9Text(form.Recipient),
		"K9": cleanTUG9Text(form.Function),
	}
	for cell, value := range fields {
		if err := workbook.SetCellValue(tug9SheetName, cell, value); err != nil {
			return nil, fmt.Errorf("gagal mengisi kolom %s pada template %s: %w", cell, documentType, err)
		}
	}

	for index, item := range form.Items {
		row := tug9FirstItemRow + index
		values := map[string]interface{}{
			"A" + strconv.Itoa(row): index + 1,
			"B" + strconv.Itoa(row): strconv.FormatFloat(item.Quantity, 'f', -1, 64),
			"C" + strconv.Itoa(row): cleanTUG9Text(item.Unit),
			"D" + strconv.Itoa(row): cleanTUG9Text(item.Name),
			"H" + strconv.Itoa(row): cleanTUG9Text(item.Code),
			"I" + strconv.Itoa(row): item.Amount,
			"K" + strconv.Itoa(row): cleanTUG9Text(item.Remark),
		}
		for cell, value := range values {
			if err := workbook.SetCellValue(tug9SheetName, cell, value); err != nil {
				return nil, fmt.Errorf("gagal mengisi item %s pada sel %s: %w", documentType, cell, err)
			}
		}
	}

	totalRow := tug9TotalRow - footerOffset
	dateRow := tug9DateRow - footerOffset
	signatureRow := 120 - footerOffset
	signatureNameRow := tug9SignatureNameRow - footerOffset
	lastRow := tug9LastTemplateRow - footerOffset
	values := map[string]interface{}{
		"I" + strconv.Itoa(totalRow): form.Total,
		"I" + strconv.Itoa(dateRow):  cleanTUG9Text(form.Date),
	}
	for cell, value := range values {
		if err := workbook.SetCellValue(tug9SheetName, cell, value); err != nil {
			return nil, fmt.Errorf("gagal mengisi kolom %s pada template %s: %w", cell, documentType, err)
		}
	}

	names := map[string]string{
		"A": cleanTUG9Text(form.Approval.Name),
		"E": cleanTUG9Text(form.WarehouseHead.Name),
		"H": cleanTUG9Text(form.Inspector.Name),
		"J": cleanTUG9Text(form.RecipientSign.Name),
	}
	for column, name := range names {
		cell := column + strconv.Itoa(signatureNameRow)
		if name != "" || preserveSignerCaptions {
			if err := workbook.SetCellValue(tug9SheetName, cell, name); err != nil {
				return nil, fmt.Errorf("gagal mengisi nama penanda tangan pada sel %s: %w", cell, err)
			}
		}
		if !preserveSignerCaptions {
			if err := alignTUG9SignerName(workbook, cell); err != nil {
				return nil, err
			}
		}
	}
	if preserveSignerCaptions {
		titleRow := tug9ApprovalHeadingRow + 1 - footerOffset
		signers := []struct {
			column string
			signer TUG9Signer
		}{
			{"A", form.Approval},
			{"E", form.WarehouseHead},
			{"H", form.Inspector},
			{"J", form.RecipientSign},
		}
		for _, entry := range signers {
			name := cleanTUG9Text(entry.signer.Name)
			if name == "" || strings.EqualFold(name, "SOFYAN HARTOPO") {
				continue
			}
			title := cleanTUG9Text(entry.signer.Title)
			if title == "" {
				continue
			}
			cell := entry.column + strconv.Itoa(titleRow)
			if err := workbook.SetCellValue(tug9SheetName, cell, title); err != nil {
				return nil, fmt.Errorf("gagal mengisi jabatan penanda tangan TUG-8 pada sel %s: %w", cell, err)
			}
			if err := alignTUG9SignerHeading(workbook, cell); err != nil {
				return nil, fmt.Errorf("gagal mengatur jabatan penanda tangan TUG-8 pada sel %s: %w", cell, err)
			}
		}
	}
	if !preserveSignerCaptions {
		headings := []struct {
			column string
			label  string
			title  string
		}{
			{"A", "Menyetujui,", form.Approval.Title},
			{"H", "Pemeriksa,", form.Inspector.Title},
			{"J", "Penerima,", form.RecipientSign.Title},
		}
		for _, heading := range headings {
			text := heading.label
			if title := cleanTUG9Text(heading.title); title != "" {
				text += " " + title
			}
			cell := heading.column + strconv.Itoa(tug9ApprovalHeadingRow-footerOffset)
			if err := workbook.SetCellValue(tug9SheetName, cell, text); err != nil {
				return nil, fmt.Errorf("gagal mengisi jabatan penanda tangan pada sel %s: %w", cell, err)
			}
			if err := alignTUG9SignerHeading(workbook, cell); err != nil {
				return nil, err
			}
		}
	}

	signatures := []struct {
		name        string
		signer      TUG9Signer
		cell        string
		startColumn string
		endColumn   string
		width       float64
		height      float64
		areaHeight  float64
		areaOffset  float64
	}{
		{"approval", form.Approval, "A" + strconv.Itoa(signatureRow), "A", "D", 135, 45, 45, 0},
		{"warehouse head", form.WarehouseHead, "E" + strconv.Itoa(signatureRow), "E", "G", 100, 45, 45, 0},
		{"inspector", form.Inspector, "H" + strconv.Itoa(signatureRow), "H", "I", 80, 18, 22.5, 0},
		{"verification", form.Verification, "H" + strconv.Itoa(signatureRow), "H", "I", 80, 18, 22.5, 22.5},
		{"recipient", form.RecipientSign, "J" + strconv.Itoa(signatureRow), "J", "K", 80, 45, 45, 0},
	}
	for _, signature := range signatures {
		if err := addTUG9Signature(workbook, signature.name, signature.signer, signature.cell, signature.startColumn, signature.endColumn, signature.width, signature.height, signature.areaHeight, signature.areaOffset); err != nil {
			return nil, err
		}
	}
	qrSigners := []struct {
		stage  string
		signer TUG9Signer
		start  string
		end    string
	}{
		{"approval", form.Approval, "A", "D"},
		{"warehouse_head", form.WarehouseHead, "E", "G"},
		{"inspector", form.Inspector, "H", "I"},
		{"recipient", form.RecipientSign, "J", "K"},
	}
	for _, entry := range qrSigners {
		qrCode := entry.signer.VerificationQRCode
		if len(qrCode) == 0 {
			qrCode = form.VerificationQRCode
		}
		if len(qrCode) == 0 {
			continue
		}
		if err := addTUG9SignerQRCode(workbook, qrCode, entry.stage, entry.start, entry.end, signatureNameRow); err != nil {
			return nil, err
		}
	}

	fitWidth, fitHeight, paperSize := 1, 0, 9
	orientation := "landscape"
	if err := workbook.SetPageLayout(tug9SheetName, &excelize.PageLayoutOptions{
		Size:        &paperSize,
		Orientation: &orientation,
		FitToWidth:  &fitWidth,
		FitToHeight: &fitHeight,
	}); err != nil {
		return nil, fmt.Errorf("gagal mengatur tata letak cetak %s: %w", documentType, err)
	}
	if err := workbook.SetDefinedName(&excelize.DefinedName{
		Name:     "_xlnm.Print_Titles",
		RefersTo: fmt.Sprintf("'%s'!$1:$12", tug9SheetName),
		Scope:    tug9SheetName,
	}); err != nil {
		return nil, fmt.Errorf("gagal mengatur judul berulang pada halaman %s: %w", documentType, err)
	}
	if err := workbook.SetDefinedName(&excelize.DefinedName{
		Name:     "_xlnm.Print_Area",
		RefersTo: fmt.Sprintf("'%s'!$A$1:$K$%d", tug9SheetName, lastRow),
		Scope:    tug9SheetName,
	}); err != nil {
		return nil, fmt.Errorf("gagal mengatur area cetak %s: %w", documentType, err)
	}

	var result bytes.Buffer
	if err := workbook.Write(&result); err != nil {
		return nil, fmt.Errorf("gagal menyimpan workbook %s: %w", documentType, err)
	}
	return result.Bytes(), nil
}

func alignTUG9SignerName(workbook *excelize.File, cell string) error {
	styleID, err := workbook.GetCellStyle(tug9SheetName, cell)
	if err != nil {
		return fmt.Errorf("gagal membaca format nama penanda tangan TUG-9: %w", err)
	}
	style, err := workbook.GetStyle(styleID)
	if err != nil {
		return fmt.Errorf("gagal membaca gaya nama penanda tangan TUG-9: %w", err)
	}
	alignment := excelize.Alignment{Horizontal: "center", Vertical: "center"}
	if style.Alignment != nil {
		alignment = *style.Alignment
		alignment.Horizontal = "center"
		alignment.Vertical = "center"
		alignment.Indent = 0
	}
	style.Alignment = &alignment
	nameStyleID, err := workbook.NewStyle(style)
	if err != nil {
		return fmt.Errorf("gagal menyiapkan ruang QR di samping nama penanda tangan: %w", err)
	}
	if err := workbook.SetCellStyle(tug9SheetName, cell, cell, nameStyleID); err != nil {
		return fmt.Errorf("gagal mengatur posisi nama penanda tangan TUG-9: %w", err)
	}
	return nil
}

func alignTUG9SignerHeading(workbook *excelize.File, cell string) error {
	styleID, err := workbook.GetCellStyle(tug9SheetName, cell)
	if err != nil {
		return fmt.Errorf("gagal membaca format jabatan penanda tangan TUG-9: %w", err)
	}
	style, err := workbook.GetStyle(styleID)
	if err != nil {
		return fmt.Errorf("gagal membaca gaya jabatan penanda tangan TUG-9: %w", err)
	}
	alignment := excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true}
	if style.Alignment != nil {
		alignment = *style.Alignment
		alignment.Horizontal = "center"
		alignment.Vertical = "center"
		alignment.WrapText = true
	}
	style.Alignment = &alignment
	headingStyleID, err := workbook.NewStyle(style)
	if err != nil {
		return fmt.Errorf("gagal menyiapkan format jabatan penanda tangan TUG-9: %w", err)
	}
	if err := workbook.SetCellStyle(tug9SheetName, cell, cell, headingStyleID); err != nil {
		return fmt.Errorf("gagal mengatur format jabatan penanda tangan TUG-9: %w", err)
	}
	headingRow, err := strconv.Atoi(strings.TrimLeft(cell, "ABCDEFGHIJKLMNOPQRSTUVWXYZ"))
	if err != nil {
		return fmt.Errorf("baris jabatan penanda tangan TUG-9 tidak valid: %w", err)
	}
	rowHeight, err := workbook.GetRowHeight(tug9SheetName, headingRow)
	if err != nil {
		return fmt.Errorf("gagal membaca tinggi baris jabatan penanda tangan TUG-9: %w", err)
	}
	if rowHeight < 42 {
		if err := workbook.SetRowHeight(tug9SheetName, headingRow, 42); err != nil {
			return fmt.Errorf("gagal mengatur tinggi jabatan penanda tangan TUG-9: %w", err)
		}
	}
	return nil
}

func addTUG9SignerQRCode(workbook *excelize.File, data []byte, stage, startColumn, endColumn string, nameRow int) error {
	if _, format, err := image.DecodeConfig(bytes.NewReader(data)); err != nil || format != "png" {
		if err != nil {
			return fmt.Errorf("gambar QR verifikasi %s TUG-9 tidak valid: %w", stage, err)
		}
		return fmt.Errorf("gambar QR verifikasi %s TUG-9 harus PNG", stage)
	}
	const qrSizePixels = 56
	scale := float64(qrSizePixels) / 256
	row := nameRow - 3
	startIndex, err := excelize.ColumnNameToNumber(startColumn)
	if err != nil {
		return fmt.Errorf("kolom QR penanda tangan %s tidak valid: %w", stage, err)
	}
	endIndex, err := excelize.ColumnNameToNumber(endColumn)
	if err != nil {
		return fmt.Errorf("kolom QR penanda tangan %s tidak valid: %w", stage, err)
	}
	areaWidthPixels := 0
	for columnIndex := startIndex; columnIndex <= endIndex; columnIndex++ {
		column, err := excelize.ColumnNumberToName(columnIndex)
		if err != nil {
			return fmt.Errorf("gagal menghitung lebar QR penanda tangan %s: %w", stage, err)
		}
		width, err := workbook.GetColWidth(tug9SheetName, column)
		if err != nil {
			return fmt.Errorf("gagal membaca lebar QR penanda tangan %s: %w", stage, err)
		}
		areaWidthPixels += tug9ColumnWidthPixels(width)
	}
	if areaWidthPixels < qrSizePixels {
		return fmt.Errorf("area nama penanda tangan %s terlalu sempit untuk QR TUG-9", stage)
	}
	anchor, offsetX, offsetY, err := tug9SignatureAnchorCell(
		workbook,
		tug9SheetName,
		startIndex,
		endIndex,
		row,
		(areaWidthPixels-qrSizePixels)/2,
		0,
	)
	if err != nil {
		return fmt.Errorf("gagal menghitung posisi QR penanda tangan %s: %w", stage, err)
	}
	if err := workbook.AddPictureFromBytes(tug9SheetName, anchor, &excelize.Picture{
		Extension: ".png",
		File:      data,
		Format: &excelize.GraphicOptions{
			AltText:         "QR verifikasi tanda tangan - " + stage,
			ScaleX:          scale,
			ScaleY:          scale,
			Positioning:     "oneCell",
			LockAspectRatio: true,
			OffsetX:         offsetX,
			OffsetY:         offsetY,
		},
	}); err != nil {
		return fmt.Errorf("gagal menempatkan QR verifikasi di atas nama penanda tangan %s TUG-9: %w", stage, err)
	}
	return nil
}

func addTUG9Signature(workbook *excelize.File, name string, signer TUG9Signer, cell, startColumn, endColumn string, maxWidthPt, maxHeightPt, areaHeightPt, areaOffsetPt float64) error {
	if strings.TrimSpace(signer.ImagePath) == "" {
		return nil
	}

	data, err := os.ReadFile(signer.ImagePath)
	if err != nil {
		return fmt.Errorf("gagal membaca tanda tangan %s untuk TUG-9: %w", name, err)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("format gambar tanda tangan %s tidak valid: %w", name, err)
	}

	extension := "." + strings.ToLower(format)
	if extension == ".jpeg" {
		extension = ".jpg"
	}
	if extension != ".png" && extension != ".jpg" {
		return fmt.Errorf("format gambar tanda tangan %s tidak didukung: %s", name, format)
	}

	scale := math.Min(maxWidthPt*96/(72*float64(config.Width)), maxHeightPt*96/(72*float64(config.Height)))
	if scale > 1 {
		scale = 1
	}
	startColumnIndex, err := excelize.ColumnNameToNumber(startColumn)
	if err != nil {
		return fmt.Errorf("kolom awal tanda tangan %s tidak valid: %w", name, err)
	}
	endColumnIndex, err := excelize.ColumnNameToNumber(endColumn)
	if err != nil {
		return fmt.Errorf("kolom akhir tanda tangan %s tidak valid: %w", name, err)
	}
	areaWidthPixels := 0
	for columnIndex := startColumnIndex; columnIndex <= endColumnIndex; columnIndex++ {
		column, err := excelize.ColumnNumberToName(columnIndex)
		if err != nil {
			return fmt.Errorf("gagal menghitung lebar area tanda tangan %s: %w", name, err)
		}
		columnWidth, err := workbook.GetColWidth(tug9SheetName, column)
		if err != nil {
			return fmt.Errorf("gagal membaca lebar kolom %s pada tanda tangan %s: %w", column, name, err)
		}
		areaWidthPixels += tug9ColumnWidthPixels(columnWidth)
	}
	imageWidthPixels := float64(config.Width) * scale
	imageHeightPixels := float64(config.Height) * scale
	offsetX := int(math.Max(0, math.Round((float64(areaWidthPixels)-imageWidthPixels)/2)))
	offsetY := int(math.Max(0, math.Round((areaOffsetPt+(areaHeightPt-imageHeightPixels*72/96)/2)*96/72)))
	anchorStartColumn, startRow, err := excelize.CellNameToCoordinates(cell)
	if err != nil {
		return fmt.Errorf("sel awal tanda tangan %s tidak valid: %w", name, err)
	}
	anchorCell, offsetX, offsetY, err := tug9SignatureAnchorCell(workbook, tug9SheetName, anchorStartColumn, endColumnIndex, startRow, offsetX, offsetY)
	if err != nil {
		return fmt.Errorf("gagal menghitung posisi tanda tangan %s: %w", name, err)
	}
	picture := &excelize.Picture{
		Extension: extension,
		File:      data,
		Format: &excelize.GraphicOptions{
			AltText:         "Tanda tangan " + name,
			ScaleX:          scale,
			ScaleY:          scale,
			Positioning:     "oneCell",
			LockAspectRatio: true,
			OffsetX:         offsetX,
			OffsetY:         offsetY,
		},
	}
	if err := workbook.AddPictureFromBytes(tug9SheetName, anchorCell, picture); err != nil {
		return fmt.Errorf("gagal menempatkan tanda tangan %s pada template TUG-9: %w", name, err)
	}
	return nil
}

func tug9SignatureAnchorCell(workbook *excelize.File, sheetName string, startColumn, endColumn, startRow, offsetX, offsetY int) (string, int, int, error) {
	column := startColumn
	for column < endColumn {
		columnName, err := excelize.ColumnNumberToName(column)
		if err != nil {
			return "", 0, 0, err
		}
		width, err := workbook.GetColWidth(sheetName, columnName)
		if err != nil {
			return "", 0, 0, err
		}
		columnWidthPixels := tug9ColumnWidthPixels(width)
		if columnWidthPixels == 0 || offsetX < columnWidthPixels {
			break
		}
		offsetX -= columnWidthPixels
		column++
	}

	row := startRow
	for {
		rowHeight, err := workbook.GetRowHeight(sheetName, row)
		if err != nil {
			return "", 0, 0, err
		}
		rowHeightPixels := int(math.Ceil(rowHeight * 96 / 72))
		if rowHeightPixels == 0 || offsetY < rowHeightPixels {
			break
		}
		offsetY -= rowHeightPixels
		row++
	}

	cell, err := excelize.CoordinatesToCellName(column, row)
	if err != nil {
		return "", 0, 0, err
	}
	return cell, offsetX, offsetY, nil
}

func tug9ColumnWidthPixels(width float64) int {
	if width <= 0 {
		return 0
	}
	if width < 1 {
		return int(math.Ceil(width*12 + 0.5))
	}
	return int(math.Ceil(width*7 + 5.5))
}

func convertTUG9WorkbookToPDF(ctx context.Context, workbook []byte) ([]byte, error) {
	return convertTUGWorkbookToPDF(ctx, workbook, "TUG-9")
}

func convertTUG8WorkbookToPDF(ctx context.Context, workbook []byte) ([]byte, error) {
	return convertTUGWorkbookToPDF(ctx, workbook, "TUG-8")
}

func convertTUGWorkbookToPDF(ctx context.Context, workbook []byte, documentType string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	executable := strings.TrimSpace(os.Getenv(libreOfficePathEnv))
	if executable == "" {
		var err error
		executable, err = exec.LookPath("soffice")
		if err != nil {
			executable, err = exec.LookPath("libreoffice")
		}
		if err != nil {
			executable, err = findWindowsLibreOffice()
			if err != nil {
				return nil, fmt.Errorf("LibreOffice tidak ditemukan; pasang LibreOffice Calc atau atur %s: %w", libreOfficePathEnv, err)
			}
		}
	} else if !strings.ContainsAny(executable, `/\`) {
		resolved, err := exec.LookPath(executable)
		if err != nil {
			return nil, fmt.Errorf("program LibreOffice %q tidak ditemukan: %w", executable, err)
		}
		executable = resolved
	}
	if runtime.GOOS == "windows" && strings.EqualFold(filepath.Ext(executable), ".exe") {
		consoleExecutable := strings.TrimSuffix(executable, filepath.Ext(executable)) + ".com"
		if info, err := os.Stat(consoleExecutable); err == nil && !info.IsDir() {
			executable = consoleExecutable
		}
	}

	filePrefix := strings.ToLower(strings.ReplaceAll(documentType, "-", ""))
	tempDir, err := os.MkdirTemp("", "letsgo-"+filePrefix+"-")
	if err != nil {
		return nil, fmt.Errorf("gagal membuat direktori sementara untuk PDF %s: %w", documentType, err)
	}
	defer os.RemoveAll(tempDir)

	inputPath := filepath.Join(tempDir, filePrefix+".xlsx")
	outputPath := filepath.Join(tempDir, filePrefix+".pdf")
	if err := os.WriteFile(inputPath, workbook, 0o600); err != nil {
		return nil, fmt.Errorf("gagal menyiapkan XLSX %s untuk konversi: %w", documentType, err)
	}
	profilePath := filepath.Join(tempDir, "libreoffice-profile")
	profileURLPath := filepath.ToSlash(profilePath)
	if runtime.GOOS == "windows" {
		profileURLPath = "/" + profileURLPath
	}
	profileURL := (&url.URL{Scheme: "file", Path: profileURLPath}).String()

	ctx, cancel := context.WithTimeout(ctx, libreOfficeConvertTimeout)
	defer cancel()
	cmd := exec.CommandContext(
		ctx,
		executable,
		"--headless",
		"--nologo",
		"--nodefault",
		"--nolockcheck",
		"--norestore",
		"--nofirststartwizard",
		"-env:UserInstallation="+profileURL,
		"--convert-to",
		"pdf:calc_pdf_Export",
		"--outdir",
		tempDir,
		inputPath,
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("konversi XLSX %s ke PDF gagal atau melewati batas waktu: %w (LibreOffice: %s)", documentType, ctx.Err(), strings.TrimSpace(string(output)))
		}
		return nil, fmt.Errorf("LibreOffice gagal mengonversi XLSX %s: %w (LibreOffice: %s)", documentType, err, strings.TrimSpace(string(output)))
	}

	result, err := os.ReadFile(outputPath)
	if err != nil {
		return nil, fmt.Errorf("LibreOffice tidak menghasilkan PDF %s: %w (LibreOffice: %s)", documentType, err, strings.TrimSpace(string(output)))
	}
	if len(result) < 5 || !bytes.HasPrefix(result, []byte("%PDF-")) {
		return nil, fmt.Errorf("LibreOffice menghasilkan berkas yang bukan PDF %s", documentType)
	}
	return result, nil
}

func findWindowsLibreOffice() (string, error) {
	if runtime.GOOS != "windows" {
		return "", fmt.Errorf("executable LibreOffice tidak ada di PATH")
	}

	for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
		if root == "" {
			continue
		}
		executable := filepath.Join(root, "LibreOffice", "program", "soffice.exe")
		if info, err := os.Stat(executable); err == nil && !info.IsDir() {
			return executable, nil
		}
	}
	return "", fmt.Errorf("soffice.exe tidak ditemukan di direktori instalasi standar")
}
