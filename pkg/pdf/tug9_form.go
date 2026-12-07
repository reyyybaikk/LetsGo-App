package pdf

import (
	"context"
	"fmt"
	"strings"
)

const tug9MaxItems = 100

type TUG9Item struct {
	Quantity float64
	Unit     string
	Name     string
	Code     string
	Amount   float64
	Remark   string
}

type TUG9Signer struct {
	Name               string
	Title              string
	ImagePath          string
	VerificationQRCode []byte
}

type TUG9Form struct {
	DocumentNumber     string
	UnitRegion         string
	Unit               string
	Work               string
	RequestBasis       string
	Recipient          string
	Function           string
	Date               string
	Items              []TUG9Item
	Total              float64
	VerificationQRCode []byte
	Approval           TUG9Signer
	WarehouseHead      TUG9Signer
	Inspector          TUG9Signer
	Verification       TUG9Signer
	RecipientSign      TUG9Signer
}

// RenderTUG9Form fills the official spreadsheet template and converts it to PDF.
func RenderTUG9Form(ctx context.Context, form TUG9Form) ([]byte, error) {
	if len(form.Items) == 0 || len(form.Items) > tug9MaxItems {
		return nil, fmt.Errorf("jumlah item TUG-9 harus antara 1 dan %d", tug9MaxItems)
	}

	workbook, err := buildTUG9Workbook(form)
	if err != nil {
		return nil, err
	}
	return convertTUG9WorkbookToPDF(ctx, workbook)
}

func cleanTUG9Text(value string) string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(value, "\r", " "), "\n", " "))
}
