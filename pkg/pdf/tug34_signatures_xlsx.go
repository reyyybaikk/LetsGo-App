package pdf

import (
	"bytes"
	"fmt"
	"image"

	"github.com/xuri/excelize/v2"
)

type TUG34DigitalSigner struct {
	Stage              string
	StageLabel         string
	Name               string
	Title              string
	SignedAt           string
	VerificationQRCode []byte
}

func addTUG34DocumentQRCode(
	workbook *excelize.File,
	sheet string,
	anchor string,
	qrCode []byte,
	sizePixels int,
) error {
	if len(qrCode) == 0 {
		return nil
	}
	if _, format, err := image.DecodeConfig(bytes.NewReader(qrCode)); err != nil || format != "png" {
		if err != nil {
			return fmt.Errorf("QR verifikasi dokumen TUG-3/4 tidak valid: %w", err)
		}
		return fmt.Errorf("QR verifikasi dokumen TUG-3/4 harus PNG")
	}
	if err := workbook.AddPictureFromBytes(sheet, anchor, &excelize.Picture{
		Extension: ".png",
		File:      qrCode,
		Format: &excelize.GraphicOptions{
			AltText:         "QR verifikasi dokumen",
			ScaleX:          float64(sizePixels) / 256,
			ScaleY:          float64(sizePixels) / 256,
			Positioning:     "oneCell",
			LockAspectRatio: true,
		},
	}); err != nil {
		return fmt.Errorf("gagal menempatkan QR verifikasi dokumen TUG-3/4: %w", err)
	}
	return nil
}

