package post

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"poster/internal/client"
	"poster/internal/config"
	"poster/internal/consts"
	"poster/internal/post/read"
	"poster/internal/post/write"
	"poster/internal/server"
	"poster/internal/utils"

	"github.com/ParkhomenkoDV/Go/pkg/progress"
)

// testClient возвращает HTTP-клиент с транспортом по умолчанию.
func testClient(timeout time.Duration) *http.Client {
	httpClient, err := client.New(http.DefaultTransport.(*http.Transport), timeout)
	if err != nil {
		panic(err)
	}
	return httpClient
}

// testConfig строит конфигурацию через config.New с заданными аргументами.
func testConfig(t *testing.T, args ...string) config.Config {
	t.Helper()

	origArgs := os.Args
	t.Cleanup(func() { os.Args = origArgs })
	os.Args = append([]string{"cmd"}, args...)

	cfg, err := config.New("responses")
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// TestPost проверяет раздачу файлов воркерам: результаты по каждому файлу,
// сохранённые ответы и режим без записи.
func TestPost(t *testing.T) {
	dir := t.TempDir()

	files := make([]string, 0, 3)
	for i := range 3 {
		name := "req" + string(rune('0'+i)) + ".json"
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(`{"id":`+string(rune('0'+i))+`}`), 0600); err != nil {
			t.Fatal(err)
		}
		files = append(files, path)
	}

	t.Run("json сохраняет эхо сервера", func(t *testing.T) {
		srv, served := server.Echo()
		defer srv.Close()

		cfg := testConfig(t, "-url", srv.URL, "-req", dir, "-json", "-workers", "2")
		cfg.Res = t.TempDir()

		httpClient := testClient(5 * time.Second)

		results, err := Post(t.Context(), cfg, httpClient)
		if err != nil {
			t.Fatal(err)
		}
		if len(results) != len(files) {
			t.Fatalf("результатов %d, ожидалось %d", len(results), len(files))
		}
		for _, res := range results {
			if res.Err != nil {
				t.Errorf("%s: %v", res.FileName, res.Err)
			}
			if res.StatusCode != 200 {
				t.Errorf("%s: статус %d", res.FileName, res.StatusCode)
			}
			saved, err := os.ReadFile(filepath.Join(cfg.Res, res.FileName))
			if err != nil {
				t.Errorf("%s: файл ответа не сохранён: %v", res.FileName, err)
				continue
			}
			if len(saved) != res.RequestSize {
				t.Errorf("%s: сохранено %d байт, ожидалось %d", res.FileName, len(saved), res.RequestSize)
			}
		}
		if got := served.Load(); got != int64(len(files)) {
			t.Errorf("сервер обработал %d запросов, ожидалось %d", got, len(files))
		}
	})

	t.Run("невалидный запрос не отправляется", func(t *testing.T) {
		bad := filepath.Join(dir, "bad.json")
		if err := os.WriteFile(bad, []byte(`not json`), 0600); err != nil {
			t.Fatal(err)
		}

		srv, served := server.Echo()
		defer srv.Close()

		cfg := testConfig(t, "-url", srv.URL, "-req", bad, "-json", "-workers", "1")
		cfg.Res = t.TempDir()

		httpClient := testClient(5 * time.Second)

		results, err := Post(t.Context(), cfg, httpClient)
		if err != nil {
			t.Fatal(err)
		}
		if len(results) != 1 {
			t.Fatalf("результатов %d, ожидалось 1", len(results))
		}
		if !errors.Is(results[0].Err, errInvalidRequest) {
			t.Errorf("ошибка = %v, ожидалось %v", results[0].Err, errInvalidRequest)
		}
		if got := served.Load(); got != 0 {
			t.Errorf("сервер получил %d запросов, ожидалось 0", got)
		}
	})

	t.Run("формат none не пишет файлов", func(t *testing.T) {
		srv, _ := server.Echo()
		defer srv.Close()

		cfg := testConfig(t, "-url", srv.URL, "-req", dir, "-workers", "2")
		cfg.Res = t.TempDir()

		httpClient := testClient(5 * time.Second)

		if _, err := Post(t.Context(), cfg, httpClient); err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir(cfg.Res)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Errorf("каталог не пуст: %d файлов", len(entries))
		}
	})

	t.Run("отмена до старта оставляет файлы необработанными", func(t *testing.T) {
		srv, _, release := server.Blocked()
		defer close(release)
		defer srv.Close()
		cfg := testConfig(t, "-url", srv.URL, "-req", dir, "-workers", "1")
		cfg.Res = t.TempDir()

		httpClient := testClient(2 * time.Second)

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		results, err := Post(ctx, cfg, httpClient)
		if err != nil {
			t.Fatalf("Post вернула ошибку: %v", err)
		}
		if len(results) >= len(files) {
			t.Errorf("результатов %d из %d — отмена не сработала", len(results), len(files))
		}
	})
}

