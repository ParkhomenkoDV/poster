package grow

import (
	"poster/internal/consts"
	"testing"
)

// BenchmarkUp - измеряет расчет новой емкости буфера.
func BenchmarkUp(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if got := Up(32*consts.KB, 64*consts.KB, 2); got != 64*consts.KB {
			b.Fatalf("Up = %d", got)
		}
	}
}
