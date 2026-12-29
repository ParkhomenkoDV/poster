package manager

import (
	"os"
	"path/filepath"
	"poster/internal/config"
	"poster/internal/consts"
	"strings"
	"testing"
)

// benchPayload собирает валидный JSON длиной ровно size байт.
func benchPayload(tb testing.TB, size int) []byte {
	tb.Helper()

	const envelope = `{"data":""}`
	if size <= len(envelope) {
		tb.Fatalf("размер %d меньше служебной обёртки %d байт", size, len(envelope))
	}

	return []byte(`{"data":"` + strings.Repeat("a", size-len(envelope)) + `"}`)
}

// benchJSONFile создаёт файл запроса заданного размера: содержимое — валидный JSON, иначе
// конвейер отбраковывает файл ещё до отправки запроса.
func benchJSONFile(tb testing.TB, dir, name string, size int) string {
	tb.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, benchPayload(tb, size), 0644); err != nil {
		tb.Fatalf("создание %s: %v", name, err)
	}

	return path
}

// benchSink создаёт сток общего файла в dir; для режима без FormatJSONL писатель не
// запускается — как в Post. Закрытие регистрируется на завершение бенчмарка.
func benchSink(tb testing.TB, dir string, format config.Format, workers uint64) (*writer, *buffers) {
	tb.Helper()

	sink := &writer{dir: dir}
	if format&config.FormatJSONL != 0 {
		sink.start(workers)
	}
	buf := &buffers{encode: make([]byte, 0, 8*consts.KB)}

	tb.Cleanup(func() {
		sink.flush(buf)
		if err := sink.close(); err != nil {
			tb.Errorf("закрытие %s: %v", jsonlName, err)
		}
	})

	return sink, buf
}
