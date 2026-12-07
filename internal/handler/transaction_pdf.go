package handler

import (
	"context"
	"fmt"
	"strings"
	"time"

	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/pkg/pdf"
	"letsgo-backend-go/pkg/storage"

	"github.com/gin-gonic/gin"
)

// renderTransactionPdf menyusun dokumen PDF resmi transaksi.
func (h *TransactionHandler) renderTransactionPdf(
	c *gin.Context,
	tx *model.Transaction,
	verificationQRCode []byte,
	signers []tug9SignatureVerification,
) ([]byte, error) {
	if tx.DocType == "TUG9_PEMAKAIAN" {
		docNumber := ""
		if tx.DocNumber != nil {
			docNumber = strings.TrimSpace(*tx.DocNumber)
		}
		ctx := context.Background()
		if c != nil && c.Request != nil {
			ctx = c.Request.Context()
		}
		return renderTUG9TransactionPdf(ctx, tx, docNumber, verificationQRCode, signers)
	}
	if tx.DocType == "TUG8_MUTASI_KELUAR" {
		docNumber := ""
		if tx.DocNumber != nil {
			docNumber = strings.TrimSpace(*tx.DocNumber)
		}
		ctx := context.Background()
		if c != nil && c.Request != nil {
			ctx = c.Request.Context()
		}
		return renderTUG8TransactionPdf(ctx, tx, docNumber, signers)
	}
	if tx.DocType == "TUG3_4_PENERIMAAN" {
		docNumber := ""
		if tx.DocNumber != nil {
			docNumber = strings.TrimSpace(*tx.DocNumber)
		}
		ctx := context.Background()
		if c != nil && c.Request != nil {
			ctx = c.Request.Context()
		}
		// Render form TUG-4 (Berita Acara Pemeriksaan Barang)
		return renderTUG4TransactionPdf(ctx, tx, docNumber, signers, verificationQRCode)
	}
	docNumber := "-"
	if tx.DocNumber != nil && *tx.DocNumber != "" {
		docNumber = *tx.DocNumber
	}

	value := func(p *string) string {
		if p == nil {
			return "-"
		}
		if strings.TrimSpace(*p) == "" {
			return "-"
		}
		return *p
	}

	meta := [][2]string{
		{"Nomor Dokumen", docNumber},
		{"Jenis Dokumen", tx.DocType},
		{"Tanggal Transaksi", tx.TransactionDate},
		{"Gudang Asal", warehouseName(tx.SourceWarehouse)},
		{"Gudang Tujuan", warehouseName(tx.TargetWarehouse)},
		{"Unit Tujuan", unitName(tx.TargetUnit)},
		{"Fungsi", value(tx.FunctionName)},
		{"Pekerjaan", value(tx.WorkName)},
		{"Referensi Permintaan", value(tx.RequestReference)},
		{"Diserahkan Oleh", value(tx.HandedOverBy)},
		{"Penerima", value(tx.RecipientName)},
		{"Pemeriksa", value(tx.InspectorName)},
	}

	rows := make([][]string, 0, len(tx.Items))
	for idx, item := range tx.Items {
		code, name, uom := "-", "-", "-"
		if item.Item != nil {
			if item.Item.ItemCode != "" {
				code = item.Item.ItemCode
			}
			if item.Item.Name != "" {
				name = item.Item.Name
			}
			if item.Item.UnitOfMeasure != "" {
				uom = item.Item.UnitOfMeasure
			}
		}
		rows = append(rows, []string{
			fmt.Sprintf("%d", idx+1),
			code,
			name,
			uom,
			formatAmount(item.Quantity),
			formatAmount(item.UnitPrice),
			formatAmount(item.TotalPrice),
			item.Condition,
		})
	}

	// Blok tanda tangan disusun mengikuti alur dokumen.
	signatures := make([]pdf.Signature, 0, 4)
	signatureInputs := []struct {
		label     string
		name      string
		reference *string
	}{
		{"TTD Pemeriksa", value(tx.InspectorName), tx.SigInspectorURL},
		{"TTD Penerima", value(tx.RecipientName), tx.SigRecipientURL},
		{"TTD Kepala Gudang", "-", tx.SigWarehouseHeadURL},
		{"TTD Verifikasi", value(tx.KnownByName), tx.SigVerificationURL},
		{"TTD Approval", value(tx.KnownByName), tx.SigApprovalURL},
	}
	for _, input := range signatureInputs {
		entry := pdf.Signature{Label: input.label, Name: input.name, Signed: input.reference != nil}
		if input.reference != nil {
			if path := storage.LocalPath(*input.reference); path != "" {
				entry.ImagePath = path
			}
		}
		signatures = append(signatures, entry)
	}

	doc := pdf.Document{
		Title:              "LEMBAR SERAH TERIMA MATERIAL",
		Subtitle:           "PT PLN Services Kalimantan 2 - Monitoring Logistik & Pergudangan",
		DocNumber:          docNumber,
		VerificationQRCode: verificationQRCode,
		Meta:               meta,
		Columns: []pdf.Column{
			{Header: "No", Width: 0.5, Align: "center"},
			{Header: "Kode", Width: 2.2},
			{Header: "Nama Material", Width: 4.5},
			{Header: "Satuan", Width: 1.1, Align: "center"},
			{Header: "Jumlah", Width: 1.2, Align: "right"},
			{Header: "Harga Satuan", Width: 1.8, Align: "right"},
			{Header: "Total", Width: 1.8, Align: "right"},
			{Header: "Kondisi", Width: 1.5, Align: "center"},
		},
		Rows:       rows,
		Notes:      value(tx.Notes),
		Signatures: signatures,
		Footer:     "Dokumen ini dihasilkan otomatis oleh sistem LetsGo.",
	}

	return pdf.Render(doc)
}