// TestWork проверяет воркер напрямую: результат содержит статус и тело,
// а при отключённой записи файлов прогон не создаёт их.
func TestWork(t *testing.T) {
	dir := t.TempDir()
	req, err := utils.MakeJSONWithSize(consts.KB)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "1.json")
	if err := os.WriteFile(path, req, 0600); err != nil {
		t.Fatal(err)
	}

	srv, _ := server.Echo()
	defer srv.Close()

	cfg := testConfig(t, "-url", srv.URL, "-req", dir, "-workers", "1")
	cfg.Res = t.TempDir()

	httpClient := testClient(5 * time.Second)

	tasks := make(chan string, 1)
	results := make(chan result, 1)
	tasks <- path
	close(tasks)

	bar := progress.New(time.Second, "bench:", 50, 1, false, false, false)
	stop := bar.Start(t.Context())
	defer stop()

	w := write.New(cfg.Res)
	work(t.Context(), cfg, httpClient, bar, tasks, results, &w)
	close(results)
	w.Flush(&write.Buffers{})

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	res := <-results
	if res.Err != nil {
		t.Fatalf("ошибка: %v", res.Err)
	}
	if res.StatusCode != 200 {
		t.Errorf("статус = %d, ожидалось 200", res.StatusCode)
	}
	if res.RequestSize != len(req) || res.ResponseSize != len(req) {
		t.Errorf("размеры запроса/ответа = %d/%d, ожидалось %d/%d",
			res.RequestSize, res.ResponseSize, len(req), len(req))
	}
	if res.FileSize != uint64(len(req)) {
		t.Errorf("размер файла = %d, ожидалось %d", res.FileSize, len(req))
	}

	entries, err := os.ReadDir(cfg.Res)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("каталог не пуст: %d файлов", len(entries))
	}
}

// TestWorkInvalidResponse проверяет валидацию тела ответа при включённом -valid.
func TestWorkInvalidResponse(t *testing.T) {
	dir := t.TempDir()
	req := []byte(`{"id":1}`)
	path := filepath.Join(dir, "1.json")
	if err := os.WriteFile(path, req, 0600); err != nil {
		t.Fatal(err)
	}

	srv, _ := server.Status(200, "not json")
	defer srv.Close()

	cfg := testConfig(t, "-url", srv.URL, "-req", path, "-valid", "-workers", "1")
	cfg.Res = t.TempDir()

	httpClient := testClient(5 * time.Second)

	tasks := make(chan string, 1)
	results := make(chan result, 1)
	tasks <- path
	close(tasks)

	bar := progress.New(time.Second, "bench:", 50, 1, false, false, false)
	stop := bar.Start(t.Context())
	defer stop()

	w := write.New(cfg.Res)
	work(t.Context(), cfg, httpClient, bar, tasks, results, &w)
	close(results)

	res := <-results
	if !errors.Is(res.Err, errInvalidResponse) {
		t.Errorf("ошибка = %v, ожидалось %v", res.Err, errInvalidResponse)
	}
}

// TestPostEmptyDirs проверяет прогон без запросов.
func TestPostEmptyDirs(t *testing.T) {
	cfg := testConfig(t, "-req", t.TempDir(), "-workers", "1")

	results, err := Post(t.Context(), cfg, testClient(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 0 {
		t.Errorf("результатов %d, ожидалось 0", len(results))
	}
}

func benchmarkPost(b *testing.B, size int) {
	b.Helper()

	dir := b.TempDir()
	for i := range 8 {
		name := "req" + string(rune('0'+i)) + ".json"
		body, err := utils.MakeJSONWithSize(size)
		if err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), body, 0600); err != nil {
			b.Fatal(err)
		}
	}

	srv, _ := server.Echo()
	b.Cleanup(srv.Close)

	origArgs := os.Args
	os.Args = []string{"cmd", "-url", srv.URL, "-req", dir, "-workers", "2"}
	cfg, err := config.New("responses")
	os.Args = origArgs
	if err != nil {
		b.Fatal(err)
	}
	cfg.Res = b.TempDir()

	httpClient := testClient(30 * time.Second)

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		results, err := Post(b.Context(), cfg, httpClient)
		if err != nil {
			b.Fatal(err)
		}
		if len(results) != 8 {
			b.Fatalf("результатов %d, ожидалось 8", len(results))
		}
	}
}

// BenchmarkPost измеряет полный конвейер: чтение, отправку и запись 8 файлов.
func BenchmarkPost(b *testing.B) {
	benchmarkPost(b, 4*consts.KB)
}

// BenchmarkWork измеряет обработку одного запроса воркером с переиспользуемым буфером.
func BenchmarkWork(b *testing.B) {
	dir := b.TempDir()
	body, err := utils.MakeJSONWithSize(4 * consts.KB)
	if err != nil {
		b.Fatal(err)
	}
	path := filepath.Join(dir, "1.json")
	if err := os.WriteFile(path, body, 0600); err != nil {
		b.Fatal(err)
	}

	srv, _ := server.Echo()
	b.Cleanup(srv.Close)

	origArgs := os.Args
	os.Args = []string{"cmd", "-url", srv.URL, "-req", dir, "-workers", "1"}
	cfg, err := config.New("responses")
	os.Args = origArgs
	if err != nil {
		b.Fatal(err)
	}
	cfg.Res = b.TempDir()

	httpClient := testClient(30 * time.Second)

	buf := &write.Buffers{Read: make([]byte, 0, read.InitCapacity)}
	w := write.New(cfg.Res)

	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	b.ResetTimer()

	for b.Loop() {
		tasks := make(chan string, 1)
		results := make(chan result, 1)
		tasks <- path
		close(tasks)

		work(b.Context(), cfg, httpClient, progress.New(time.Hour, "", 50, 1, false, false, false), tasks, results, &w)
		close(results)

		res := <-results
		if res.Err != nil {
			b.Fatal(res.Err)
		}
	}
	w.Flush(buf)
	if err := w.Close(); err != nil {
		b.Fatal(err)
	}
}
