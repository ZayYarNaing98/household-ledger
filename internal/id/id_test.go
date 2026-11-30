package id

import (
	"strings"
	"testing"
	"time"
)

func TestNewFormat(t *testing.T) {
	got := New("tx")
	if !strings.HasPrefix(got, "tx_") {
		t.Fatalf("missing prefix: %q", got)
	}
	if len(got) != len("tx_")+26 {
		t.Fatalf("want 26 chars after prefix, got %q", got)
	}
}

func TestSortableByTime(t *testing.T) {
	earlier := newULID(time.UnixMilli(1_700_000_000_000))
	later := newULID(time.UnixMilli(1_700_000_000_001))
	if earlier >= later {
		t.Fatalf("expected %s < %s", earlier, later)
	}
}

func TestUnique(t *testing.T) {
	seen := make(map[string]bool)
	for range 10_000 {
		v := New("x")
		if seen[v] {
			t.Fatalf("duplicate id %s", v)
		}
		seen[v] = true
	}
}
