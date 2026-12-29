package manager

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"poster/internal/client"
	"poster/internal/config"
	"poster/internal/consts"
	"poster/internal/proto"
	"poster/internal/server"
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

// TestPostResponsesOnDisk проверяет, что конвейер кладёт на диск ровно ожидаемые файлы
// в выбранных режимах и с ожидаемым содержимым.
func TestPostResponsesOnDisk(t *testing.T) {
	padded := `{"pad":"` + strings.Repeat("a", 40*1024) + `"}` // длиннее начального буфера воркера

	requests := map[string]string{
		"1.json": `{"id":1}`,
		"2.json": `{"id":2,"nested":{"k":[1,2,3]}}`,
		"3.json": padded,
	}

	tests := []struct {
		name   string
		format config.Format
		indent bool
	}{
		{name: "без формата ответы не пишутся", format: config.FormatNone},
		{name: "json без форматирования", format: config.FormatJSON},
		{name: "json с форматированием", format: config.FormatJSON, indent: true},
		{name: "pb без форматирования", format: config.FormatPB},
		{name: "pb с форматированием", format: config.FormatPB, indent: true},
		{name: "jsonl", format: config.FormatJSONL},
		{name: "json и pb вместе", format: config.FormatJSON | config.FormatPB},
		{name: "все режимы вместе", format: config.FormatJSON | config.FormatPB | config.FormatJSONL, indent: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			reqDir, respDir := t.TempDir(), t.TempDir()
			paths := makeRequests(t, reqDir, requests)

			stub, served := server.Echo(t)
			cfg := makeConfig(configParams{url: stub.URL, res: respDir, format: test.format, indent: test.indent, workers: 2})

			m := New(cfg)
			client, _ := client.New(
				&http.Transport{
					MaxIdleConns:        int(cfg.Workers),
					MaxIdleConnsPerHost: int(cfg.Workers),
					MaxConnsPerHost:     int(cfg.Workers),
					WriteBufferSize:     64 * consts.KB,
					ReadBufferSize:      64 * consts.KB,
				},
				10*time.Second,
			)
			results, err := m.Post(context.Background(), paths, client)
			if err != nil {
				t.Fatalf("Post: %v", err)
			}
			if got := served.Load(); got != int64(len(requests)) {
				t.Errorf("сервер принял %d запросов, ожидалось %d", got, len(requests))
			}
			if len(results) != len(requests) {
				t.Fatalf("результатов %d, ожидалось %d", len(results), len(requests))
			}
			for _, res := range results {
				if res.Err != nil {
					t.Errorf("%s: ошибка %v", res.FileName, res.Err)
				}
			}

			onDisk := dirContents(t, respDir)
			jsonl := test.format&config.FormatJSONL != 0
			files := test.format & (config.FormatJSON | config.FormatPB)

			// Каждый включённый файловый режим даёт по файлу на ответ, jsonl — один файл на прогон.
			sinks := 0
			if files&config.FormatJSON != 0 {
				sinks++
			}
			if files&config.FormatPB != 0 {
				sinks++
			}
			wantCount := len(requests) * sinks
			if jsonl {
				wantCount++
			}
			if len(onDisk) != wantCount {
				t.Fatalf("файлов на диске %d (%v), ожидалось %d", len(onDisk), keysOf(onDisk), wantCount)
			}

			for name, body := range requests {
				want := []byte(body)
				if test.indent {
					want = indentJSON(t, want)
				}

				if files&config.FormatJSON != 0 {
					raw, ok := onDisk[name]
					if !ok {
						t.Errorf("%s: файл не записан", name)
					} else if !bytes.Equal(raw, want) {
						t.Errorf("%s: на диске %d байт, ожидалось %d байт", name, len(raw), len(want))
					}
				}

				if files&config.FormatPB != 0 {
					pbName := strings.TrimSuffix(name, ".json") + ".pb"
					if _, ok := onDisk[pbName]; !ok {
						t.Errorf("%s: конверт %s не записан", name, pbName)
						continue
					}
					envelope := decodeEnvelope(t, filepath.Join(respDir, pbName))
					if envelope.Name != name {
						t.Errorf("%s: Name = %q, ожидалось %q", name, envelope.Name, name)
					}
					if int(envelope.Status) != http.StatusOK {
						t.Errorf("%s: Status = %d, ожидалось %d", name, envelope.Status, http.StatusOK)
					}
					if !bytes.Equal(envelope.Body, want) {
						t.Errorf("%s: Body = %d байт, ожидалось %d байт", name, len(envelope.Body), len(want))
					}
				}
			}

			if !jsonl {
				return
			}

			lines := jsonLines(t, filepath.Join(respDir, "responses.jsonl"))
			if len(lines) != len(requests) {
				t.Fatalf("строк в %s %d, ожидалось %d", "responses.jsonl", len(lines), len(requests))
			}

			gotNames := make([]string, 0, len(lines))
			for _, line := range lines {
				var record struct {
					Name   string          `json:"name"`
					Status int             `json:"status"`
					Body   json.RawMessage `json:"body"`
				}
				if err := json.Unmarshal([]byte(line), &record); err != nil {
					t.Fatalf("разбор строки %q: %v", line, err)
				}
				if record.Status != http.StatusOK {
					t.Errorf("%s: status = %d, ожидалось %d", record.Name, record.Status, http.StatusOK)
				}

				// В jsonl тело уходит уплотнённым независимо от -indent.
				wantBody := compactJSON(t, []byte(requests[record.Name]))
				if got := string(record.Body); got != wantBody {
					t.Errorf("%s: body = %s, ожидалось %s", record.Name, got, wantBody)
				}
				gotNames = append(gotNames, record.Name)
			}
			slices.Sort(gotNames)

			wantNames := make([]string, 0, len(requests))
			for name := range requests {
				wantNames = append(wantNames, name)
			}
			slices.Sort(wantNames)
			if !slices.Equal(gotNames, wantNames) {
				t.Errorf("имена в %s = %v, ожидалось %v", "responses.jsonl", gotNames, wantNames)
			}
		})
	}
}

