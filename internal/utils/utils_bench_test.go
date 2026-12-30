package utils

import (
	"testing"

	"poster/internal/consts"
)

// BenchmarkMakeFileInDir измеряет создание файла заданного размера на диске.
func BenchmarkMakeFileInDir(b *testing.B) {
	dir := b.TempDir()

	sizes := []struct {
		name string
		size int
	}{
		{name: "1KB", size: consts.KB},
		{name: "64KB", size: 64 * consts.KB},
	}

	for _, s := range sizes {
		b.Run(s.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()

			for b.Loop() {
				if _, err := MakeFileInDir(dir, "bench.json", s.size); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
