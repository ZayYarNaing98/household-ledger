package postgres

import "testing"

func TestNumberPlaceholders(t *testing.T) {
	tests := []struct{ in, want string }{
		{"SELECT 1", "SELECT 1"},
		{"SELECT a FROM t WHERE b = ? AND c = ?", "SELECT a FROM t WHERE b = $1 AND c = $2"},
		{"INSERT INTO t VALUES (?, NULLIF(?, ''), ?)", "INSERT INTO t VALUES ($1, NULLIF($2, ''), $3)"},
		{"SELECT 'why?' WHERE a = ?", "SELECT 'why?' WHERE a = $1"},
	}
	for _, tt := range tests {
		if got := numberPlaceholders(tt.in); got != tt.want {
			t.Errorf("numberPlaceholders(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestCleanText(t *testing.T) {
	if got := cleanText("a\x00b\xffc ☕"); got != "a�b�c ☕" {
		t.Errorf("got %q", got)
	}
}
