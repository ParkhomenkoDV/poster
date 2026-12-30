package main

// Регрессионные тесты всего проекта сквозным прогоном собранного бинарника.
//
// Бинарник собирается один раз на весь прогон тестов и запускается как подпроцесс
// против httptest-серверов-фикстур из internal/server. Проверяются контракты, видимые
// пользователю: форматы записи ответов (-json/-pb/-jsonl/-indent), флаги (-valid,
// -log), коды завершения (0/1), поведение на бракованных заявках, серверных ошибках,
// таймауте и на сигнале.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"poster/internal/post/write"
	"poster/internal/proto"
	"poster/internal/server"
	"poster/internal/utils"
)

// summary — разобранные цифры из строки «📊 ИТОГО: …».
type summary struct {
	success   int
	errs      int
	processed int
	total     int
}

// summaryRe вытаскивает «Успешно N | Ошибок N | Обработано N из N» из вывода.
//
// Искать нужно по всему выводу: прогресс-бар перед итогом стирает строку и не
// переводит строку, поэтому итог прилипает к последней строке бара.
var summaryRe = regexp.MustCompile(
	`Успешно (\d+) \| Ошибок (\d+) \| Обработано (\d+) из (\d+)`,
)

// buildOnce собирает бинарник один раз на весь прогон тестов.
var buildOnce = sync.OnceValues(func() (string, error) {
	bin := filepath.Join(os.TempDir(), fmt.Sprintf("poster-e2e-%d", os.Getpid()), "poster")

	out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("сборка: %v: %s", err, truncate(string(out)))
	}

	return bin, nil
})

func mainBinary(tb testing.TB) string {
	tb.Helper()

	bin, err := buildOnce()
	if err != nil {
		tb.Fatal(err)
	}

	return bin
}

func runMain(tb testing.TB, args ...string) (int, string) {
	tb.Helper()

	return runIn(tb, tb.TempDir(), args...)
}

func runIn(tb testing.TB, dir string, args ...string) (int, string) {
	tb.Helper()

	cmd := exec.Command(mainBinary(tb), args...)
	cmd.Dir = dir

	out, err := cmd.CombinedOutput()

	return exitCode(err), string(out)
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}

	exitErr, ok := err.(*exec.ExitError)
	if !ok {
		return -1
	}

	return exitErr.ExitCode()
}

// makeReqDir создаёт каталог заявок: dir/requests с count файлами по size байт.
// Каталог ответов бинарник создаёт рядом с каталогом заявок под неизменным именем.
func makeReqDir(tb testing.TB, size, count int) (req, resDir string) {
	tb.Helper()

	root := tb.TempDir()
	req = filepath.Join(root, "requests")
	if err := os.MkdirAll(req, 0755); err != nil {
		tb.Fatal(err)
	}
	if err := utils.MakeFilesInDir(req, size, count); err != nil {
		tb.Fatal(err)
	}

	// Имя «responses» дублируется явно: константа пакета main здесь не нужна,
	// а именованный возврат res затенял бы её.
	return req, filepath.Join(root, "responses")
}

// parseSummary разбирает итоговый отчёт прогона; отсутствие строки ИТОГО — ошибка теста.
func parseSummary(tb testing.TB, out string) summary {
	tb.Helper()

	m := summaryRe.FindStringSubmatch(out)
	if m == nil {
		tb.Fatalf("в выводе нет строки ИТОГО: %s", truncate(out))
	}

	nums := make([]int, len(m)-1)
	for i := range nums {
		n, err := strconvAtoi(m[i+1])
		if err != nil {
			tb.Fatalf("разбор итога %q: %v", m[i+1], err)
		}
		nums[i] = n
	}

	return summary{success: nums[0], errs: nums[1], processed: nums[2], total: nums[3]}
}

func strconvAtoi(s string) (int, error) {
	var n int
	_, err := fmt.Sscanf(s, "%d", &n)
	return n, err
}

func readFile(tb testing.TB, path string) string {
	tb.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		tb.Fatalf("чтение %s: %v", path, err)
	}

	return string(data)
}

