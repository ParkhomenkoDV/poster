package manager

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"

	"poster/internal/config"
	"poster/internal/consts"

	"github.com/ParkhomenkoDV/Go/pkg/progress"
)

// BenchmarkWork измеряет рабочий цикл воркера: чтение файла, запрос и сохранение ответа.
// Прогресс-бар не запускается, поэтому в замер попадает только обработка файла, а фан-аут
// задач остаётся за BenchmarkPost.
func BenchmarkWork(b *testing.B) {
	const requestSize = 4 * consts.KB

	stub, _ := echoServer(b)

	reqDir := b.TempDir()
	file := benchJSONFile(b, reqDir, "request.json", requestSize)

	modes := []struct {
		name   string
		format config.Format
	}{
		{name: "json", format: config.FormatJSON},
		{name: "jsonl", format: config.FormatJSONL},
	}

	for _, mode := range modes {
		b.Run(mode.name, func(b *testing.B) {
			cfg := makeConfig(configParams{url: stub.URL, res: b.TempDir(), format: mode.format})
			m := New(cfg)

			b.Run("serial", func(b *testing.B) {
				b.SetBytes(requestSize)
				benchWork(b, &m, mode.format, 1, file)
			})

			b.Run("parallel", func(b *testing.B) {
				b.SetBytes(requestSize)
				benchWork(b, &m, mode.format, runtime.NumCPU(), file)
			})
		})
	}
}

// benchWork прогоняет b.N файлов через указанное число воркеров, потребляя по одному
// результату на итерацию.
func benchWork(b *testing.B, m *Manager, format config.Format, workers int, file string) {
	b.Helper()

	ctx := b.Context()
	tasks := make(chan string)
	results := make(chan result, workers*queueDepth)
	bar := progress.New(time.Second, "bench", 50, uint64(b.N), false, false, false)

	sink, _ := benchSink(b, m.Res, format, uint64(workers))

	var wg sync.WaitGroup

	client := testClient(uint64(workers))
	for range workers {
		wg.Go(func() {
			m.work(ctx, client, bar, tasks, results, sink)
		})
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
			if res.Err != nil {
				b.Fatalf("обработка файла %s: %v", res.FileName, res.Err)
			}
		case <-ctx.Done():
			b.Fatal("контекст бенча завершён до сбора результатов")
		}
	}

	b.StopTimer()
	wg.Wait()
}

// BenchmarkPost измеряет полный конвейер вместе с фан-аутом задач и сбором результатов.
// Файлы ответов остаются в каталоге прогона — создание и перезапись файлов и есть основная
// стоимость рассылки.
func BenchmarkPost(b *testing.B) {
	cases := []struct {
		name    string
		files   int
		workers int
		format  config.Format
	}{
		{name: "100files-1worker-json", files: 100, workers: 1, format: config.FormatJSON},
		{name: "100files-cpu-json", files: 100, workers: runtime.NumCPU(), format: config.FormatJSON},
		{name: "1000files-cpu-json", files: 1000, workers: runtime.NumCPU(), format: config.FormatJSON},
		{name: "100files-cpu-jsonl", files: 100, workers: runtime.NumCPU(), format: config.FormatJSONL},
		{name: "1000files-cpu-jsonl", files: 1000, workers: runtime.NumCPU(), format: config.FormatJSONL},
		{name: "1000files-cpu-none", files: 1000, workers: runtime.NumCPU(), format: config.FormatNone},
	}

	const requestSize = 4 * consts.KB

	stub, _ := echoServer(b)
	for _, test := range cases {
		b.Run(test.name, func(b *testing.B) {
			reqDir := filepath.Join(b.TempDir(), "requests")
			respDir := filepath.Join(b.TempDir(), "responses")
			if err := os.MkdirAll(reqDir, 0o755); err != nil {
				b.Fatal(err)
			}
			if err := os.MkdirAll(respDir, 0o755); err != nil {
				b.Fatal(err)
			}

			paths := make([]string, test.files)
			total := 0
			for i := range test.files {
				paths[i] = benchJSONFile(b, reqDir, "request-"+strconv.Itoa(i)+".json", requestSize)
				total += requestSize
			}

			cfg := makeConfig(configParams{url: stub.URL, res: respDir, format: test.format, workers: uint64(test.workers)})
			m := New(cfg)
			client := testClient(cfg.Workers)
			ctx := b.Context()

			b.ReportAllocs()
			b.SetBytes(int64(total))
			b.ResetTimer()
			for b.Loop() {
				results, err := m.Post(ctx, paths, client)
				if err != nil {
					b.Fatalf("Post: %v", err)
				}
				if len(results) != test.files {
					b.Fatalf("результатов %d, ожидалось %d", len(results), test.files)
				}
				for _, res := range results {
					if res.Err != nil {
						b.Fatalf("обработка файла %s: %v", res.FileName, res.Err)
					}
				}
			}
		})
	}
}