func renderTUG9TransactionPdf(
	ctx context.Context,
	tx *model.Transaction,
	docNumber string,
	verificationQRCode []byte,
	signers []tug9SignatureVerification,
) ([]byte, error) {
	form, err := buildTUG9TransactionForm(tx, docNumber)
	if err != nil {
		return nil, err
	}
	form.VerificationQRCode = verificationQRCode
	for _, signer := range signers {
		pdfSigner := pdf.TUG9Signer{
			Name:               signer.Name,
			Title:              signer.Title,
			VerificationQRCode: signer.QRCode,
		}
		switch signer.Stage {
		case "approval":
			form.Approval = pdfSigner
		case "warehouse_head":
			form.WarehouseHead = pdfSigner
		case "inspector":
			form.Inspector = pdfSigner
		case "recipient":
			form.RecipientSign = pdfSigner
		}
	}
	return pdf.RenderTUG9Form(ctx, form)
}

func renderTUG4TransactionPdf(
	ctx context.Context,
	tx *model.Transaction,
	docNumber string,
	signers []tug9SignatureVerification,
	verificationQRCode []byte,
) ([]byte, error) {
	formValue := func(value *string) string {
		if value == nil {
			return ""
		}
		return strings.TrimSpace(*value)
	}

	whName := ""
	if tx.TargetWarehouse != nil {
		whName = tx.TargetWarehouse.Name
	} else if tx.SourceWarehouse != nil {
		whName = tx.SourceWarehouse.Name
	}

	dateStr := tx.TransactionDate
	parsedDate, err := time.Parse("2006-01-02", tx.TransactionDate)
	if err == nil {
		hariMap := map[time.Weekday]string{
			time.Sunday: "Minggu", time.Monday: "Senin", time.Tuesday: "Selasa",
			time.Wednesday: "Rabu", time.Thursday: "Kamis", time.Friday: "Jumat", time.Saturday: "Sabtu",
		}
		bulanMap := map[time.Month]string{
			time.January: "Januari", time.February: "Februari", time.March: "Maret",
			time.April: "April", time.May: "Mei", time.June: "Juni",
			time.July: "Juli", time.August: "Agustus", time.September: "September",
			time.October: "Oktober", time.November: "November", time.December: "Desember",
		}
		dateStr = fmt.Sprintf("Pada hari ini %s tanggal %d %s %d, pemeriksa terdiri dari :",
			hariMap[parsedDate.Weekday()], parsedDate.Day(), bulanMap[parsedDate.Month()], parsedDate.Year())
	}

	vendorName := "-"
	if tx.Vendor != nil {
		vendorName = tx.Vendor.Name
	}
	contractRef := formValue(tx.RequestReference)

	narration := fmt.Sprintf("Telah mengadakan pemeriksaan atas barang-barang/spare parts milik PT PLN Services Kalimantan 2 yang diterima dari : %s. Menurut Surat Pesanan/B.P. Nomor : %s yang diterima di Gudang PT PLN Services Kalimantan 2 %s, dan menyatakan sebagai berikut :",
		vendorName, contractRef, whName)

	form := pdf.TUG4Form{
		DocumentNumber:     docNumber,
		Warehouse:          whName,
		DayDateText:        dateStr,
		NarrationText:      narration,
		ApprovalName:       tug34ManagerName(tx),
		ApprovalTitle:      tug34ManagerTitle(tx),
		VerificationQRCode: verificationQRCode,
		DigitalSigners:     tug34DigitalPDFSigners(signers),
	}

	for _, signer := range signers {
		if (signer.Stage == "approval" || signer.Stage == "tug4_approval") && signer.Name != "" {
			form.ApprovalName = signer.Name
			form.ApprovalTitle = tug34ManagerCompanyName
		}
	}

	if tx.ProjectCategory != nil && strings.TrimSpace(*tx.ProjectCategory) != "" {
		committee, err := tug34CommitteeForProject(strings.ToUpper(strings.TrimSpace(*tx.ProjectCategory)))
		if err != nil {
			return nil, err
		}
		form.Committee = committee
	} else if inspectorName := formValue(tx.InspectorName); inspectorName != "" {
		form.Committee = append(form.Committee, pdf.TUG4CommitteeMember{
			Role:     "Anggota1",
			Name:     inspectorName,
			Position: "Pemeriksa Lapangan",
		})
	}
	for _, signer := range signers {
		if signer.Stage == "warehouse_head" || signer.Stage == "committee_member_4" {
			role := "Anggota4"
			if signer.Stage == "warehouse_head" {
				role = "Anggota2"
			}
			for index := range form.Committee {
				if form.Committee[index].Role == role {
					form.Committee[index].Name = signer.Name
					form.Committee[index].Position = signer.Title
				}
			}
		}
	}

	form.Items = make([]pdf.TUG4Item, 0, len(tx.Items))
	for _, item := range tx.Items {
		code, name, uom := "", "", ""
		if item.Item != nil {
			code = item.Item.ItemCode
			name = item.Item.Name
			uom = item.Item.UnitOfMeasure
		}
		remark := item.Condition
		if item.Remarks != nil && *item.Remarks != "" {
			remark = *item.Remarks
		}
		form.Items = append(form.Items, pdf.TUG4Item{
			Name:     name,
			Code:     code,
			Unit:     uom,
			Quantity: item.Quantity,
			Remark:   remark,
		})
	}

	return pdf.RenderTUG4Form(ctx, form)
}