// TestPostResultFields проверяет, что результат описывает обработанный файл.
func TestPostResultFields(t *testing.T) {
	const body = `{"id":1}`

	reqDir, respDir := t.TempDir(), t.TempDir()
	paths := makeRequests(t, reqDir, map[string]string{"1.json": body})

	stub, _ := server.Echo(t)
	cfg := makeConfig(configParams{url: stub.URL, res: respDir, format: config.FormatJSON})

	m := New(cfg)
	client, _ := client.New(
		&http.Transport{
			MaxIdleConns:        int(cfg.Workers),
			MaxIdleConnsPerHost: int(cfg.Workers),
			MaxConnsPerHost:     int(cfg.Workers),
			WriteBufferSize:     64 * consts.KB,
			ReadBufferSize:      64 * consts.KB,
		},
		10*time.Second,
	)
	results, err := m.Post(context.Background(), paths, client)
	if err != nil {
		t.Fatalf("Post: %v", err)
	}

	index := indexResults(t, results)
	res, ok := index["1.json"]
	if !ok {
		t.Fatalf("нет результата для 1.json, есть %v", indexResults(t, results))
	}
	if res.Err != nil {
		t.Fatalf("неожиданная ошибка %v", res.Err)
	}
	if res.StatusCode != http.StatusOK {
		t.Errorf("StatusCode = %d, ожидалось %d", res.StatusCode, http.StatusOK)
	}
	if res.FileSize != uint64(len(body)) {
		t.Errorf("FileSize = %d, ожидалось %d", res.FileSize, len(body))
	}
	if res.RequestSize != len(body) {
		t.Errorf("RequestSize = %d, ожидалось %d", res.RequestSize, len(body))
	}
	if res.ResponseSize != len(body) {
		t.Errorf("ResponseSize = %d, ожидалось %d", res.ResponseSize, len(body))
	}
	if res.Duration <= 0 {
		t.Errorf("Duration = %v, должно быть положительным", res.Duration)
	}
}

