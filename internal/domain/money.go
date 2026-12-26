package domain

import (
	"math"
	"strconv"
	"strings"
)

// Amounts are always stored as int64 minor units (cents, đồng...) plus an ISO
// currency code. Floats never touch the database.

type currencyFormat struct {
	Decimals int
	Symbol   string
	Suffix   bool
}

var currencyFormats = map[string]currencyFormat{
	"USD": {2, "$", false}, "EUR": {2, "€", false}, "GBP": {2, "£", false},
	"AUD": {2, "A$", false}, "CAD": {2, "CA$", false}, "SGD": {2, "S$", false},
	"JPY": {0, "¥", false}, "KRW": {0, "₩", false}, "VND": {0, "₫", true},
}

// Currency is an admin-managed currency with its exchange rate.
type Currency struct {
	Code      string  `gorm:"primaryKey;size:3"`
	Name      string  `gorm:"not null"`
	RateToUSD float64 `gorm:"not null"` // value of 1 major unit in USD
	MinPrice  int64   `gorm:"not null"`
	MinPayout int64   `gorm:"not null"`
	Active    bool    `gorm:"not null"`
}

func Decimals(code string) int {
	if f, ok := currencyFormats[code]; ok {
		return f.Decimals
	}
	return 2
}

// IsSupportedCurrency reports whether the code can be formatted and parsed.
func IsSupportedCurrency(code string) bool { _, ok := currencyFormats[code]; return ok }

// FormatMoney renders minor units, e.g. 1250 USD -> "$12.50", 50000 VND -> "50.000 ₫".
func FormatMoney(amount int64, code string) string {
	f, ok := currencyFormats[code]
	if !ok {
		f = currencyFormat{2, code + " ", false}
	}
	sign := ""
	if amount < 0 {
		sign, amount = "-", -amount
	}
	scale := int64(math.Pow10(f.Decimals))
	thousands, point := ",", "."
	if f.Suffix {
		thousands, point = ".", ","
	}
	s := groupDigits(amount/scale, thousands)
	if f.Decimals > 0 {
		frac := strconv.FormatInt(amount%scale, 10)
		s += point + strings.Repeat("0", f.Decimals-len(frac)) + frac
	}
	if f.Suffix {
		return sign + s + " " + f.Symbol
	}
	return sign + f.Symbol + s
}

// MoneyInput renders minor units as a plain decimal for form inputs.
func MoneyInput(amount int64, code string) string {
	d := Decimals(code)
	return strconv.FormatFloat(float64(amount)/math.Pow10(d), 'f', d, 64)
}

// ParseMoney converts a decimal typed by a user to minor units.
func ParseMoney(s, code string) (int64, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, " ", ""))
	if s == "" {
		return 0, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || v < 0 || v > 1e10 {
		return 0, Invalid("Số tiền không hợp lệ")
	}
	return int64(math.Round(v * math.Pow10(Decimals(code)))), nil
}

// Percent applies a whole percentage with half-up rounding.
func Percent(amount int64, pct int) int64 { return Bps(amount, pct*100) }

// Bps applies basis points (1% = 100 bps) with half-up rounding.
func Bps(amount int64, bps int) int64 { return (amount*int64(bps) + 5000) / 10000 }

func groupDigits(n int64, sep string) string {
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteString(sep)
		}
		b.WriteRune(r)
	}
	return b.String()
}
