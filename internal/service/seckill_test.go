package service

import (
	"strings"
	"testing"
)

func TestNewOrderNo(t *testing.T) {
	seen := make(map[string]struct{}, 1000)
	for i := 0; i < 1000; i++ {
		no := newOrderNo()
		if !strings.HasPrefix(no, "SK") {
			t.Fatalf("order no %q missing SK prefix", no)
		}
		if len(no) != 34 { // 2 + 32 hex chars
			t.Fatalf("order no %q has length %d, want 34", no, len(no))
		}
		if _, exists := seen[no]; exists {
			t.Fatalf("duplicate order no %q", no)
		}
		seen[no] = struct{}{}
	}
}