// TestPostValid проверяет флаг -valid: бракованный ответ остаётся на диске и помечается
// ошибкой файла; без флага тот же ответ успешен.
func TestPostValid(t *testing.T) {
	const brokenBody = `not json`

	tests := []struct {
		name    string
		valid   bool
		wantErr bool
	}{
		{name: "без флага бракованный ответ успешен", valid: false, wantErr: false},
		{name: "с флагом бракованный ответ — ошибка файла", valid: true, wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			reqDir, respDir := t.TempDir(), t.TempDir()
			paths := makeRequests(t, reqDir, map[string]string{"1.json": `{"id":1}`})

			server, _ := server.Status(t, http.StatusOK, brokenBody)
			cfg := makeConfig(configParams{
				url: server.URL, res: respDir, format: config.FormatJSON, valid: test.valid,
			})

			m := New(cfg)
			client, _ := client.New(
				&http.Transport{
					MaxIdleConns:        int(cfg.Workers),
					MaxIdleConnsPerHost: int(cfg.Workers),
					MaxConnsPerHost:     int(cfg.Workers),
					WriteBufferSize:     64 * consts.KB,
					ReadBufferSize:      64 * consts.KB,
				},
				10*time.Second,
			)
			results, err := m.Post(context.Background(), paths, client)
			if err != nil {
				t.Fatalf("Post: %v", err)
			}
			if len(results) != 1 {
				t.Fatalf("результатов %d, ожидался 1", len(results))
			}

			res := results[0]
			switch {
			case test.wantErr && !errors.Is(res.Err, errInvalidResponse):
				t.Errorf("ошибка = %v, ожидалась связка с %v", res.Err, errInvalidResponse)
			case !test.wantErr && res.Err != nil:
				t.Errorf("неожиданная ошибка %v", res.Err)
			}

			raw, readErr := os.ReadFile(filepath.Join(respDir, "1.json"))
			if readErr != nil {
				t.Fatalf("ответ не сохранён: %v", readErr)
			}
			if string(raw) != brokenBody {
				t.Errorf("на диске %q, ожидалось %q", raw, brokenBody)
			}
		})
	}
}

// TestPostInvalidRequestNotSent проверяет, что запрос не является допустимым JSON ещё до
// отправки: сервер не получает ничего, ответ не сохраняется.
func TestPostInvalidRequestNotSent(t *testing.T) {
	reqDir, respDir := t.TempDir(), t.TempDir()
	const broken = `not json`

	paths := makeRequests(t, reqDir, map[string]string{"1.json": broken, "2.json": `{"id":2}`})

	stub, served := server.Echo(t)
	cfg := makeConfig(configParams{url: stub.URL, res: respDir, format: config.FormatJSON})

	m := New(cfg)
	client, _ := client.New(
		&http.Transport{
			MaxIdleConns:        int(cfg.Workers),
			MaxIdleConnsPerHost: int(cfg.Workers),
			MaxConnsPerHost:     int(cfg.Workers),
			WriteBufferSize:     64 * consts.KB,
			ReadBufferSize:      64 * consts.KB,
		},
		10*time.Second,
	)
	results, err := m.Post(context.Background(), paths, client)
	if err != nil {
		t.Fatalf("Post: %v", err)
	}

	index := indexResults(t, results)

	bad := index["1.json"]
	if !errors.Is(bad.Err, errInvalidRequest) {
		t.Errorf("ошибка = %v, ожидалась связка с %v", bad.Err, errInvalidRequest)
	}
	if bad.FileSize != uint64(len(broken)) {
		t.Errorf("FileSize = %d, ожидалось %d — файл читают до проверки", bad.FileSize, len(broken))
	}
	if bad.RequestSize != len(broken) {
		t.Errorf("RequestSize = %d, ожидалось %d", bad.RequestSize, len(broken))
	}
	if index["2.json"].Err != nil {
		t.Errorf("соседний файл дал ошибку %v", index["2.json"].Err)
	}

	if got := served.Load(); got != 1 {
		t.Errorf("сервер принял %d запросов, ожидался 1 (бракованный не отправляется)", got)
	}
	if got := keysOf(dirContents(t, respDir)); len(got) != 1 || got[0] != "2.json" {
		t.Errorf("на диске %v, ожидался только 2.json", got)
	}
}

