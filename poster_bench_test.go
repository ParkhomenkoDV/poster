package main

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ParkhomenkoDV/progress"

	"poster/internal/config"
)

// Имена под-бенчмарков — латиницей и без пробелов: их разбирают benchstat и фильтры -bench.

// benchFile создаёт файл заданного размера и возвращает путь к нему.
func benchFile(tb testing.TB, dir, name string, size int) string {
	tb.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), size), 0o644); err != nil {
		tb.Fatalf("создание %s: %v", name, err)
	}

	return path
}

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
	if err := os.WriteFile(path, benchPayload(tb, size), 0o644); err != nil {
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
		{name: "1KB", size: KB},
		{name: "64KB", size: 64 * KB},
		{name: "1MB", size: 1 << 20},
		{name: "10MB", size: 10 << 20},
	}

	dir := b.TempDir()
	paths := make(map[string]string, len(sizes))
	for _, s := range sizes {
		paths[s.name] = benchFile(b, dir, s.name+".json", s.size)
	}

	b.Run("reused-buffer", func(b *testing.B) {
		for _, s := range sizes {
			path := paths[s.name]

			b.Run(s.name, func(b *testing.B) {
				buf := make([]byte, 0, 32*KB) // начальный буфер воркера

				b.ReportAllocs()
				b.SetBytes(int64(s.size))
				b.ResetTimer()

				for b.Loop() {
					data, size, err := readFile(path, &buf)
					if err != nil {
						b.Fatalf("readFile: %v", err)
					}
					if int64(len(data)) != size {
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
					if _, _, err := readFile(path, &buf); err != nil {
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
			buf := make([]byte, 0, 32*KB)

			for pb.Next() {
				if _, _, err := readFile(path, &buf); err != nil {
					b.Fatalf("readFile: %v", err)
				}
			}
		})
	})
}

// BenchmarkSendRequest измеряет round-trip одного запроса через sendRequest; сервер отвечает эхом.
func BenchmarkSendRequest(b *testing.B) {
	sizes := []struct {
		name string
		size int
	}{
		{name: "small", size: 24},
		{name: "1KB", size: KB},
		{name: "10KB", size: 10 * KB},
		{name: "64KB", size: 64 * KB},
	}

	payloads := make(map[string][]byte, len(sizes))
	for _, s := range sizes {
		payloads[s.name] = benchPayload(b, s.size)
	}

	stub, _ := echoServer(b)
	ctx := b.Context()

	for _, s := range sizes {
		payload := payloads[s.name]

		b.Run(s.name, func(b *testing.B) {
			client := testClient(1)

			// Один запрос прогревает соединение, иначе первый замер включает handshake TCP.
			if _, _, err := sendRequest(ctx, client, stub.URL, payload); err != nil {
				b.Fatalf("прогрев соединения: %v", err)
			}

			b.ReportAllocs()
			b.SetBytes(int64(len(payload)))
			b.ResetTimer()

			for b.Loop() {
				if _, _, err := sendRequest(ctx, client, stub.URL, payload); err != nil {
					b.Fatalf("sendRequest: %v", err)
				}
			}
		})
	}
}

// BenchmarkSaveResponse измеряет запись ответа на диск в четырёх режимах формата.
// Директория своя у каждого режима, чтобы запись одного режима не мешала другому.
func BenchmarkSaveResponse(b *testing.B) {
	body := benchPayload(b, 8*KB)

	modes := []struct {
		name   string
		indent bool
		format string
	}{
		{name: "json", format: config.FormatJSON},
		{name: "json-indent", format: config.FormatJSON, indent: true},
		{name: "pb", format: config.FormatPB},
		{name: "pb-indent", format: config.FormatPB, indent: true},
	}

	for _, mode := range modes {
		b.Run(mode.name, func(b *testing.B) {
			dir := filepath.Join(b.TempDir(), mode.name)
			if err := os.Mkdir(dir, 0o755); err != nil {
				b.Fatal(err)
			}

			cfg := &config.Config{Format: mode.format, Indent: mode.indent}
			buf := make([]byte, 0, 8*KB)

			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			b.ResetTimer()

			for b.Loop() {
				if err := saveResponse(cfg, "response.json", dir, http.StatusOK, body, &buf); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkWork измеряет рабочий цикл воркера: чтение файла, запрос и сохранение ответа.
// Прогресс-бар не запускается, поэтому в замер попадает только обработка файла, а фан-аут
// задач остаётся за BenchmarkPost.
func BenchmarkWork(b *testing.B) {
	const requestSize = 4 * KB

	stub, _ := echoServer(b)

	reqDir := b.TempDir()
	file := benchJSONFile(b, reqDir, "request.json", requestSize)

	cfg := &config.Config{
		URL:     stub.URL,
		Req:     reqDir,
		Format:  config.FormatJSON,
		Timeout: 30,
	}

	bar := progress.New(time.Second, "bench", 50, uint64(b.N), false, false, false)

	b.Run("serial", func(b *testing.B) {
		b.SetBytes(requestSize)
		benchWork(b, cfg, bar, 1, file, b.TempDir())
	})

	b.Run("parallel", func(b *testing.B) {
		b.SetBytes(requestSize)
		benchWork(b, cfg, bar, runtime.NumCPU(), file, b.TempDir())
	})
}

// benchWork прогоняет b.N файлов через указанное число воркеров, потребляя по одному
// результату на итерацию.
func benchWork(b *testing.B, cfg *config.Config, bar *progress.Bar, workers int, file, respDir string) {
	b.Helper()

	ctx := b.Context()
	tasks := make(chan string)
	results := make(chan result, workers*8)

	var wg sync.WaitGroup

	client := testClient(workers)
	for range workers {
		wg.Add(1)
		go work(ctx, cfg, bar, client, respDir, tasks, results, &wg)
	}

	go func() {
		defer close(tasks)
		for range b.N {
			select {
			case tasks <- file:
			case <-ctx.Done():
				return
			}
		}
	}()

	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		select {
		case res := <-results:
			if res.err != nil {
				b.Fatalf("обработка файла %s: %v", res.fileName, res.err)
			}
		case <-ctx.Done():
			b.Fatal("контекст теста завершён до сбора результатов")
		}
	}

	b.StopTimer()
	wg.Wait()
}

// BenchmarkPost измеряет полный конвейер вместе с фан-аутом задач и сбором результатов.
func BenchmarkPost(b *testing.B) {
	sizes := []struct {
		name    string
		files   int
		workers int
	}{
		{name: "100files-1worker", files: 100, workers: 1},
		{name: "100files-cpu", files: 100, workers: runtime.NumCPU()},
		{name: "1000files-cpu", files: 1000, workers: runtime.NumCPU()},
	}

	const requestSize = 4 * KB

	stub, _ := echoServer(b)
	for _, s := range sizes {
		b.Run(s.name, func(b *testing.B) {
			reqDir := filepath.Join(b.TempDir(), "requests")
			respDir := filepath.Join(b.TempDir(), "responses")
			if err := os.MkdirAll(reqDir, 0o755); err != nil {
				b.Fatal(err)
			}
			if err := os.MkdirAll(respDir, 0o755); err != nil {
				b.Fatal(err)
			}

			paths := make([]string, s.files)
			total := 0
			for i := range s.files {
				paths[i] = benchJSONFile(b, reqDir, "request-"+strconv.Itoa(i)+".json", requestSize)
				total += requestSize
			}

			cfg := &config.Config{
				URL:     stub.URL,
				Req:     reqDir,
				Format:  config.FormatJSON,
				Timeout: 60,
				Workers: s.workers,
			}
			client := testClient(s.workers)
			ctx := b.Context()

			b.ReportAllocs()
			b.SetBytes(int64(total))
			b.ResetTimer()

			for b.Loop() {
				results := post(cfg, ctx, paths, respDir, client)
				if len(results) != s.files {
					b.Fatalf("результатов %d, ожидалось %d", len(results), s.files)
				}
				for _, res := range results {
					if res.err != nil {
						b.Fatalf("обработка файла %s: %v", res.fileName, res.err)
					}
				}
			}
		})
	}
}
