package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"poster/internal/config"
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

// testClient собирает клиент с теми же настройками пула соединений, что и main.
func testClient(workers int) *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        workers,
			MaxIdleConnsPerHost: workers,
			MaxConnsPerHost:     workers,
			WriteBufferSize:     64 * KB,
			ReadBufferSize:      64 * KB,
		},
	}
}

// indexResults приводит результаты к виду {имя файла: результат}, требуя уникальности имён.
func indexResults(tb testing.TB, results []result) map[string]result {
	tb.Helper()

	index := make(map[string]result, len(results))
	for _, res := range results {
		if res.fileName == "" {
			tb.Error("результат без имени файла")
		}
		if _, dup := index[res.fileName]; dup {
			tb.Fatalf("файл %s дал больше одного результата", res.fileName)
		}
		index[res.fileName] = res
	}

	return index
}

// indentJSON — эталонное форматирование стандартной библиотеки: реализация независима от
// goccy/go-json, который используется в продукте.
func indentJSON(tb testing.TB, body []byte) []byte {
	tb.Helper()

	var out bytes.Buffer
	if err := json.Indent(&out, body, "", "  "); err != nil {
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

// TestReadFile проверяет чтение файлов разным начальным размером буфера.
func TestReadFile(t *testing.T) {
	const initialCap = 32 * KB // начальный буфер воркера
	const small = `{"id":1}`

	tests := []struct {
		name       string
		want       []byte
		initialCap int
	}{
		{name: "файл меньше буфера", want: []byte(small), initialCap: initialCap},
		{name: "ёмкость равна размеру файла", want: []byte(small), initialCap: len(small)},
		{name: "ёмкость меньше файла", want: bytes.Repeat([]byte("x"), initialCap+1), initialCap: 16},
		{name: "пустой файл", want: nil, initialCap: initialCap},
		{name: "многострочный JSON", want: []byte("{\n  \"a\": [1, 2, 3]\n}\n"), initialCap: initialCap},
		{name: "байты не ASCII", want: []byte(`{"s":"привет"}`), initialCap: initialCap},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "request.json")
			if err := os.WriteFile(path, test.want, 0o644); err != nil {
				t.Fatal(err)
			}

			buf := make([]byte, 0, test.initialCap)

			data, size, err := readFile(path, &buf)
			if err != nil {
				t.Fatalf("readFile: %v", err)
			}

			if size != int64(len(test.want)) {
				t.Errorf("размер = %d, ожидалось %d", size, len(test.want))
			}
			if !bytes.Equal(data, test.want) {
				t.Errorf("данные = %q, ожидалось %q", data, test.want)
			}
			if cap(buf) < len(test.want) {
				t.Errorf("ёмкость буфера = %d, должно хватать для %d байт", cap(buf), len(test.want))
			}
		})
	}
}

