package write

import (
	"testing"

	"poster/internal/config"
	"poster/internal/consts"
	"poster/internal/utils"
)

// BenchmarkWrite измеряет запись ответа в файловый режим json: сериализация с диска.
func BenchmarkWrite(b *testing.B) {
	dir := b.TempDir()

	body, err := utils.MakeJSONWithSize(4 * consts.KB)
	if err != nil {
		b.Fatal(err)
	}
	buf := &Buffers{}

	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	b.ResetTimer()

	for b.Loop() {
		if err := Write(config.Config{Res: dir, Flags: config.Flags{Indent: false}}, "bench.json", 200, body, buf); err != nil {
			b.Fatal(err)
		}
	}
}
