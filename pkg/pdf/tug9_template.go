package pdf

import (
	"encoding/csv"
	"io"
	"os"
	"strings"
)

// RenderTUG9FromCSV reads a CSV template that defines the column headers and layout for
// TUG‑9 laporan, then renders the supplied Document data using the generic Render
// implementation. The CSV file (e.g. "backend-go/templates/tug9_template.csv") is
// expected to contain a header row that includes the column titles such as "No.",
// "Banyaknya", "Satuan", "Nama Barang / Spare Part", etc. Empty rows before the
// header are ignored.
func RenderTUG9FromCSV(csvPath string, doc Document) ([]byte, error) {
	f, err := os.Open(csvPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	r := csv.NewReader(f)
	// The CSV in the repository uses Windows line endings and many empty columns.
	// Trim spaces and ignore rows that are completely empty.
	var headers []string
	var rows [][]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		// Clean up each cell: trim spaces and remove carriage returns.
		for i, v := range rec {
			rec[i] = strings.TrimSpace(strings.Trim(v, "\r"))
		}
		// Detect header row – we look for the first cell containing "No.".
		if headers == nil && len(rec) > 0 && strings.Contains(rec[0], "No.") {
			headers = rec
			continue
		}
		// After header is found, treat non‑empty rows as data rows.
		if headers != nil {
			// Skip rows that are entirely empty.
			empty := true
			for _, v := range rec {
				if v != "" {
					empty = false
					break
				}
			}
			if !empty {
				rows = append(rows, rec)
			}
		}
	}
	if headers == nil {
		return nil, io.ErrUnexpectedEOF
	}

	// Build columns from header names.
	cols := make([]Column, len(headers))
	// Distribute width equally; callers can adjust if needed.
	width := 1.0 / float64(len(headers))
	for i, h := range headers {
		cols[i] = Column{Header: h, Width: width, Align: "left"}
		// Simple heuristic: right‑align numeric columns.
		lower := strings.ToLower(h)
		if strings.Contains(lower, "no.") || strings.Contains(lower, "banyaknya") || strings.Contains(lower, "jumlah uang") || strings.Contains(lower, "jumlah") {
			cols[i].Align = "right"
		}
	}

	// Populate Document fields.
	doc.Columns = cols
	doc.Rows = rows
	// Use generic Render to produce PDF.
	return Render(doc)
}