// TestReadFileBufferReuse проверяет переиспользование буфера: чтение меньшего файла после
// большего не должно тянуть хвост предыдущих данных и перевыделять память.
func TestReadFileBufferReuse(t *testing.T) {
	dir := t.TempDir()

	big := bytes.Repeat([]byte("b"), 64*KB)
	small := []byte(`{"id":2}`)

	bigPath := filepath.Join(dir, "big.json")
	smallPath := filepath.Join(dir, "small.json")

	if err := os.WriteFile(bigPath, big, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(smallPath, small, 0o644); err != nil {
		t.Fatal(err)
	}

	steps := []struct {
		path string
		want []byte
	}{
		{path: smallPath, want: small},
		{path: bigPath, want: big},
		{path: smallPath, want: small},
		{path: bigPath, want: big},
	}

	buf := make([]byte, 0, 1024)

	for i, step := range steps {
		data, size, err := readFile(step.path, &buf)
		if err != nil {
			t.Fatalf("шаг %d: readFile: %v", i, err)
		}
		if !bytes.Equal(data, step.want) {
			t.Errorf("шаг %d: данные = %d байт, ожидалось %d байт", i, len(data), len(step.want))
		}
		if size != int64(len(step.want)) {
			t.Errorf("шаг %d: размер = %d, ожидалось %d", i, size, len(step.want))
		}
	}

	grown := cap(buf)
	data, _, err := readFile(smallPath, &buf)
	if err != nil {
		t.Fatalf("readFile после роста: %v", err)
	}
	if len(data) != len(small) {
		t.Errorf("длина = %d, ожидалось %d", len(data), len(small))
	}
	if cap(buf) != grown {
		t.Errorf("буфер перевыделен при чтении меньшего файла: ёмкость %d, ожидалось %d", cap(buf), grown)
	}
}

// TestReadFileErrors проверяет отказ на недоступном файле и на каталоге вместо файла.
func TestReadFileErrors(t *testing.T) {
	dir := t.TempDir()

	subDir := filepath.Join(dir, "requests")
	if err := os.Mkdir(subDir, 0o755); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		path string
	}{
		{name: "файла нет", path: filepath.Join(dir, "missing.json")},
		{name: "каталог вместо файла", path: subDir},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			buf := make([]byte, 0, 16)

			data, size, err := readFile(test.path, &buf)
			if err == nil {
				t.Fatalf("ожидалась ошибка, получено %d байт данных", len(data))
			}
			if data != nil || size != 0 {
				t.Errorf("при ошибке данные = %q, размер = %d, ожидалось nil/0", data, size)
			}
		})
	}
}

// TestSaveResponseJSON проверяет запись ответа как есть и с форматированием.
func TestSaveResponseJSON(t *testing.T) {
	tests := []struct {
		name   string
		body   []byte
		want   []byte
		indent bool
	}{
		{
			name: "без форматирования",
			body: []byte(`{"key":"value"}`),
			want: []byte(`{"key":"value"}`),
		},
		{
			name:   "с форматированием",
			body:   []byte(`{"key":"value"}`),
			want:   []byte("{\n  \"key\": \"value\"\n}"),
			indent: true,
		},
		{
			name:   "нечитаемое тело сохраняется как есть",
			body:   []byte(`not json`),
			want:   []byte(`not json`),
			indent: true,
		},
		{
			name: "пустое тело",
			body: nil,
			want: nil,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			fileName := "response.json"

			err := saveResponse(
				&config.Config{Format: config.FormatJSON, Indent: test.indent},
				fileName, dir, http.StatusOK, test.body, nil,
			)
			if err != nil {
				t.Fatalf("saveResponse: %v", err)
			}

			got, err := os.ReadFile(filepath.Join(dir, fileName))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, test.want) {
				t.Errorf("сохранено %q, ожидалось %q", got, test.want)
			}
		})
	}
}

