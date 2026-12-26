package httpx

import (
	"encoding/csv"
	"fmt"
	"strings"
)

// CSV streams a spreadsheet. Cells that a spreadsheet program would run as a
// formula are quoted, because names and notes are typed by strangers.
func (c *Context) CSV(name string, header []string, rows [][]string) error {
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name+".csv"))
	c.Header("Cache-Control", "no-store")
	if _, err := c.Writer.WriteString("\ufeff"); err != nil { // Excel needs the mark to read UTF-8
		return err
	}
	w := csv.NewWriter(c.Writer)
	for i := range header {
		header[i] = c.T(header[i])
	}
	if err := w.Write(header); err != nil {
		return err
	}
	for _, r := range rows {
		for i, v := range r {
			if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
				r[i] = "'" + v
			}
		}
		if err := w.Write(r); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}
