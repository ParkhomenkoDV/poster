package write

import (
	"bytes"
	"testing"

	"poster/internal/config"
	"poster/internal/consts"
	"poster/internal/utils"
)

// BenchmarkWrite измеряет запись ответа в файловый режим json: сериализация с диска.
func BenchmarkWrite(b *testing.B) {
	dir := b.TempDir()
	w := New(dir)

	body, err := utils.MakeJSONWithSize(4 * consts.KB)
	if err != nil {
		b.Fatal(err)
	}
	buf := &Buffers{}

	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	b.ResetTimer()

	for b.Loop() {
		if err := Write(config.FormatJSON, false, &w, "bench.json", 200, body, buf); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkAppendJSONLine измеряет сборку строки jsonl без дискового ввода-вывода.
func BenchmarkAppendJSONLine(b *testing.B) {
	body, err := utils.MakeJSONWithSize(4 * consts.KB)
	if err != nil {
		b.Fatal(err)
	}
	dst := &bytes.Buffer{}

	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	b.ResetTimer()

	for b.Loop() {
		dst.Reset()
		appendJSONLine(dst, "bench.json", 200, body)
	}
}