// TestSaveResponsePB проверяет protobuf-конверт: имя файла на диске, поля конверта и
// переиспользование буфера кодирования.
func TestSaveResponsePB(t *testing.T) {
	buf := make([]byte, 0, 64)

	tests := []struct {
		wantName string // имя файла на диске
		wantBody []byte // тело внутри конверта
		name     string
		fileName string
		body     []byte
		status   int
		indent   bool
	}{
		{
			name:     "статус, имя и тело",
			fileName: "1.json",
			status:   http.StatusCreated,
			body:     []byte(`{"key":"value"}`),
			wantName: "1.pb",
			wantBody: []byte(`{"key":"value"}`),
		},
		{
			name:     "форматирование применяется внутри конверта",
			fileName: "indent.json",
			status:   http.StatusOK,
			body:     []byte(`{"key":"value"}`),
			indent:   true,
			wantName: "indent.pb",
			wantBody: []byte("{\n  \"key\": \"value\"\n}"),
		},
		{
			name:     "пустое тело сохраняет только статус и имя",
			fileName: "empty.json",
			status:   http.StatusNoContent,
			body:     nil,
			wantName: "empty.pb",
			wantBody: nil,
		},
		{
			name:     "нулевой статус не записывается",
			fileName: "zero.json",
			status:   0,
			body:     []byte(`{}`),
			wantName: "zero.pb",
			wantBody: []byte(`{}`),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()

			err := saveResponse(
				&config.Config{Format: config.FormatPB, Indent: test.indent},
				test.fileName, dir, test.status, test.body, &buf,
			)
			if err != nil {
				t.Fatalf("saveResponse: %v", err)
			}

			if extra := dirContents(t, dir); len(extra) != 1 {
				t.Errorf("записано %d файлов, ожидался 1", len(extra))
			}

			got := decodeEnvelope(t, filepath.Join(dir, test.wantName))
			if got.Name != test.fileName {
				t.Errorf("Name = %q, ожидалось %q", got.Name, test.fileName)
			}
			if int(got.Status) != test.status {
				t.Errorf("Status = %d, ожидалось %d", got.Status, test.status)
			}
			if !bytes.Equal(got.Body, test.wantBody) {
				t.Errorf("Body = %q, ожидалось %q", got.Body, test.wantBody)
			}
		})
	}

	t.Run("переиспользованный буфер не дописывает старый хвост", func(t *testing.T) {
		dir := t.TempDir()
		cfg := &config.Config{Format: config.FormatPB}

		for _, body := range [][]byte{bytes.Repeat([]byte("a"), 4*KB), []byte(`{"small":true}`)} {
			err := saveResponse(cfg, "reuse.json", dir, http.StatusOK, body, &buf)
			if err != nil {
				t.Fatalf("saveResponse: %v", err)
			}
		}

		got := decodeEnvelope(t, filepath.Join(dir, "reuse.pb"))
		if want := []byte(`{"small":true}`); !bytes.Equal(got.Body, want) {
			t.Errorf("Body = %d байт, ожидалось %q", len(got.Body), want)
		}
	})
}

// TestSendRequestErrors проверяет поведение на не-2xx, обрыве соединения и отмене контекста.
func TestSendRequestErrors(t *testing.T) {
	ctx := context.Background()
	client := &http.Client{Timeout: 5 * time.Second}

	t.Run("не-2xx возвращает тело ответа вместе с ошибкой", func(t *testing.T) {
		server, _ := statusServer(t, http.StatusServiceUnavailable, `{"error":"down"}`)

		body, status, err := sendRequest(ctx, client, server.URL, []byte(`{}`))
		if err == nil {
			t.Fatal("ожидалась ошибка для статуса 503")
		}
		if status != http.StatusServiceUnavailable {
			t.Errorf("статус = %d, ожидалось %d", status, http.StatusServiceUnavailable)
		}
		if want := `{"error":"down"}`; string(body) != want {
			t.Errorf("тело ответа = %q, ожидалось %q", body, want)
		}
	})

	t.Run("обрыв тела на уровне транспорта", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hijacker, ok := w.(http.Hijacker)
			if !ok {
				t.Error("сервер не поддерживает Hijacker")
				return
			}

			conn, writer, err := hijacker.Hijack()
			if err != nil {
				t.Errorf("Hijack: %v", err)
				return
			}
			defer conn.Close()

			// Обещаем 100 байт и обрываем соединение на пяти.
			_, _ = writer.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\n12345")
			_ = writer.Flush()
		}))
		defer server.Close()

		body, status, err := sendRequest(ctx, client, server.URL, []byte(`{}`))
		if err == nil {
			t.Fatal("ожидалась ошибка при обрезанном теле ответа")
		}
		if status != http.StatusOK {
			t.Errorf("статус = %d, ожидалось %d", status, http.StatusOK)
		}
		if body != nil {
			t.Errorf("при ошибке чтения тело = %q, ожидалось nil", body)
		}
	})

	t.Run("сервер недоступен", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		url := server.URL
		server.Close()

		body, status, err := sendRequest(ctx, client, url, []byte(`{}`))
		if err == nil {
			t.Fatal("ожидалась ошибка соединения")
		}
		if status != 0 {
			t.Errorf("статус = %d, ожидалось 0", status)
		}
		if body != nil {
			t.Errorf("при ошибке тело = %q, ожидалось nil", body)
		}
	})

	t.Run("некорректный URL", func(t *testing.T) {
		body, status, err := sendRequest(ctx, client, "://localhost/execute", []byte(`{}`))
		if err == nil {
			t.Fatal("ожидалась ошибка разбора URL")
		}
		if status != 0 {
			t.Errorf("статус = %d, ожидалось 0", status)
		}
		if body != nil {
			t.Errorf("при ошибке тело = %q, ожидалось nil", body)
		}
	})

	t.Run("отменённый контекст", func(t *testing.T) {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()

		_, status, err := sendRequest(cancelled, client, server(t).URL, []byte(`{}`))
		if !errors.Is(err, context.Canceled) {
			t.Errorf("ошибка = %v, ожидалось context.Canceled", err)
		}
		if status != 0 {
			t.Errorf("статус = %d, ожидалось 0", status)
		}
	})

	t.Run("отмена во время ожидания ответа", func(t *testing.T) {
		// Хендлер держит соединение до close(release): ориентация на r.Context().Done() не
		// гарантирует, что сервер вообще заметит закрытие клиента, а httptest.Server.Close
		// ждёт возврата хендлера и на этом зависает.
		release := make(chan struct{})

		blocked := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			<-release
		}))
		defer blocked.Close()
		defer close(release)

		requestCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		go cancel()

		_, _, err := sendRequest(requestCtx, client, blocked.URL, []byte(`{}`))
		if !errors.Is(err, context.Canceled) {
			t.Errorf("ошибка = %v, ожидалось context.Canceled", err)
		}
	})
}

