// Package export writes registers as CSV and XLSX files (backlog G-17).
package export

import (
	"encoding/csv"
	"io"
	"strings"
	"time"
)

// Table is a register: a header row and data rows. A cell is a string, a
// number (int, int64 or float64), a bool, a time.Time or nil.
type Table struct {
	Name    string
	Columns []string
	Rows    [][]any
}

// Add appends a row.
func (t *Table) Add(cells ...any) { t.Rows = append(t.Rows, cells) }

// Text returns a cell as text.
func Text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "Yes"
		}
		return "No"
	case int:
		return itoa(int64(x))
	case int64:
		return itoa(x)
	case float64:
		return ftoa(x)
	case time.Time:
		if x.IsZero() {
			return ""
		}
		return x.UTC().Format("2006-01-02 15:04")
	}
	return ""
}

// WriteCSV writes the table as CSV with a byte order mark, so Excel reads
// it as UTF-8. Text that a spreadsheet would run as a formula is quoted.
func WriteCSV(w io.Writer, t Table) error {
	if _, err := io.WriteString(w, "\xef\xbb\xbf"); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(t.Columns); err != nil {
		return err
	}
	rec := make([]string, len(t.Columns))
	for _, row := range t.Rows {
		for i := range rec {
			rec[i] = ""
			if i < len(row) {
				rec[i] = Text(row[i])
				if _, isText := row[i].(string); isText {
					rec[i] = SafeText(rec[i])
				}
			}
		}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// SafeText stops spreadsheet programs from running cell text as a formula.
func SafeText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