func renderTUG3TransactionPdf(
	ctx context.Context,
	tx *model.Transaction,
	docNumber string,
	signers []tug9SignatureVerification,
) ([]byte, error) {
	formValue := func(value *string) string {
		if value == nil {
			return ""
		}
		return strings.TrimSpace(*value)
	}

	warehouseName := ""
	if tx.TargetWarehouse != nil {
		warehouseName = tx.TargetWarehouse.Name
	}

	vendorName := "-"
	if tx.Vendor != nil && strings.TrimSpace(tx.Vendor.Name) != "" {
		vendorName = tx.Vendor.Name
	}

	contractText := formValue(tx.RequestReference)
	if tx.Contract != nil {
		contractText = strings.TrimSpace(tx.Contract.ContractNumber)
		if tx.Contract.ContractDate != nil && strings.TrimSpace(*tx.Contract.ContractDate) != "" {
			contractText += " Tgl. " + indonesianDate(*tx.Contract.ContractDate)
		}
	}

	form := pdf.TUG3Form{
		DocumentNumber:    docNumber,
		Warehouse:         warehouseName,
		Function:          formValue(tx.FunctionName),
		Work:              formValue(tx.WorkName),
		Date:              indonesianDate(tx.TransactionDate),
		Vendor:            vendorName,
		Contract:          contractText,
		InspectorName:     formValue(tx.InspectorName),
		ManagerName:       tug34ManagerName(tx),
		ManagerTitle:      tug34ManagerTitle(tx),
		WarehouseHeadName: "",
		DigitalSigners:    tug34DigitalPDFSigners(signers),
		Items:             make([]pdf.TUG3Item, 0, len(tx.Items)),
	}

	for _, signer := range signers {
		switch signer.Stage {
		case "warehouse_head":
			form.WarehouseHeadName = signer.Name
		case "inspector":
			form.InspectorName = signer.Name
		case "approval":
			form.ManagerName = signer.Name
			form.ManagerTitle = tug34ManagerCompanyName
		}
	}

	for _, item := range tx.Items {
		name, code, unit := "", "", ""
		if item.Item != nil {
			name = item.Item.Name
			code = item.Item.ItemCode
			unit = item.Item.UnitOfMeasure
		}
		remark := item.Condition
		if item.Remarks != nil && strings.TrimSpace(*item.Remarks) != "" {
			remark = strings.TrimSpace(*item.Remarks)
		}
		total := item.TotalPrice
		if total == 0 {
			total = item.Quantity * item.UnitPrice
		}
		form.Items = append(form.Items, pdf.TUG3Item{
			Name:      name,
			Code:      code,
			Unit:      unit,
			Quantity:  item.Quantity,
			UnitPrice: item.UnitPrice,
			Total:     total,
			Remark:    remark,
		})
		form.Total += total
	}

	return pdf.RenderTUG3Form(ctx, form)
}

