package read

import (
	"os"
	"testing"

	"poster/internal/consts"
	"poster/internal/utils"
)

// BenchmarkFile сравнивает чтение с переиспользуемым буфером с чтением os.ReadFile,
// а также измеряет цену разового выделения буфера под файл.
func BenchmarkFile(b *testing.B) {
	sizes := []struct {
		name string
		size int
	}{
		{name: "1KB", size: consts.KB},
		{name: "64KB", size: 64 * consts.KB},
		{name: "1MB", size: consts.MB},
		{name: "10MB", size: 10 * consts.MB},
	}

	dir := b.TempDir()
	paths := make(map[string]string, len(sizes))
	for _, s := range sizes {
		path, err := utils.MakeFileInDir(dir, s.name+".json", s.size)
		if err != nil {
			b.Fatal(err)
		}
		paths[s.name] = path
	}

	b.Run("reused-buffer", func(b *testing.B) {
		for _, s := range sizes {
			path := paths[s.name]

			b.Run(s.name, func(b *testing.B) {
				buf := make([]byte, 0, InitCapacity) // начальный буфер воркера

				b.ReportAllocs()
				b.SetBytes(int64(s.size))
				b.ResetTimer()

				for b.Loop() {
					data, size, err := File(path, &buf)
					if err != nil {
						b.Fatalf("readFile: %v", err)
					}
					if uint64(len(data)) != size {
						b.Fatalf("прочитано %d байт из %d", len(data), size)
					}
				}
			})
		}
	})

	b.Run("os-read-file", func(b *testing.B) {
		for _, s := range sizes {
			path := paths[s.name]

			b.Run(s.name, func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(s.size))
				b.ResetTimer()

				for b.Loop() {
					data, err := os.ReadFile(path)
					if err != nil {
						b.Fatalf("os.ReadFile: %v", err)
					}
					if len(data) != s.size {
						b.Fatalf("прочитано %d байт из %d", len(data), s.size)
					}
				}
			})
		}
	})

	// Буфер пустой перед каждым чтением: измеряется выделение памяти под размер файла,
	// которое воркер платит один раз на росте буфера.
	b.Run("buffer-alloc", func(b *testing.B) {
		for _, s := range sizes {
			path := paths[s.name]

			b.Run(s.name, func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(s.size))
				b.ResetTimer()

				for b.Loop() {
					buf := make([]byte, 0, 512)
					if _, _, err := File(path, &buf); err != nil {
						b.Fatalf("readFile: %v", err)
					}
				}
			})
		}
	})

	b.Run("parallel", func(b *testing.B) {
		const size = 1 << 20
		path := paths["1MB"]

		b.ReportAllocs()
		b.SetBytes(size)

		b.RunParallel(func(pb *testing.PB) {
			buf := make([]byte, 0, InitCapacity)

			for pb.Next() {
				if _, _, err := File(path, &buf); err != nil {
					b.Fatalf("readFile: %v", err)
				}
			}
		})
	})
}

// BenchmarkUp - измеряет расчет новой емкости буфера.
func BenchmarkUp(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if got := growUp(32*consts.KB, 64*consts.KB, 2); got != 64*consts.KB {
			b.Fatalf("Up = %d", got)
		}
	}
}
