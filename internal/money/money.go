// Package money converts between typed amounts ("12.50") and integer minor
// units (1250), and formats amounts for chat messages.
package money

import (
	"errors"
	"strconv"
	"strings"
)

// Digits returns how many minor-unit digits a currency uses (ISO 4217).
// Most use 2; a few use 0 or 3.
func Digits(currency string) int {
	switch strings.ToUpper(currency) {
	case "BIF", "CLP", "DJF", "GNF", "ISK", "JPY", "KMF", "KRW", "PYG",
		"RWF", "UGX", "UYI", "VND", "VUV", "XAF", "XOF", "XPF":
		return 0
	case "BHD", "IQD", "JOD", "KWD", "LYD", "OMR", "TND":
		return 3
	default:
		return 2
	}
}

// ErrInvalid means the text is not a positive amount for the currency.
var ErrInvalid = errors.New("not a valid amount")

// Parse turns "1,234.5" into 123450 for a 2-digit currency. It accepts
// thousands separators and spaces, rejects signs and too many decimals.
func Parse(text, currency string) (int64, error) {
	t := strings.NewReplacer(",", "", " ", "", "_", "").Replace(strings.TrimSpace(text))
	digits := Digits(currency)
	whole, frac, _ := strings.Cut(t, ".")
	if whole == "" && frac == "" {
		return 0, ErrInvalid
	}
	if whole == "" {
		whole = "0" // ".5" means 0.5
	}
	if !allDigits(whole) || !allDigits(frac) {
		return 0, ErrInvalid
	}
	if len(frac) > digits {
		return 0, ErrInvalid
	}
	frac += strings.Repeat("0", digits-len(frac))
	n, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil || n <= 0 || len(whole) > 15 {
		return 0, ErrInvalid
	}
	return n, nil
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

var symbols = map[string]string{"USD": "$", "EUR": "€", "GBP": "£", "JPY": "¥", "INR": "₹", "THB": "฿"}

// Format writes an amount with grouping and the currency, e.g. "$1,234.50"
// or "1,234.50 MMK". Negative amounts get a leading minus sign (−).
func Format(minor int64, currency string) string {
	sign := ""
	if minor < 0 {
		sign, minor = "−", -minor
	}
	digits := Digits(currency)
	s := strconv.FormatInt(minor, 10)
	if len(s) <= digits {
		s = strings.Repeat("0", digits-len(s)+1) + s
	}
	whole, frac := s[:len(s)-digits], s[len(s)-digits:]
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	num := b.String()
	if digits > 0 {
		num += "." + frac
	}
	if sym, ok := symbols[strings.ToUpper(currency)]; ok {
		return sign + sym + num
	}
	return sign + num + " " + strings.ToUpper(currency)
}