func tug34DigitalPDFSigners(signers []tug9SignatureVerification) []pdf.TUG34DigitalSigner {
	labels := map[string]string{
		"warehouse_head":     "Kepala Gudang / Anggota 2",
		"inspector":          "Pemeriksa TUG-3",
		"recipient":          "Penerima TUG-3",
		"approval":           "Manager TUG-3",
		"committee_member_1": "Anggota 1",
		"committee_member_3": "Anggota 3",
		"committee_member_4": "Anggota 4",
		"committee_member_5": "Anggota 5",
	}
	result := make([]pdf.TUG34DigitalSigner, 0, len(signers))
	for _, signer := range signers {
		result = append(result, pdf.TUG34DigitalSigner{
			Stage:              signer.Stage,
			StageLabel:         labels[signer.Stage],
			Name:               signer.Name,
			Title:              signer.Title,
			SignedAt:           signer.SignedAt.Local().Format("02 Jan 2006 15:04 MST"),
			VerificationQRCode: signer.QRCode,
		})
	}
	return result
}

func indonesianDate(value string) string {
	parsedDate, err := time.Parse("2006-01-02", strings.TrimSpace(value))
	if err != nil {
		return strings.TrimSpace(value)
	}
	monthNames := [...]string{
		"", "Januari", "Februari", "Maret", "April", "Mei", "Juni",
		"Juli", "Agustus", "September", "Oktober", "November", "Desember",
	}
	return fmt.Sprintf("%d %s %d", parsedDate.Day(), monthNames[parsedDate.Month()], parsedDate.Year())
}

func renderTUG8TransactionPdf(
	ctx context.Context,
	tx *model.Transaction,
	docNumber string,
	signers []tug9SignatureVerification,
) ([]byte, error) {
	form, err := buildTUG8TransactionForm(tx, docNumber)
	if err != nil {
		return nil, err
	}
	for _, signer := range signers {
		pdfSigner := pdf.TUG8Signer{
			Name:               signer.Name,
			Title:              signer.Title,
			VerificationQRCode: signer.QRCode,
		}
		var destination *pdf.TUG8Signer
		switch signer.Stage {
		case "approval":
			destination = &form.Approval
		case "warehouse_head":
			destination = &form.WarehouseHead
		case "inspector":
			destination = &form.Inspector
		case "recipient":
			destination = &form.RecipientSign
		}
		if destination != nil {
			destination.Name = pdfSigner.Name
			destination.Title = pdfSigner.Title
			destination.VerificationQRCode = pdfSigner.VerificationQRCode
		}
	}
	return pdf.RenderTUG8Form(ctx, form)
}