func TestMainFormatJSON(t *testing.T) {
	srv, served := server.Echo()
	t.Cleanup(srv.Close)

	req, res := makeReqDir(t, 128, 2)

	code, out := runMain(t, "-url", srv.URL, "-req", req, "-json", "-workers", "1")

	if code != exitOK {
		t.Fatalf("код %d, ожидался 0: %s", code, truncate(out))
	}
	if s := parseSummary(t, out); s.success != 2 || s.errs != 0 || s.processed != 2 || s.total != 2 {
		t.Errorf("итог %+v: ожидалось 2 успеха, 0 ошибок, 2 из 2", s)
	}

	if got := int(served.Load()); got != 2 {
		t.Errorf("сервер получил %d запросов, ожидалось 2", got)
	}

	entries, err := os.ReadDir(res)
	if err != nil {
		t.Fatalf("каталог ответов %s: %v", res, err)
	}
	if len(entries) != 2 {
		t.Fatalf("на диске %d файлов, ожидалось 2", len(entries))
	}

	// Echo возвращает тело запроса: файл ответа обязан совпадать с файлом заявки.
	want := readFile(t, filepath.Join(req, "0.json"))
	if got := readFile(t, filepath.Join(res, "0.json")); got != want {
		t.Errorf("тело 0.json не совпало с заявкой:\n%s\n%s", got, want)
	}
}

func TestMainFormatPB(t *testing.T) {
	srv, _ := server.Status(200, `{"key":"value"}`)
	t.Cleanup(srv.Close)

	req, res := makeReqDir(t, 128, 1)

	code, out := runMain(t, "-url", srv.URL, "-req", req, "-pb", "-workers", "1")

	if code != exitOK {
		t.Fatalf("код %d, ожидался 0: %s", code, truncate(out))
	}

	data, err := os.ReadFile(filepath.Join(res, "0.pb"))
	if err != nil {
		t.Fatalf("чтение 0.pb: %v", err)
	}

	var env proto.Response
	if err := proto.Unmarshal(data, &env); err != nil {
		t.Fatalf("разбор конверта: %v", err)
	}
	if env.Status != 200 || env.Name != "0.json" || string(env.Body) != `{"key":"value"}` {
		t.Errorf("конверт %+v, ожидался status=200 name=0.json body=%q", env, `{"key":"value"}`)
	}
}