// TestPostErrorResponseNotSaved проверяет, что ответ с не-2xx помечается ошибкой и не
// попадает ни в один сток.
func TestPostErrorResponseNotSaved(t *testing.T) {
	reqDir, respDir := t.TempDir(), t.TempDir()
	paths := makeRequests(t, reqDir, map[string]string{"1.json": `{"id":1}`})

	server, _ := server.Status(t, http.StatusInternalServerError, `{"error":"down"}`)
	cfg := makeConfig(configParams{
		url: server.URL, res: respDir, format: config.FormatJSON | config.FormatPB | config.FormatJSONL,
	})

	m := New(cfg)
	client, _ := client.New(
		&http.Transport{
			MaxIdleConns:        int(cfg.Workers),
			MaxIdleConnsPerHost: int(cfg.Workers),
			MaxConnsPerHost:     int(cfg.Workers),
			WriteBufferSize:     64 * consts.KB,
			ReadBufferSize:      64 * consts.KB,
		},
		10*time.Second,
	)
	results, err := m.Post(context.Background(), paths, client)
	if err != nil {
		t.Fatalf("Post: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("результатов %d, ожидался 1", len(results))
	}

	res := results[0]
	if res.Err == nil {
		t.Fatal("ожидалась ошибка файла для статуса 500")
	}
	if !strings.Contains(res.Err.Error(), "500") {
		t.Errorf("ошибка %q не упоминает статус", res.Err)
	}
	if res.StatusCode != http.StatusInternalServerError {
		t.Errorf("StatusCode = %d, ожидалось %d", res.StatusCode, http.StatusInternalServerError)
	}
	if res.ResponseSize != 0 {
		// Тело при не-2xx не сохраняется ни в один сток, поэтому и размер не выставляется.
		t.Errorf("ResponseSize = %d, при ошибке отправки он не заполняется", res.ResponseSize)
	}
	if got := dirContents(t, respDir); len(got) != 0 {
		t.Errorf("ответ с ошибкой сохранён: %v", keysOf(got))
	}
}

// TestPostJSONLChunks проверяет общий файл ответов на объёме заведомо больше блока:
// строки не рвутся и не теряются при переключении блоков и воркеров.
func TestPostJSONLChunks(t *testing.T) {
	const (
		files   = 64
		workers = 4 // тела по ~8 КБ: суммарно несколько блоков jsonlChunkSize
	)

	requests := make(map[string]string, files)
	for i := range files {
		name := fmt.Sprintf("%02d.json", i+1)
		requests[name] = `{"id":` + fmt.Sprint(i+1) + `,"pad":"` + strings.Repeat("a", 8*1024) + `"}`
	}

	reqDir, respDir := t.TempDir(), t.TempDir()
	paths := makeRequests(t, reqDir, requests)

	stub, _ := server.Echo(t)
	cfg := makeConfig(configParams{url: stub.URL, res: respDir, format: config.FormatJSONL, workers: workers})

	m := New(cfg)
	client, _ := client.New(
		&http.Transport{
			MaxIdleConns:        int(cfg.Workers),
			MaxIdleConnsPerHost: int(cfg.Workers),
			MaxConnsPerHost:     int(cfg.Workers),
			WriteBufferSize:     64 * consts.KB,
			ReadBufferSize:      64 * consts.KB,
		},
		10*time.Second,
	)
	results, err := m.Post(context.Background(), paths, client)
	if err != nil {
		t.Fatalf("Post: %v", err)
	}
	if len(results) != files {
		t.Fatalf("результатов %d, ожидалось %d", len(results), files)
	}
	for _, res := range results {
		if res.Err != nil {
			t.Errorf("%s: ошибка %v", res.FileName, res.Err)
		}
	}

	lines := jsonLines(t, filepath.Join(respDir, "responses.jsonl"))
	if len(lines) != files {
		t.Fatalf("строк %d, ожидалось %d", len(lines), files)
	}
	seen := make(map[string]bool, files)
	for _, line := range lines {
		var record struct {
			Name   string `json:"name"`
			Status int    `json:"status"`
			Body   struct {
				ID  int    `json:"id"`
				Pad string `json:"pad"`
			} `json:"body"`
		}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("строка повреждена: %v (%q)", err, line)
		}
		if record.Status != http.StatusOK {
			t.Errorf("%s: status = %d, want %d", record.Name, record.Status, http.StatusOK)
		}
		if len(record.Body.Pad) != 8*1024 {
			t.Errorf("%s: pad = %d байт, want %d", record.Name, len(record.Body.Pad), 8*1024)
		}
		if seen[record.Name] {
			t.Errorf("%s: встречается дважды", record.Name)
		}
		seen[record.Name] = true
	}

	if len(seen) != files {
		t.Errorf("уникальных имен %d, want %d", len(seen), files)
	}
}