func buildTUG8TransactionForm(tx *model.Transaction, docNumber string) (pdf.TUG8Form, error) {
	formValue := func(value *string) string {
		if value == nil {
			return ""
		}
		return strings.TrimSpace(*value)
	}
	var sourceWarehouse, destination string
	if tx.SourceWarehouse != nil {
		sourceWarehouse = strings.TrimSpace(tx.SourceWarehouse.Name)
	}
	if tx.TargetWarehouse != nil {
		destination = strings.TrimSpace(tx.TargetWarehouse.Name)
	}
	if sourceWarehouse == "" || destination == "" {
		return pdf.TUG8Form{}, fmt.Errorf("gudang asal dan tujuan wajib tersedia untuk PDF TUG-8")
	}

	form := pdf.TUG8Form{
		DocumentNumber:       docNumber,
		SourceWarehouse:      sourceWarehouse,
		DestinationWarehouse: destination,
		Work:                 formValue(tx.WorkName),
		RequestBasis:         formValue(tx.RequestReference),
		Recipient:            formValue(tx.RecipientName),
		Function:             formValue(tx.FunctionName),
		Date:                 tx.TransactionDate,
	}
	signatureImage := func(reference *string) string {
		if reference == nil {
			return ""
		}
		return storage.LocalPath(*reference)
	}
	form.Approval.ImagePath = signatureImage(tx.SigApprovalURL)
	form.WarehouseHead.ImagePath = signatureImage(tx.SigWarehouseHeadURL)
	form.Inspector.ImagePath = signatureImage(tx.SigInspectorURL)
	form.Verification.ImagePath = signatureImage(tx.SigVerificationURL)
	form.RecipientSign.ImagePath = signatureImage(tx.SigRecipientURL)

	form.Items = make([]pdf.TUG8Item, 0, len(tx.Items))
	var total float64
	for _, item := range tx.Items {
		code, name, unitOfMeasure := "", "", ""
		if item.Item != nil {
			code = item.Item.ItemCode
			name = item.Item.Name
			unitOfMeasure = item.Item.UnitOfMeasure
		}
		amount := item.TotalPrice
		if amount == 0 && item.UnitPrice != 0 {
			amount = item.Quantity * item.UnitPrice
		}
		total += amount

		remark := strings.TrimSpace(item.Condition)
		if item.Remarks != nil && strings.TrimSpace(*item.Remarks) != "" {
			if remark != "" {
				remark += " - "
			}
			remark += strings.TrimSpace(*item.Remarks)
		}
		form.Items = append(form.Items, pdf.TUG8Item{
			Quantity: item.Quantity,
			Unit:     unitOfMeasure,
			Name:     name,
			Code:     code,
			Amount:   amount,
			Remark:   remark,
		})
	}
	form.Total = total
	form.Approval.Name = formValue(tx.KnownByName)
	form.Approval.Title = tug9ApprovalTitle(formValue(tx.KnownByTitle), destination)
	form.Inspector.Name = formValue(tx.InspectorName)
	form.RecipientSign.Name = formValue(tx.RecipientName)
	return form, nil
}