func addTUG34DigitalSignaturePanel(
	workbook *excelize.File,
	sheet string,
	firstRow int,
	lastColumn string,
	groups [][2]string,
	signers []TUG34DigitalSigner,
) error {
	if len(signers) == 0 {
		return nil
	}
	if len(groups) == 0 {
		return fmt.Errorf("grup QR tanda tangan TUG-3/4 tidak ditentukan")
	}
	if len(signers) != len(groups) {
		for offset := 0; offset < len(signers); offset += len(groups) {
			end := offset + len(groups)
			if end > len(signers) {
				end = len(signers)
			}
			if err := addTUG34DigitalSignaturePanel(
				workbook,
				sheet,
				firstRow+(offset/len(groups))*7,
				lastColumn,
				groups[:end-offset],
				signers[offset:end],
			); err != nil {
				return err
			}
		}
		return nil
	}

	lastColumnNumber, err := excelize.ColumnNameToNumber(lastColumn)
	if err != nil {
		return fmt.Errorf("kolom terakhir panel tanda tangan digital TUG-3/4 tidak valid: %w", err)
	}
	lastCell, err := excelize.CoordinatesToCellName(lastColumnNumber, firstRow)
	if err != nil {
		return fmt.Errorf("gagal menentukan judul panel tanda tangan digital TUG-3/4: %w", err)
	}
	titleCell, _ := excelize.CoordinatesToCellName(1, firstRow)
	if err := workbook.MergeCell(sheet, titleCell, lastCell); err != nil {
		return fmt.Errorf("gagal menggabungkan judul panel tanda tangan digital TUG-3/4: %w", err)
	}
	if err := workbook.SetCellValue(sheet, titleCell, "TANDA TANGAN DIGITAL • PINDAI QR UNTUK VERIFIKASI"); err != nil {
		return fmt.Errorf("gagal mengisi judul panel tanda tangan digital TUG-3/4: %w", err)
	}

	titleStyle, err := workbook.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 9},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "top", Color: "000000", Style: 1},
			{Type: "bottom", Color: "000000", Style: 1},
		},
	})
	if err != nil {
		return fmt.Errorf("gagal membuat format judul panel tanda tangan digital TUG-3/4: %w", err)
	}
	if err := workbook.SetCellStyle(sheet, titleCell, lastCell, titleStyle); err != nil {
		return fmt.Errorf("gagal memformat judul panel tanda tangan digital TUG-3/4: %w", err)
	}

	nameStyle, err := workbook.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 8},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
	})
	if err != nil {
		return fmt.Errorf("gagal membuat format nama penanda tangan TUG-3/4: %w", err)
	}
	detailStyle, err := workbook.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 7},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
	})
	if err != nil {
		return fmt.Errorf("gagal membuat format detail tanda tangan TUG-3/4: %w", err)
	}

	if err := workbook.SetRowHeight(sheet, firstRow, 19); err != nil {
		return fmt.Errorf("gagal mengatur tinggi judul tanda tangan digital TUG-3/4: %w", err)
	}
	if err := workbook.SetRowHeight(sheet, firstRow+1, 28); err != nil {
		return fmt.Errorf("gagal mengatur tinggi nama penanda tangan TUG-3/4: %w", err)
	}
	if err := workbook.SetRowHeight(sheet, firstRow+2, 31); err != nil {
		return fmt.Errorf("gagal mengatur tinggi jabatan penanda tangan TUG-3/4: %w", err)
	}
	for row := firstRow + 3; row <= firstRow+5; row++ {
		if err := workbook.SetRowHeight(sheet, row, 17); err != nil {
			return fmt.Errorf("gagal mengatur tinggi barcode tanda tangan TUG-3/4: %w", err)
		}
	}

	for index, signer := range signers {
		startColumn, endColumn := groups[index][0], groups[index][1]
		startIndex, err := excelize.ColumnNameToNumber(startColumn)
		if err != nil {
			return fmt.Errorf("kolom QR tanda tangan %s tidak valid: %w", signer.StageLabel, err)
		}
		endIndex, err := excelize.ColumnNameToNumber(endColumn)
		if err != nil {
			return fmt.Errorf("kolom QR tanda tangan %s tidak valid: %w", signer.StageLabel, err)
		}
		nameStart, _ := excelize.CoordinatesToCellName(startIndex, firstRow+1)
		nameEnd, _ := excelize.CoordinatesToCellName(endIndex, firstRow+1)
		detailStart, _ := excelize.CoordinatesToCellName(startIndex, firstRow+2)
		detailEnd, _ := excelize.CoordinatesToCellName(endIndex, firstRow+2)
		if err := workbook.MergeCell(sheet, nameStart, nameEnd); err != nil {
			return fmt.Errorf("gagal menggabungkan nama penanda tangan %s: %w", signer.StageLabel, err)
		}
		if err := workbook.MergeCell(sheet, detailStart, detailEnd); err != nil {
			return fmt.Errorf("gagal menggabungkan jabatan penanda tangan %s: %w", signer.StageLabel, err)
		}

		displayName := signer.Name
		if signer.StageLabel != "" {
			displayName = signer.StageLabel + ": " + displayName
		}
		if err := workbook.SetCellValue(sheet, nameStart, displayName); err != nil {
			return fmt.Errorf("gagal mengisi nama penanda tangan %s: %w", signer.StageLabel, err)
		}
		detail := signer.Title
		if signer.SignedAt != "" {
			if detail != "" {
				detail += " • "
			}
			detail += signer.SignedAt
		}
		if err := workbook.SetCellValue(sheet, detailStart, detail); err != nil {
			return fmt.Errorf("gagal mengisi jabatan penanda tangan %s: %w", signer.StageLabel, err)
		}
		if err := workbook.SetCellStyle(sheet, nameStart, nameEnd, nameStyle); err != nil {
			return fmt.Errorf("gagal memformat nama penanda tangan %s: %w", signer.StageLabel, err)
		}
		if err := workbook.SetCellStyle(sheet, detailStart, detailEnd, detailStyle); err != nil {
			return fmt.Errorf("gagal memformat jabatan penanda tangan %s: %w", signer.StageLabel, err)
		}

		if err := addTUG34QRCodeInArea(
			workbook, sheet, firstRow+3, firstRow+5, startColumn, endColumn,
			signer, 64, false,
		); err != nil {
			return err
		}
	}

	return nil
}