// server возвращает заглушку, отвечающую 200 на всё.
func server(tb testing.TB) *httptest.Server {
	tb.Helper()

	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	tb.Cleanup(stub.Close)

	return stub
}

// TestPostResponsesOnDisk проверяет, что конвейер кладёт на диск ровно ожидаемые файлы
// в выбранном формате и с ожидаемым содержимым.
func TestPostResponsesOnDisk(t *testing.T) {
	padded := `{"pad":"` + strings.Repeat("a", 40*KB) + `"}` // длиннее начального буфера воркера

	requests := map[string]string{
		"1.json": `{"id":1}`,
		"2.json": `{"id":2,"nested":{"k":[1,2,3]}}`,
		"3.json": padded,
	}

	tests := []struct {
		name   string
		indent bool
		format string
	}{
		{name: "json без форматирования", format: config.FormatJSON},
		{name: "json с форматированием", format: config.FormatJSON, indent: true},
		{name: "pb без форматирования", format: config.FormatPB},
		{name: "pb с форматированием", format: config.FormatPB, indent: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			reqDir, respDir := t.TempDir(), t.TempDir()
			paths := makeRequests(t, reqDir, requests)

			stub, served := echoServer(t)
			cfg := &config.Config{
				URL:     stub.URL,
				Req:     reqDir,
				Format:  test.format,
				Indent:  test.indent,
				Timeout: 10,
				Workers: 2,
			}

			results := post(cfg, context.Background(), paths, respDir, testClient(cfg.Workers))
			if got := served.Load(); got != int64(len(requests)) {
				t.Errorf("сервер принял %d запросов, ожидалось %d", got, len(requests))
			}

			if len(results) != len(requests) {
				t.Fatalf("результатов %d, ожидалось %d", len(results), len(requests))
			}

			for _, res := range results {
				if res.err != nil {
					t.Errorf("%s: ошибка %v", res.fileName, res.err)
				}
			}

			onDisk := dirContents(t, respDir)
			if len(onDisk) != len(requests) {
				t.Fatalf("файлов на диске %d, ожидалось %d", len(onDisk), len(requests))
			}

			for name, body := range requests {
				want := []byte(body)
				if test.indent {
					want = indentJSON(t, want)
				}

				diskName := name
				if test.format == config.FormatPB {
					diskName = strings.TrimSuffix(name, ".json") + ".pb"
				}

				raw, ok := onDisk[diskName]
				if !ok {
					t.Errorf("%s: файл %s не записан", name, diskName)
					continue
				}

				if test.format == config.FormatPB {
					got := decodeEnvelope(t, filepath.Join(respDir, diskName))
					if got.Name != name {
						t.Errorf("%s: Name = %q, ожидалось %q", name, got.Name, name)
					}
					if int(got.Status) != http.StatusOK {
						t.Errorf("%s: Status = %d, ожидалось %d", name, got.Status, http.StatusOK)
					}
					if !bytes.Equal(got.Body, want) {
						t.Errorf("%s: Body = %d байт, ожидалось %d байт", name, len(got.Body), len(want))
					}
					continue
				}

				if !bytes.Equal(raw, want) {
					t.Errorf("%s: на диске %d байт, ожидалось %d байт", name, len(raw), len(want))
				}
			}
		})
	}
}