func buildTUG9TransactionForm(tx *model.Transaction, docNumber string) (pdf.TUG9Form, error) {
	formValue := func(value *string) string {
		if value == nil {
			return ""
		}
		return strings.TrimSpace(*value)
	}
	var sourceWarehouse string
	if tx.SourceWarehouse != nil {
		sourceWarehouse = strings.TrimSpace(tx.SourceWarehouse.Name)
	}
	unit := ""
	if tx.TargetUnit != nil {
		unit = strings.TrimSpace(tx.TargetUnit.UnitName)
	}
	if unit == "" && tx.TargetWarehouse != nil {
		unit = strings.TrimSpace(tx.TargetWarehouse.Name)
	}

	form := pdf.TUG9Form{
		DocumentNumber: docNumber,
		UnitRegion:     sourceWarehouse,
		Unit:           unit,
		Work:           formValue(tx.WorkName),
		RequestBasis:   formValue(tx.RequestReference),
		Recipient:      formValue(tx.RecipientName),
		Function:       formValue(tx.FunctionName),
		Date:           tx.TransactionDate,
	}

	form.Items = make([]pdf.TUG9Item, 0, len(tx.Items))
	var total float64
	for _, item := range tx.Items {
		code, name, unitOfMeasure := "", "", ""
		if item.Item != nil {
			code = item.Item.ItemCode
			name = item.Item.Name
			unitOfMeasure = item.Item.UnitOfMeasure
		}

		amount := item.TotalPrice
		if amount == 0 && item.UnitPrice != 0 {
			amount = item.Quantity * item.UnitPrice
		}
		total += amount

		remark := strings.TrimSpace(item.Condition)
		if item.Remarks != nil && strings.TrimSpace(*item.Remarks) != "" {
			if remark != "" {
				remark += " - "
			}
			remark += strings.TrimSpace(*item.Remarks)
		}

		form.Items = append(form.Items, pdf.TUG9Item{
			Quantity: item.Quantity,
			Unit:     unitOfMeasure,
			Name:     name,
			Code:     code,
			Amount:   amount,
			Remark:   remark,
		})
	}
	form.Total = total

	form.Approval.Name = formValue(tx.KnownByName)
	form.Approval.Title = tug9ApprovalTitle(formValue(tx.KnownByTitle), unit)
	form.Verification.Name = formValue(tx.KnownByName)
	form.Inspector.Name = formValue(tx.InspectorName)
	form.RecipientSign.Name = formValue(tx.RecipientName)
	return form, nil
}

func tug9ApprovalTitle(title, unit string) string {
	title = strings.TrimSpace(title)
	unit = strings.TrimSpace(unit)
	if title == "" {
		title = "Manager"
	}
	if unit == "" || strings.Contains(strings.ToLower(title), strings.ToLower(unit)) {
		if title == "Manager" {
			return "Manager Unit"
		}
		return title
	}
	if strings.HasPrefix(strings.ToLower(title), "manager") {
		if strings.HasPrefix(strings.ToLower(unit), "unit ") {
			return "Manager " + unit
		}
		return "Manager Unit Layanan " + unit
	}
	return title
}

const (
	tug34ManagerCompanyName = "PT PLN Services Kalimantan 2"
	tug34DefaultManagerName = "Andrian Hadi Pramono"
)

func tug34ManagerName(tx *model.Transaction) string {
	if tx != nil && tx.KnownByName != nil {
		if name := strings.TrimSpace(*tx.KnownByName); name != "" {
			return name
		}
	}
	return tug34DefaultManagerName
}

func tug34ManagerTitle(tx *model.Transaction) string {
	if tx != nil && tx.KnownByTitle != nil {
		if title := strings.TrimSpace(*tx.KnownByTitle); title != "" &&
			!strings.Contains(strings.ToLower(title), "nusa daya") &&
			!strings.Contains(strings.ToLower(title), "pelaksana kalimantan") {
			return title
		}
	}
	return tug34ManagerCompanyName
}

// warehouseName dan unitName membantu menyusun meta PDF.
func warehouseName(w *model.Warehouse) string {
	if w == nil || strings.TrimSpace(w.Name) == "" {
		return "-"
	}
	return w.Name
}

func unitName(u *model.OperationalUnit) string {
	if u == nil || strings.TrimSpace(u.UnitName) == "" {
		return "-"
	}
	return u.UnitName
}

// formatAmount memformat angka dengan dua desimal dan pemisah ribuan.
func formatAmount(value float64) string {
	raw := fmt.Sprintf("%.2f", value)
	parts := strings.SplitN(raw, ".", 2)
	integer := parts[0]
	negative := strings.HasPrefix(integer, "-")
	if negative {
		integer = strings.TrimPrefix(integer, "-")
	}
	var builder strings.Builder
	for idx, digit := range integer {
		if idx > 0 && (len(integer)-idx)%3 == 0 {
			builder.WriteByte('.')
		}
		builder.WriteRune(digit)
	}
	out := builder.String() + "," + parts[1]
	if negative {
		out = "-" + out
	}
	return out
}