func addTUG34QRCodeInArea(
	workbook *excelize.File,
	sheet string,
	firstRow int,
	lastRow int,
	startColumn string,
	endColumn string,
	signer TUG34DigitalSigner,
	sizePixels int,
	alignRight bool,
) error {
	if len(signer.VerificationQRCode) == 0 {
		return fmt.Errorf("QR verifikasi tanda tangan %s kosong", signer.StageLabel)
	}
	if _, format, err := image.DecodeConfig(bytes.NewReader(signer.VerificationQRCode)); err != nil || format != "png" {
		if err != nil {
			return fmt.Errorf("QR verifikasi tanda tangan %s tidak valid: %w", signer.StageLabel, err)
		}
		return fmt.Errorf("QR verifikasi tanda tangan %s harus PNG", signer.StageLabel)
	}
	startIndex, err := excelize.ColumnNameToNumber(startColumn)
	if err != nil {
		return fmt.Errorf("kolom awal QR tanda tangan %s tidak valid: %w", signer.StageLabel, err)
	}
	endIndex, err := excelize.ColumnNameToNumber(endColumn)
	if err != nil {
		return fmt.Errorf("kolom akhir QR tanda tangan %s tidak valid: %w", signer.StageLabel, err)
	}

	areaWidthPixels := 0
	for columnIndex := startIndex; columnIndex <= endIndex; columnIndex++ {
		column, err := excelize.ColumnNumberToName(columnIndex)
		if err != nil {
			return fmt.Errorf("gagal menghitung lebar QR tanda tangan %s: %w", signer.StageLabel, err)
		}
		width, err := workbook.GetColWidth(sheet, column)
		if err != nil {
			return fmt.Errorf("gagal membaca lebar QR tanda tangan %s: %w", signer.StageLabel, err)
		}
		areaWidthPixels += tug9ColumnWidthPixels(width)
	}
	if areaWidthPixels < sizePixels {
		return fmt.Errorf("area QR tanda tangan %s terlalu sempit", signer.StageLabel)
	}
	offsetX := (areaWidthPixels - sizePixels) / 2
	if alignRight {
		offsetX = areaWidthPixels - sizePixels - 4
	}
	anchorColumn := startIndex
	for anchorColumn <= endIndex {
		column, err := excelize.ColumnNumberToName(anchorColumn)
		if err != nil {
			return fmt.Errorf("gagal menghitung posisi QR tanda tangan %s: %w", signer.StageLabel, err)
		}
		width, err := workbook.GetColWidth(sheet, column)
		if err != nil {
			return fmt.Errorf("gagal membaca posisi QR tanda tangan %s: %w", signer.StageLabel, err)
		}
		columnWidthPixels := tug9ColumnWidthPixels(width)
		if offsetX < columnWidthPixels {
			break
		}
		offsetX -= columnWidthPixels
		anchorColumn++
	}
	if anchorColumn > endIndex {
		return fmt.Errorf("posisi QR tanda tangan %s berada di luar area yang tersedia", signer.StageLabel)
	}

	areaHeightPixels := 0
	for row := firstRow; row <= lastRow; row++ {
		height, err := workbook.GetRowHeight(sheet, row)
		if err != nil {
			return fmt.Errorf("gagal membaca tinggi area QR tanda tangan %s: %w", signer.StageLabel, err)
		}
		if height <= 0 {
			height = 15
		}
		areaHeightPixels += int(height*4/3 + 0.5)
	}
	offsetY := (areaHeightPixels - sizePixels) / 2
	if offsetY < 0 {
		offsetY = 0
	}
	anchor, err := excelize.CoordinatesToCellName(anchorColumn, firstRow)
	if err != nil {
		return fmt.Errorf("gagal menentukan posisi QR tanda tangan %s: %w", signer.StageLabel, err)
	}
	if err := workbook.AddPictureFromBytes(sheet, anchor, &excelize.Picture{
		Extension: ".png",
		File:      signer.VerificationQRCode,
		Format: &excelize.GraphicOptions{
			AltText:         "QR verifikasi tanda tangan digital - " + signer.StageLabel,
			ScaleX:          float64(sizePixels) / 256,
			ScaleY:          float64(sizePixels) / 256,
			Positioning:     "oneCell",
			LockAspectRatio: true,
			OffsetX:         offsetX,
			OffsetY:         offsetY,
		},
	}); err != nil {
		return fmt.Errorf("gagal menempatkan QR verifikasi tanda tangan %s: %w", signer.StageLabel, err)
	}
	return nil
}
