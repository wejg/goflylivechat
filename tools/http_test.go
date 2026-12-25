package tools

import "testing"

func TestIsMobile(t *testing.T) {
	if !IsMobile("Mozilla/5.0 (iPHONE)") || !IsMobile("Opera Mini") || IsMobile("Mozilla/5.0 (Macintosh)") || IsMobile("") {
		t.Fatal("unexpected mobile detection")
	}
}

func BenchmarkIsMobile(b *testing.B) {
	for i := 0; i < b.N; i++ {
		IsMobile("Mozilla/5.0 (Linux; Android 14)")
	}
}
