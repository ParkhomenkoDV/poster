package manager

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"poster/internal/config"
	"poster/internal/consts"
	"poster/internal/proto"
)

// makeRequests создаёт файлы запросов в dir и возвращает пути, отсортированные по имени.
func makeRequests(tb testing.TB, dir string, contents map[string]string) []string {
	tb.Helper()

	names := make([]string, 0, len(contents))
	for name := range contents {
		names = append(names, name)
	}
	slices.Sort(names)

	paths := make([]string, 0, len(names))
	for _, name := range names {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(contents[name]), 0o644); err != nil {
			tb.Fatalf("создание запроса %s: %v", name, err)
		}
		paths = append(paths, path)
	}

	return paths
}

// echoServer отвечает 200 эхом тела и считает принятые запросы.
func echoServer(tb testing.TB) (*httptest.Server, *atomic.Int64) {
	tb.Helper()

	var served atomic.Int64

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		served.Add(1)

		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}))
	tb.Cleanup(server.Close)

	return server, &served
}

// statusServer отвечает фиксированным статусом и телом.
func statusServer(tb testing.TB, status int, body string) (*httptest.Server, *atomic.Int64) {
	tb.Helper()

	var served atomic.Int64

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		served.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)

		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	tb.Cleanup(server.Close)

	return server, &served
}

// blockedServer держит каждый запрос до close(release); о первом запросе сообщает в inflight.
//
// Ответ не пишется вовсе, поэтому вызывающий обязан закрыть release раньше, чем сработает
// Cleanup закрывающий сервер: httptest.Server.Close ждёт возврата хендлеров.
func blockedServer(tb testing.TB) (*httptest.Server, chan struct{}, chan struct{}) {
	tb.Helper()

	inflight := make(chan struct{}, 1)
	release := make(chan struct{})

	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		select {
		case inflight <- struct{}{}:
		default:
		}
		<-release
	}))
	tb.Cleanup(server.Close)

	return server, inflight, release
}

// dirContents возвращает содержимое директории в виде {имя: байты}.
func dirContents(tb testing.TB, dir string) map[string][]byte {
	tb.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		tb.Fatalf("чтение %s: %v", dir, err)
	}

	out := make(map[string][]byte, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			tb.Fatalf("в %s появился каталог %s", dir, entry.Name())
		}

		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			tb.Fatalf("чтение %s: %v", entry.Name(), err)
		}
		out[entry.Name()] = raw
	}

	return out
}

// keysOf – отсортированные имена файлов из dirContents.
func keysOf(contents map[string][]byte) []string {
	names := make([]string, 0, len(contents))
	for name := range contents {
		names = append(names, name)
	}
	slices.Sort(names)

	return names
}

// testClient собирает клиент с теми же настройками пула соединений, что и main.
func testClient(workers uint64) *http.Client {
	n := int(workers)

	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        n,
			MaxIdleConnsPerHost: n,
			MaxConnsPerHost:     n,
			WriteBufferSize:     64 * consts.KB,
			ReadBufferSize:      64 * consts.KB,
		},
	}
}

// configParams – параметры конфигурации прогона; нулевые поля берутся из makeConfig.
type configParams struct {
	url     string
	res     string
	format  config.Format
	indent  bool
	valid   bool
	timeout uint64
	workers uint64
}

// makeConfig собирает config.Config. Поля флагами заданы через встроенный приватный тип,
// поэтому литерал невозможен – только последовательное присваивание.
func makeConfig(p configParams) config.Config {
	var cfg config.Config

	cfg.URL = p.url
	cfg.Res = p.res
	cfg.Format = p.format
	cfg.Indent = p.indent
	cfg.Valid = p.valid
	cfg.Timeout = max(p.timeout, 10)
	cfg.Workers = max(p.workers, 1)

	return cfg
}

// indentJSON – эталонное форматирование: тот же разделитель, что у indentBody.
func indentJSON(tb testing.TB, body []byte) []byte {
	tb.Helper()

	var out bytes.Buffer
	if err := json.Indent(&out, body, "", " "); err != nil {
		tb.Fatalf("эталонное форматирование: %v", err)
	}

	return out.Bytes()
}

// decodeEnvelope читает и разбирает protobuf-конверт с диска.
func decodeEnvelope(tb testing.TB, path string) proto.Response {
	tb.Helper()

	raw, err := os.ReadFile(path)
	if err != nil {
		tb.Fatalf("чтение %s: %v", path, err)
	}

	var got proto.Response
	if err := proto.Unmarshal(raw, &got); err != nil {
		tb.Fatalf("разбор конверта %s: %v", path, err)
	}

	return got
}

// indexResults приводит результаты к виду {имя файла: результат}, требуя уникальности имён.
func indexResults(tb testing.TB, results []result) map[string]result {
	tb.Helper()

	index := make(map[string]result, len(results))
	for _, res := range results {
		if res.FileName == "" {
			tb.Error("результат без имени файла")
		}
		if _, dup := index[res.FileName]; dup {
			tb.Fatalf("файл %s дал больше одного результата", res.FileName)
		}
		index[res.FileName] = res
	}

	return index
}