func TestMainFormatJSONL(t *testing.T) {
	srv, _ := server.Echo()
	t.Cleanup(srv.Close)

	req, res := makeReqDir(t, 128, 3)

	code, out := runMain(t, "-url", srv.URL, "-req", req, "-jsonl", "-workers", "1")

	if code != exitOK {
		t.Fatalf("код %d, ожидался 0: %s", code, truncate(out))
	}
	if s := parseSummary(t, out); s.success != 3 {
		t.Errorf("итог %+v: ожидалось 3 успеха", s)
	}

	lines := strings.Split(strings.TrimRight(readFile(t, filepath.Join(res, write.JSONLFile)), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("в %s %d строк, ожидалось 3", write.JSONLFile, len(lines))
	}

	for i, line := range lines {
		var rec struct {
			Name   string          `json:"name"`
			Status int             `json:"status"`
			Body   json.RawMessage `json:"body"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("строка %d: разбор %q: %v", i, truncate(line), err)
		}
		if rec.Name != fmt.Sprintf("%d.json", i) || rec.Status != 200 {
			t.Errorf("строка %d: %+v, ожидался name=%d.json status=200", i, rec, i)
		}
		if !json.Valid(rec.Body) {
			t.Errorf("строка %d: тело не JSON: %s", i, truncate(string(rec.Body)))
		}
	}

	entries, err := os.ReadDir(res)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("в каталоге ответов %d файлов, ожидался только %s", len(entries), write.JSONLFile)
	}
}

// TestMainFormatCombined фиксирует: форматы разрешены вместе и пишут в один
// каталог ответов без взаимного вмешательства.
func TestMainFormatCombined(t *testing.T) {
	srv, _ := server.Status(200, `{"key":"value"}`)
	t.Cleanup(srv.Close)

	req, res := makeReqDir(t, 128, 1)

	code, out := runMain(t, "-url", srv.URL, "-req", req, "-json", "-pb", "-jsonl", "-workers", "1")

	if code != exitOK {
		t.Fatalf("код %d, ожидался 0: %s", code, truncate(out))
	}

	for _, name := range []string{"0.json", "0.pb", write.JSONLFile} {
		if _, err := os.Stat(filepath.Join(res, name)); err != nil {
			t.Errorf("нет файла %s: %v", name, err)
		}
	}
}

func TestMainFormatNoneLeavesNoResponses(t *testing.T) {
	srv, served := server.Echo()
	t.Cleanup(srv.Close)

	req, res := makeReqDir(t, 128, 1)

	code, out := runMain(t, "-url", srv.URL, "-req", req, "-workers", "1")

	if code != exitOK {
		t.Fatalf("код %d, ожидался 0: %s", code, truncate(out))
	}
	if s := parseSummary(t, out); s.success != 1 {
		t.Errorf("итог %+v: ожидался 1 успех", s)
	}
	if int(served.Load()) != 1 {
		t.Errorf("запрос не ушёл: сервер получил %d", served.Load())
	}

	entries, err := os.ReadDir(res)
	if err != nil {
		t.Fatalf("каталог ответов: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("без флагов формата на диске %d файлов, ожидалось 0", len(entries))
	}
}

func TestMainIndent(t *testing.T) {
	srv, _ := server.Status(200, `{"a":{"b":1}}`)
	t.Cleanup(srv.Close)

	req, res := makeReqDir(t, 128, 1)

	code, out := runMain(t, "-url", srv.URL, "-req", req, "-json", "-indent", "-workers", "1")

	if code != exitOK {
		t.Fatalf("код %d, ожидался 0: %s", code, truncate(out))
	}

	got := readFile(t, filepath.Join(res, "0.json"))
	if !strings.Contains(got, "\n") || !strings.Contains(got, `"b": 1`) {
		t.Errorf("ответ не отформатирован:\n%s", got)
	}
}

func TestMainValid(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		wantSuccess int
		wantErrs    int
		wantOnDisk  bool // бракованное тело остаётся на диске для разбора
	}{
		{
			name:        "валидный ответ проходит",
			body:        `{"ok":true}`,
			wantSuccess: 1,
			wantErrs:    0,
			wantOnDisk:  true,
		},
		{
			name:        "не-JSON ответ — ошибка файла, ответ сохранён",
			body:        "не-json",
			wantSuccess: 0,
			wantErrs:    1,
			wantOnDisk:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, _ := server.Status(200, tt.body)
			t.Cleanup(srv.Close)

			req, res := makeReqDir(t, 128, 1)

			code, out := runMain(t, "-url", srv.URL, "-req", req, "-valid", "-json", "-workers", "1")

			if code != exitOK {
				t.Fatalf("код %d, ожидался 0: %s", code, truncate(out))
			}

			s := parseSummary(t, out)
			if s.success != tt.wantSuccess || s.errs != tt.wantErrs {
				t.Errorf("итог %+v: ожидалось %d успеха, %d ошибок", s, tt.wantSuccess, tt.wantErrs)
			}

			_, err := os.Stat(filepath.Join(res, "0.json"))
			if (err == nil) != tt.wantOnDisk {
				t.Errorf("0.json на диске: %v, ожидалось %v", err == nil, tt.wantOnDisk)
			}
		})
	}
}

func TestMainNon2xxIsFileError(t *testing.T) {
	srv, served := server.Status(500, "server boom")
	t.Cleanup(srv.Close)

	req, _ := makeReqDir(t, 128, 1)

	dir := t.TempDir()
	code, out := runIn(t, dir, "-url", srv.URL, "-req", req, "-json", "-log", "error", "-workers", "1")

	// Ошибки отдельных файлов код завершения не меняют.
	if code != exitOK {
		t.Fatalf("код %d, ожидался 0: %s", code, truncate(out))
	}

	s := parseSummary(t, out)
	if s.success != 0 || s.errs != 1 {
		t.Errorf("итог %+v: ожидалось 0 успеха, 1 ошибка", s)
	}
	if int(served.Load()) != 1 {
		t.Errorf("запрос не ушёл: сервер получил %d", served.Load())
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, "log.json")), "HTTP status: 500") {
		t.Error("в логе ошибки нет статуса 500")
	}
}

func TestMainInvalidRequestIsFileError(t *testing.T) {
	srv, served := server.Echo()
	t.Cleanup(srv.Close)

	req, _ := makeReqDir(t, 128, 2)
	if err := os.WriteFile(filepath.Join(req, "bad.json"), []byte("{"), 0644); err != nil {
		t.Fatal(err)
	}

	code, out := runMain(t, "-url", srv.URL, "-req", req, "-json", "-workers", "1")

	if code != exitOK {
		t.Fatalf("код %d, ожидался 0: %s", code, truncate(out))
	}

	s := parseSummary(t, out)
	if s.success != 2 || s.errs != 1 {
		t.Errorf("итог %+v: ожидалось 2 успеха, 1 ошибка", s)
	}

	// Бракованная заявка не должна уходить на сервер.
	if got := int(served.Load()); got != 2 {
		t.Errorf("сервер получил %d запросов, ожидалось 2 (бракованная не уходит)", got)
	}
}

func TestMainNoRequests(t *testing.T) {
	empty := t.TempDir()

	// Прогон без заявок — штатное завершение; сообщение уходит в лог-файл.
	dir := t.TempDir()
	code, out := runIn(t, dir, "-req", empty, "-log", "info", "-workers", "1")

	if code != exitOK {
		t.Fatalf("код %d, ожидался 0: %s", code, truncate(out))
	}

	logData := readFile(t, filepath.Join(dir, "log.json"))
	if !strings.Contains(logData, "не найдено JSON файлов") {
		t.Errorf("в логе нет сообщения о пустом каталоге: %s", truncate(logData))
	}
}

func TestMainBadFlagsExitError(t *testing.T) {
	req, _ := makeReqDir(t, 128, 1)

	tests := []struct {
		name string
		flag string
		arg  string
	}{
		{name: "недопустимый URL", flag: "-url", arg: "://сломанный"},
		{name: "отрицательное число воркеров", flag: "-workers", arg: "-1"},
		{name: "нулевой таймаут", flag: "-timeout", arg: "0"},
		{name: "неизвестный уровень лога", flag: "-log", arg: "trace"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out := runMain(t, "-req", req, tt.flag, tt.arg)

			if code != exitError {
				t.Errorf("код %d, ожидался 1: %s", code, truncate(out))
			}
			if !strings.Contains(out, "Ошибка конфигурации") {
				t.Errorf("нет сообщения об ошибке конфигурации: %s", truncate(out))
			}
		})
	}
}

// TestMainInterrupt фиксирует контракт: рассылка, остановленная сигналом,
// завершается кодом 1 и сообщением об остановке.
func TestMainInterrupt(t *testing.T) {
	srv, inflight, release := server.Blocked()
	defer srv.Close()
	// Хендлеры держат соединение до release: закрыть сервер раньше нельзя — Close ждёт хендлеры.
	defer func() { close(release) }()

	req, _ := makeReqDir(t, 128, 50)

	cmd := exec.Command(
		mainBinary(t),
		"-url", srv.URL, "-req", req, "-json", "-workers", "1", "-timeout", "30",
	)
	cmd.Dir = t.TempDir()
	cmd.WaitDelay = 5 * time.Second

	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &out

	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	select {
	case <-inflight: // первый запрос дошёл до сервера — можно прерывать
	case <-time.After(10 * time.Second):
		t.Fatal("запрос не дошёл до сервера")
	}

	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatalf("сигнал: %v", err)
	}

	err := cmd.Wait()
	if err == nil {
		t.Fatalf("прогон завершился успехом, ожидался exitError: %s", truncate(out.String()))
	}
	if code := exitCode(err); code != exitError {
		t.Errorf("код %d, ожидался 1: %s", code, truncate(out.String()))
	}
	if !strings.Contains(out.String(), "Рассылка остановлена по сигналу") {
		t.Errorf("нет сообщения об остановке: %s", truncate(out.String()))
	}
}

func TestMainTimeoutIsFileError(t *testing.T) {
	// Сервер молчит дольше таймаута клиента: ответ приходит после отмены запроса.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	req, _ := makeReqDir(t, 128, 1)

	dir := t.TempDir()
	code, out := runIn(t, dir, "-url", srv.URL, "-req", req, "-json", "-timeout", "1", "-log", "error", "-workers", "1")

	if code != exitOK {
		t.Fatalf("код %d, ожидался 0: %s", code, truncate(out))
	}

	s := parseSummary(t, out)
	if s.success != 0 || s.errs != 1 {
		t.Errorf("итог %+v: ожидалось 1 ошибка таймаута", s)
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, "log.json")), "отправка запроса") {
		t.Error("в логе ошибки нет этапа отправки")
	}
}

// TestMainLogWrittenToFile фиксирует: с -log <уровень> прогон пишет JSON-лог
// в log.json в рабочем каталоге процесса.
func TestMainLogWrittenToFile(t *testing.T) {
	srv, _ := server.Echo()
	t.Cleanup(srv.Close)

	req, _ := makeReqDir(t, 128, 1)

	dir := t.TempDir()

	code, out := runIn(t, dir, "-url", srv.URL, "-req", req, "-json", "-log", "info", "-workers", "1")

	if code != exitOK {
		t.Fatalf("код %d, ожидался 0: %s", code, truncate(out))
	}

	file, err := os.Open(filepath.Join(dir, "log.json"))
	if err != nil {
		t.Fatalf("лог-файл не создан: %v", err)
	}
	defer file.Close()

	var messages []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var entry struct {
			Level string `json:"level"`
			Msg   string `json:"msg"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &entry); err != nil {
			t.Fatalf("строка лога не JSON: %s", truncate(scanner.Text()))
		}
		messages = append(messages, entry.Msg)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}

	if len(messages) == 0 {
		t.Fatal("лог пуст")
	}

	found := false
	for _, msg := range messages {
		if strings.Contains(msg, "Логгер инициализирован") {
			found = true
		}
	}
	if !found {
		t.Errorf("в логе нет записи инициализации: %v", messages)
	}
}
