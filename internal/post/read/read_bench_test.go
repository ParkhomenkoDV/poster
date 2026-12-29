package read

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"poster/internal/consts"
)

// makeFileInDir создаёт файл заданного размера и возвращает путь к нему.
func makeFileInDir(tb testing.TB, dir, name string, size int) string {
	tb.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), size), 0644); err != nil {
		tb.Fatalf("создание %s: %v", name, err)
	}

	return path
}

// BenchmarkReadFile сравнивает чтение с переиспользуемым буфером с чтением os.ReadFile,
// а также измеряет цену разового выделения буфера под файл.
func BenchmarkReadFile(b *testing.B) {
	sizes := []struct {
		name string
		size int
	}{
		{name: "1KB", size: consts.KB},
		{name: "64KB", size: 64 * consts.KB},
		{name: "1MB", size: 1 << 20},
		{name: "10MB", size: 10 << 20},
	}

	dir := b.TempDir()
	paths := make(map[string]string, len(sizes))
	for _, s := range sizes {
		paths[s.name] = makeFileInDir(b, dir, s.name+".json", s.size)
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
