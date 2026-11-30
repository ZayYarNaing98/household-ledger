package money

import "testing"

func TestParse(t *testing.T) {
	tests := []struct {
		text, currency string
		want           int64
		ok             bool
	}{
		{"12.50", "USD", 1250, true},
		{"12.5", "USD", 1250, true},
		{"12", "USD", 1200, true},
		{".5", "USD", 50, true},
		{"1,234.56", "USD", 123456, true},
		{" 3500 ", "USD", 350000, true},
		{"500", "JPY", 500, true},
		{"1.234", "KWD", 1234, true},
		{"12.345", "USD", 0, false}, // too many decimals
		{"12.5", "JPY", 0, false},   // JPY has no decimals
		{"-5", "USD", 0, false},
		{"0", "USD", 0, false},
		{"abc", "USD", 0, false},
		{"", "USD", 0, false},
		{"1.2.3", "USD", 0, false},
	}
	for _, tt := range tests {
		got, err := Parse(tt.text, tt.currency)
		if tt.ok && (err != nil || got != tt.want) {
			t.Errorf("Parse(%q, %s) = %d, %v; want %d", tt.text, tt.currency, got, err, tt.want)
		}
		if !tt.ok && err == nil {
			t.Errorf("Parse(%q, %s) = %d; want error", tt.text, tt.currency, got)
		}
	}
}

func TestFormat(t *testing.T) {
	tests := []struct {
		minor    int64
		currency string
		want     string
	}{
		{4500, "USD", "$45.00"},
		{-4500, "USD", "−$45.00"},
		{123456789, "USD", "$1,234,567.89"},
		{5, "USD", "$0.05"},
		{0, "USD", "$0.00"},
		{1500, "JPY", "¥1,500"},
		{250000, "MMK", "2,500.00 MMK"},
	}
	for _, tt := range tests {
		if got := Format(tt.minor, tt.currency); got != tt.want {
			t.Errorf("Format(%d, %s) = %q, want %q", tt.minor, tt.currency, got, tt.want)
		}
	}
}
