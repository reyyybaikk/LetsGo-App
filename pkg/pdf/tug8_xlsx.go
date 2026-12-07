package pdf

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/xuri/excelize/v2"
)

const tug8SheetName = tug9SheetName

//go:embed "Tamplate TUG/Template TUG-8.xlsx"
var tug8WorkbookTemplate []byte

type TUG8Item struct {
	Quantity float64
	Unit     string
	Name     string
	Code     string
	Amount   float64
	Remark   string
}

type TUG8Signer struct {
	Name               string
	Title              string
	ImagePath          string
	VerificationQRCode []byte
}

type TUG8Form struct {
	DocumentNumber       string
	SourceWarehouse      string
	DestinationWarehouse string
	Work                 string
	RequestBasis         string
	Recipient            string
	Function             string
	Date                 string
	Items                []TUG8Item
	Total                float64
	Approval             TUG8Signer
	WarehouseHead        TUG8Signer
	Inspector            TUG8Signer
	Verification         TUG8Signer
	RecipientSign        TUG8Signer
}

func RenderTUG8Form(ctx context.Context, form TUG8Form) ([]byte, error) {
	if len(form.Items) == 0 || len(form.Items) > tug9MaxItems {
		return nil, fmt.Errorf("jumlah item TUG-8 harus antara 1 dan %d", tug9MaxItems)
	}

	workbook, err := buildTUG8Workbook(form)
	if err != nil {
		return nil, err
	}
	result, err := convertTUG8WorkbookToPDF(ctx, workbook)
	if err != nil {
		return nil, fmt.Errorf("gagal menghasilkan PDF TUG-8 dari template XLSX: %w", err)
	}
	return result, nil
}

func buildTUG8Workbook(form TUG8Form) ([]byte, error) {
	form.DocumentNumber = cleanTUG9Text(form.DocumentNumber)
	form.SourceWarehouse = cleanTUG9Text(form.SourceWarehouse)
	form.DestinationWarehouse = cleanTUG9Text(form.DestinationWarehouse)
	if form.DocumentNumber == "" {
		return nil, fmt.Errorf("nomor dokumen TUG-8 wajib diisi")
	}
	if form.SourceWarehouse == "" || form.DestinationWarehouse == "" {
		return nil, fmt.Errorf("gudang asal dan tujuan wajib tersedia untuk dokumen TUG-8")
	}

	items := make([]TUG9Item, len(form.Items))
	for i, item := range form.Items {
		items[i] = TUG9Item{
			Quantity: item.Quantity,
			Unit:     item.Unit,
			Name:     item.Name,
			Code:     item.Code,
			Amount:   item.Amount,
			Remark:   item.Remark,
		}
	}
	toTUG9Signer := func(signer TUG8Signer) TUG9Signer {
		return TUG9Signer{
			Name:               signer.Name,
			Title:              signer.Title,
			ImagePath:          signer.ImagePath,
			VerificationQRCode: signer.VerificationQRCode,
		}
	}
	date, err := formatTUG8Date(form.Date)
	if err != nil {
		return nil, err
	}

	base, err := buildTUGWorkbookUsingTemplate(TUG9Form{
		UnitRegion:    form.SourceWarehouse,
		Unit:          form.DestinationWarehouse,
		Work:          form.Work,
		RequestBasis:  form.RequestBasis,
		Recipient:     form.Recipient,
		Function:      form.Function,
		Date:          date,
		Items:         items,
		Total:         form.Total,
		Approval:      toTUG9Signer(form.Approval),
		WarehouseHead: toTUG9Signer(form.WarehouseHead),
		Inspector:     toTUG9Signer(form.Inspector),
		Verification:  toTUG9Signer(form.Verification),
		RecipientSign: toTUG9Signer(form.RecipientSign),
	}, true, tug8WorkbookTemplate, "TUG-8")
	if err != nil {
		return nil, fmt.Errorf("gagal membangun workbook TUG-8 dari template XLSX: %w", err)
	}

	file, err := excelize.OpenReader(bytes.NewReader(base))
	if err != nil {
		return nil, fmt.Errorf("gagal membuka hasil template XLSX TUG-8: %w", err)
	}
	defer file.Close()

	headerFields := map[string]interface{}{
		"K1": "TUG-8",
		"A4": "DAFTAR PENGELUARAN (MUTASI) BARANG-BARANG",
		"A5": tug8DocumentNumber(form.DocumentNumber),
		"A7": "Dari Gudang",
		"I7": "Dikeluarkan Ke",
	}
	for cell, value := range headerFields {
		if err := file.SetCellValue(tug9SheetName, cell, value); err != nil {
			return nil, fmt.Errorf("gagal mengubah header TUG-8 di sel %s: %w", cell, err)
		}
	}

	var result bytes.Buffer
	if err := file.Write(&result); err != nil {
		return nil, fmt.Errorf("gagal menyimpan workbook TUG-8: %w", err)
	}
	return result.Bytes(), nil
}

func tug8DocumentNumber(number string) string {
	number = cleanTUG9Text(number)
	if number == "" {
		return ""
	}
	return "Nomor : " + number
}

func formatTUG8Date(value string) (string, error) {
	normalized := cleanTUG9Text(value)
	date, err := time.Parse("2006-01-02", normalized)
	if err != nil {
		date, err = time.Parse(time.RFC3339Nano, normalized)
	}
	if err != nil {
		return "", fmt.Errorf("tanggal transaksi TUG-8 %q tidak valid: %w", value, err)
	}
	months := [...]string{
		"Januari", "Februari", "Maret", "April", "Mei", "Juni",
		"Juli", "Agustus", "September", "Oktober", "November", "Desember",
	}
	return fmt.Sprintf("%02d %s %04d", date.Day(), months[date.Month()-1], date.Year()), nil
}
