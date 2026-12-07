package handler

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"letsgo-backend-go/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
)

// ---------------------------------------------------------------------------
// GET /api/transactions/export-xlsx
// ---------------------------------------------------------------------------

// ExportTransactionsXlsx menangani ekspor daftar transaksi ke Excel.
func (h *TransactionHandler) ExportTransactionsXlsx(c *gin.Context) {
	docType := strings.TrimSpace(c.Query("doc_type"))
	status := strings.TrimSpace(c.Query("status"))
	startDate := strings.TrimSpace(c.Query("start_date"))
	endDate := strings.TrimSpace(c.Query("end_date"))
	search := sanitizeSearchTerm(c.Query("q"))
	warehouseID := c.Query("warehouse_id")

	query := h.db.Model(&model.Transaction{}).
		Preload("SourceWarehouse").
		Preload("TargetWarehouse").
		Preload("TargetUnit").
		Preload("Items.Item")

	if docType != "" {
		query = query.Where("doc_type = ?", docType)
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}
	if startDate != "" {
		query = query.Where("transaction_date >= ?", startDate)
	}
	if endDate != "" {
		query = query.Where("transaction_date <= ?", endDate)
	}
	if search != "" {
		s := "%" + search + "%"
		query = query.Where(
			"COALESCE(doc_number,'') ILIKE ? OR COALESCE(recipient_name,'') ILIKE ? OR COALESCE(work_name,'') ILIKE ?",
			s, s, s,
		)
	}
	if warehouseID != "" {
		query = query.Where("(source_warehouse_id = ? OR target_warehouse_id = ?)", warehouseID, warehouseID)
	}

	var list []model.Transaction
	if err := query.Order("transaction_date DESC").Find(&list).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}

	f := excelize.NewFile()
	sheet := "Data Transaksi"
	f.SetSheetName("Sheet1", sheet)

	headers := []string{
		"No", "No Dokumen", "Tanggal", "Jenis Dokumen", "Status", "Gudang Asal",
		"Gudang Tujuan", "Penerima / Pemohon", "Pekerjaan / Mitra", "Kode Barang",
		"Nama Material", "Jumlah", "Satuan", "Harga Satuan", "Total Nilai",
	}
	for colIdx, header := range headers {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 1)
		f.SetCellValue(sheet, cell, header)
	}

	row := 2
	seq := 1
	for _, tx := range list {
		docNumber := "-"
		if tx.DocNumber != nil && *tx.DocNumber != "" {
			docNumber = *tx.DocNumber
		}
		recipient := "-"
		if tx.RecipientName != nil && *tx.RecipientName != "" {
			recipient = *tx.RecipientName
		}
		work := "-"
		if tx.WorkName != nil && *tx.WorkName != "" {
			work = *tx.WorkName
		}
		source := warehouseName(tx.SourceWarehouse)
		target := warehouseName(tx.TargetWarehouse)

		if len(tx.Items) == 0 {
			values := []interface{}{
				seq, docNumber, tx.TransactionDate, tx.DocType, tx.Status,
				source, target, recipient, work, "-", "-", 0, "-", 0, 0,
			}
			for colIdx, value := range values {
				cell, _ := excelize.CoordinatesToCellName(colIdx+1, row)
				f.SetCellValue(sheet, cell, value)
			}
			row++
			seq++
			continue
		}

		for _, item := range tx.Items {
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
			values := []interface{}{
				seq, docNumber, tx.TransactionDate, tx.DocType, tx.Status,
				source, target, recipient, work, code, name,
				item.Quantity, uom, item.UnitPrice, item.TotalPrice,
			}
			for colIdx, value := range values {
				cell, _ := excelize.CoordinatesToCellName(colIdx+1, row)
				f.SetCellValue(sheet, cell, value)
			}
			row++
			seq++
		}
	}

	name := docType
	if name == "" {
		name = "Semua"
	}

	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=Monitoring_Transaksi_%s_%d.xlsx", name, time.Now().Unix()))
	_ = f.Write(c.Writer)
}