// TestPostCancellation проверяет остановку конвейера по отмене контекста.
//
// Воркер один и он блокирует первый запрос на сервере, поэтому исход предсказуем:
// возвращается единственный in-flight результат с context.Canceled, а файлы, до которых
// не дошла очередь, результата не получают вовсе.
func TestPostCancellation(t *testing.T) {
	const total = 6

	contents := make(map[string]string, total)
	for i := range total {
		contents[fmt.Sprintf("%d.json", i+1)] = fmt.Sprintf(`{"id":%d}`, i+1)
	}

	reqDir, respDir := t.TempDir(), t.TempDir()
	paths := makeRequests(t, reqDir, contents)

	blocked, inflight, release := server.Block(t)
	defer close(release)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := makeConfig(configParams{url: blocked.URL, res: respDir, format: config.FormatJSON, workers: 1})

	type outcome struct {
		results []result
		err     error
	}

	done := make(chan outcome, 1)
	go func() {
		m := New(cfg)
		client, _ := client.New(
			&http.Transport{
				MaxIdleConns:        int(cfg.Workers),
				MaxIdleConnsPerHost: int(cfg.Workers),
				MaxConnsPerHost:     int(cfg.Workers),
				WriteBufferSize:     64 * consts.KB,
				ReadBufferSize:      64 * consts.KB,
			},
			10*time.Second,
		)
		results, postErr := m.Post(ctx, paths, client)
		done <- outcome{results: results, err: postErr}
	}()

	select {
	case <-inflight:
	case <-time.After(30 * time.Second):
		t.Fatal("ни один запрос не дошёл до сервера")
	}

	cancel()

	var got outcome
	select {
	case got = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("Post не завершился после отмены контекста")
	}

	if got.err != nil {
		t.Errorf("Post вернул ошибку прогона %v, ожидался штатный останов", got.err)
	}
	if len(got.results) != 1 {
		t.Fatalf("результатов %d, ожидался 1 — остальные файлы не обрабатывались", len(got.results))
	}

	res := got.results[0]
	if want := filepath.Base(paths[0]); res.FileName != want {
		t.Errorf("FileName = %q, ожидалось %q", res.FileName, want)
	}
	if !errors.Is(res.Err, context.Canceled) {
		t.Errorf("ошибка = %v, ожидалась связка с context.Canceled", res.Err)
	}

	if onDisk := dirContents(t, respDir); len(onDisk) != 0 {
		t.Errorf("после остановки на диске %d файлов (%v), ожидалось 0", len(onDisk), keysOf(onDisk))
	}
}

