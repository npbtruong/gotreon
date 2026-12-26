package httpx

import (
	"mime/multipart"
	"strconv"
	"strings"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/view"
)

// Short readers for forms and query strings. Services validate the values, so a
// malformed number simply becomes zero here.

func (c *Context) Str(k string) string { return strings.TrimSpace(c.PostForm(k)) }
func (c *Context) Q(k string) string   { return strings.TrimSpace(c.Query(k)) }
func (c *Context) On(k string) bool {
	v := c.PostForm(k)
	return v == "on" || v == "true" || v == "1"
}
func (c *Context) Num(k string) int    { n, _ := strconv.Atoi(c.Str(k)); return n }
func (c *Context) I64(k string) int64  { n, _ := strconv.ParseInt(c.Str(k), 10, 64); return n }
func (c *Context) QInt(k string) int64 { n, _ := strconv.ParseInt(c.Q(k), 10, 64); return n }
func (c *Context) PageNum() int        { return max(1, int(c.QInt("page"))) }
func (c *Context) Strs(k string) []string {
	out := []string{}
	for _, v := range c.PostFormArray(k) {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func (c *Context) IDs(k string) []int64 {
	out := []int64{}
	for _, v := range c.Strs(k) {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// OptID returns nil when the field is empty or zero.
func (c *Context) OptID(k string) *int64 {
	if n := c.I64(k); n != 0 {
		return &n
	}
	return nil
}

// Money reads a decimal amount in a currency.
func (c *Context) Money(k, currency string) (int64, error) {
	n, err := domain.ParseMoney(c.Str(k), currency)
	if err != nil {
		return 0, domain.InvalidField(k, err.Error())
	}
	return n, nil
}

// Time reads a date or datetime-local input in the display zone.
func (c *Context) Time(k string) *time.Time {
	v := c.Str(k)
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", time.DateOnly} {
		if t, err := time.ParseInLocation(layout, v, view.Zone()); err == nil {
			return domain.Ptr(t.UTC())
		}
	}
	return nil
}

// File returns an uploaded file, or nil when none was chosen.
func (c *Context) File(k string) (*multipart.FileHeader, error) {
	f, err := c.FormFile(k)
	if err == nil {
		return f, nil
	}
	if strings.Contains(err.Error(), "too large") {
		return nil, domain.InvalidField(k, "Tệp tải lên quá lớn")
	}
	return nil, nil
}

// ID reads a numeric path parameter; 0 never matches a row.
func (c *Context) ID(k string) int64 { n, _ := strconv.ParseInt(c.Param(k), 10, 64); return n }
