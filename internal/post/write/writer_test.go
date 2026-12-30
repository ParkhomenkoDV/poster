package write

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestWriterLifecycle проверяет полный цикл Writer: блоки копятся, Flush отдаёт их писателю,
// Close дописывает файл и безопасен повторно.
func TestWriterLifecycle(t *testing.T) {
	dir := t.TempDir()
	w := New(dir)
	w.Start(2, 2)
	defer w.Close()

	buf := &Buffers{}
	w.append(buf, "1.json", 200, []byte(`{"ok":true}`))
	w.Flush(buf)

	if buf.chunk != nil {
		t.Error("после Flush блок воркера не обнулён")
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Errorf("повторный Close вернул %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "responses.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(got), "\n"), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], `"name":"1.json"`) {
		t.Errorf("файл = %q, ожидалась одна строка с name=1.json", got)
	}
}

// TestWriterNoChunks проверяет, что прогон без блоков не создаёт файл и Close не падает.
func TestWriterNoChunks(t *testing.T) {
	dir := t.TempDir()
	w := New(dir)
	w.Start(1, 2)

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "responses.jsonl")); !os.IsNotExist(err) {
		t.Errorf("файл создан без блоков: %v", err)
	}

	// Flush и Close без Start — штатный вызов при выключенном jsonl.
	var notStarted Writer
	notStarted.Flush(&Buffers{})
	if err := notStarted.Close(); err != nil {
		t.Errorf("Close без Start вернул %v", err)
	}
}

// TestWriterThreshold проверяет автопередачу полного блока писателю при достижении порога.
func TestWriterThreshold(t *testing.T) {
	dir := t.TempDir()
	w := New(dir)
	w.Start(1, 2)
	defer w.Close()

	buf := &Buffers{}
	w.append(buf, "big.json", 200, bytes.Repeat([]byte("a"), jsonlChunkSize))

	if buf.chunk != nil {
		t.Error("полный блок не передан писателю")
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "responses.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(got, []byte(`"name":"big.json"`)) {
		t.Error("блок не попал в файл")
	}
}

// TestWriterError проверяет, что сбой открытия файла сообщается из Close,
// а воркеры не зависают на приёме блоков после сбоя.
func TestWriterError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope")
	w := New(missing)
	w.Start(1, 2)

	buf := &Buffers{}
	w.append(buf, "1.json", 200, []byte(`{"ok":true}`))
	w.Flush(buf)

	if err := w.Close(); err == nil {
		t.Fatal("ожидалась ошибка открытия файла")
	}
}

// TestWriterPool проверяет возврат блока в пул и его повторное использование.
func TestWriterPool(t *testing.T) {
	dir := t.TempDir()
	w := New(dir)
	w.Start(1, 2)

	chunk := w.take(jsonlChunkSize)
	if cap(chunk.Bytes()) < jsonlChunkSize {
		t.Errorf("ёмкость блока %d, ожидалось не меньше %d", cap(chunk.Bytes()), jsonlChunkSize)
	}

	w.take(1) // пул пуст — берётся новый блок
	w.recycle(chunk)

	again := w.take(jsonlChunkSize)
	if again != chunk {
		t.Error("recycled-блок не переиспользован")
	}
	w.recycle(chunk)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestAppendJSONLine проверяет сборку строки ответа: уплотнение JSON-тела
// и экранирование не-JSON тела.
func TestAppendJSONLine(t *testing.T) {
	tests := []struct {
		name string
		body []byte
		want string
	}{
		{
			name: "json уплотняется",
			body: []byte("\n  {\"ok\": true}\n"),
			want: "{\"name\":\"1.json\",\"status\":200,\"body\":{\"ok\":true}}\n",
		},
		{
			name: "не-json экранируется строкой",
			body: []byte("<html>"),
			want: "{\"name\":\"1.json\",\"status\":200,\"body\":\"<html>\"}\n",
		},
		{
			name: "кавычки и управляющие символы",
			body: []byte("a\"b\\c\nd"),
			want: "{\"name\":\"1.json\",\"status\":200,\"body\":\"a\\\"b\\\\c\\nd\"}\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dst := &bytes.Buffer{}
			appendJSONLine(dst, "1.json", 200, test.body)
			if dst.String() != test.want {
				t.Errorf("строка = %q, ожидалось %q", dst.String(), test.want)
			}
		})
	}
}

// TestWriteJSONString проверяет экранирование: невалидный UTF-8 заменяется на \ufffd,
// а управляющие символы — юникод-эскейпом.
func TestWriteJSONString(t *testing.T) {
	// Ожидаемые эскейпы собираются программно:
	// литерал файла не должен содержать настоящих управляющих байтов.
	// writeJSONString пишет JSON с обрамляющими кавычками.
	controlEscapes := "\\u0001" + "\\u001f"

	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "обычная строка", in: `plain "quote"`, want: "\"plain \\\"quote\\\"\""},
		{name: "невалидный UTF-8", in: "\xff\xfe", want: "\"\\ufffd\\ufffd\""},
		{name: "control chars", in: "\x01\x1f", want: "\"" + controlEscapes + "\""},
		{name: "переносы и табуляция", in: "\n\r\t", want: "\"\\n\\r\\t\""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dst := &bytes.Buffer{}
			writeJSONString(dst, test.in)
			if dst.String() != test.want {
				t.Errorf("= %q, want %q", dst.String(), test.want)
			}
		})
	}
}