// TestPostNoRequests проверяет прогон без файлов: ноль результатов, ни одного файла,
// в том числе общего файла ответов.
func TestPostNoRequests(t *testing.T) {
	respDir := t.TempDir()

	cfg := makeConfig(configParams{
		url: "http://127.0.0.1:1/execute", res: respDir, format: config.FormatJSON | config.FormatJSONL,
	})

	m := New(cfg)
	client, _ := client.New(
		&http.Transport{
			MaxIdleConns:        int(cfg.Workers),
			MaxIdleConnsPerHost: int(cfg.Workers),
			MaxConnsPerHost:     int(cfg.Workers),
			WriteBufferSize:     64 * consts.KB,
			ReadBufferSize:      64 * consts.KB,
		},
		10*time.Second,
	)
	results, err := m.Post(context.Background(), nil, client)
	if err != nil {
		t.Fatalf("Post: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("результатов %d, ожидалось 0", len(results))
	}
	if got := dirContents(t, respDir); len(got) != 0 {
		t.Errorf("на диске %v, ожидалось пусто", keysOf(got))
	}
}

// TestPostSinkFailures проверяет разделение сбоев стоков: недоступный каталог ответов
// делает ошибкой файл в файловом режиме, а сбой общего файла возвращается прогоном.
func TestPostSinkFailures(t *testing.T) {
	root := t.TempDir()
	reqDir := filepath.Join(root, "requests")
	if err := os.Mkdir(reqDir, 0o755); err != nil {
		t.Fatal(err)
	}
	paths := makeRequests(t, reqDir, map[string]string{"1.json": `{"id":1}`})

	t.Run("файловый сток помечает ошибку файла", func(t *testing.T) {
		stub, _ := server.Echo(t)
		cfg := makeConfig(configParams{
			url: stub.URL, res: filepath.Join(root, "missing-json"), format: config.FormatJSON,
		})

		m := New(cfg)
		client, _ := client.New(
			&http.Transport{
				MaxIdleConns:        int(cfg.Workers),
				MaxIdleConnsPerHost: int(cfg.Workers),
				MaxConnsPerHost:     int(cfg.Workers),
				WriteBufferSize:     64 * consts.KB,
				ReadBufferSize:      64 * consts.KB,
			},
			10*time.Second,
		)
		results, err := m.Post(context.Background(), paths, client)
		if err != nil {
			t.Errorf("Post: %v, ошибка файлового стока не должна становиться ошибкой прогона", err)
		}
		if len(results) != 1 {
			t.Fatalf("результатов %d, ожидался 1", len(results))
		}
		if results[0].Err == nil {
			t.Fatal("ожидалась ошибка сохранения ответа")
		}
		if !errors.Is(results[0].Err, fs.ErrNotExist) {
			t.Errorf("ошибка = %v, ожидался сбой записи в отсутствующий каталог", results[0].Err)
		}
	})

	t.Run("сбой общего файла — ошибка прогона", func(t *testing.T) {
		stub, _ := server.Echo(t)
		cfg := makeConfig(configParams{
			url: stub.URL, res: filepath.Join(root, "missing-jsonl"), format: config.FormatJSONL,
		})

		m := New(cfg)
		client, _ := client.New(
			&http.Transport{
				MaxIdleConns:        int(cfg.Workers),
				MaxIdleConnsPerHost: int(cfg.Workers),
				MaxConnsPerHost:     int(cfg.Workers),
				WriteBufferSize:     64 * consts.KB,
				ReadBufferSize:      64 * consts.KB,
			},
			10*time.Second,
		)
		results, err := m.Post(context.Background(), paths, client)
		if err == nil {
			t.Fatal("ожидалась ошибка прогона из-за сбоя общего файла")
		}
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("ошибка прогона = %v, ожидался сбой открытия каталога", err)
		}
		if len(results) != 1 {
			t.Fatalf("результатов %d, ожидался 1", len(results))
		}
		if results[0].Err != nil {
			t.Errorf("ошибка файла = %v, сбой общего файла не должен её выставлять", results[0].Err)
		}
	})
}

// jsonLines читает общий файл ответов и возвращает непустые строки.
func jsonLines(tb testing.TB, path string) []string {
	tb.Helper()

	raw, err := os.ReadFile(path)
	if err != nil {
		tb.Fatalf("чтение %s: %v", filepath.Base(path), err)
	}

	lines := make([]string, 0, strings.Count(string(raw), "\n"))
	for _, line := range strings.Split(string(raw), "\n") {
		if line == "" {
			continue
		}
		lines = append(lines, line)
	}

	return lines
}

// compactJSON — эталонное уплотнение стандартной библиотеки.
func compactJSON(tb testing.TB, body []byte) string {
	tb.Helper()

	var out bytes.Buffer
	if err := json.Compact(&out, body); err != nil {
		tb.Fatalf("эталонное уплотнение: %v", err)
	}

	return out.String()
}