func keysOf(contents map[string][]byte) []string {
	names := make([]string, 0, len(contents))
	for name := range contents {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// TestPostContextCancellation проверяет остановку конвейера по отмене контекста.
// Воркер один и он блокирует первый запрос на сервере, поэтому число прерванных предсказуемо:
// известно заранее: одна in-flight плюс все остальные файлы берутся из уже закрытого контекста.
func TestPostContextCancellation(t *testing.T) {
	const total = 6

	contents := make(map[string]string, total)
	for i := range total {
		contents[fmt.Sprintf("%d.json", i+1)] = fmt.Sprintf(`{"id":%d}`, i+1)
	}

	reqDir, respDir := t.TempDir(), t.TempDir()
	paths := makeRequests(t, reqDir, contents)

	inflight := make(chan struct{}, 1)
	release := make(chan struct{})

	// Первый запрос держится на сервере до close(release), поэтому в момент отмены ровно одна
	// задача находится in-flight и число прерванных результатов предсказуемо.
	blocked := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		select {
		case inflight <- struct{}{}:
		default:
		}
		<-release
	}))
	defer blocked.Close()
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := &config.Config{URL: blocked.URL, Req: reqDir, Format: config.FormatJSON, Timeout: 10, Workers: 1}

	done := make(chan []result, 1)
	go func() { done <- post(cfg, ctx, paths, respDir, testClient(cfg.Workers)) }()

	select {
	case <-inflight:
	case <-time.After(30 * time.Second):
		t.Fatal("ни один запрос не дошёл до сервера")
	}

	cancel()

	var results []result
	select {
	case results = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("post не завершился после отмены контекста")
	}

	if len(results) != total {
		t.Fatalf("результатов %d, ожидалось %d", len(results), total)
	}

	index := indexResults(t, results)

	canceled := 0
	for name, res := range index {
		switch {
		case res.err == nil:
			t.Errorf("%s: ошибка ожидалась, получен успешный результат", name)
		case res.err == context.Canceled:
			canceled++
		case !errors.Is(res.err, context.Canceled):
			t.Errorf("%s: ошибка = %v, ожидалась связка с context.Canceled", name, res.err)
		}
	}

	// Ровно одна задача была in-flight в момент отмены, остальные обязаны отдать чистый context.Canceled.
	if canceled != total-1 {
		t.Errorf("результатов с context.Canceled = %d, ожидалось %d", canceled, total-1)
	}

	if onDisk := dirContents(t, respDir); len(onDisk) != 0 {
		t.Errorf("после отмены на диске %d файлов (%v), ожидалось 0", len(onDisk), keysOf(onDisk))
	}
}
