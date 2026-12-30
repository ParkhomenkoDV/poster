package write

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"poster/internal/config"
	"poster/internal/proto"
)

// TestWrite проверяет запись тела во все режимы маски форматов.
func TestWrite(t *testing.T) {
	body := []byte(`{"ok":true}`)

	t.Run("FormatNone не создаёт файлов", func(t *testing.T) {
		dir := t.TempDir()
		w := New(dir)
		buf := &Buffers{}

		if err := Write(config.FormatNone, false, &w, "1.json", 200, body, buf); err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Errorf("каталог не пуст: %d файлов", len(entries))
		}
	})

	t.Run("json сохраняет тело как есть", func(t *testing.T) {
		dir := t.TempDir()
		w := New(dir)
		buf := &Buffers{}

		if err := Write(config.FormatJSON, false, &w, "1.json", 200, body, buf); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(dir, "1.json"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, body) {
			t.Errorf("файл = %q, ожидалось %q", got, body)
		}
	})

	t.Run("json с -indent форматирует тело", func(t *testing.T) {
		dir := t.TempDir()
		w := New(dir)
		buf := &Buffers{}
		src := []byte(`{"a":1}`)

		if err := Write(config.FormatJSON, true, &w, "1.json", 200, src, buf); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(dir, "1.json"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(got, []byte("\n ")) {
			t.Errorf("тело не отформатировано: %q", got)
		}
	})

	t.Run("pb пишет конверт с именем .pb", func(t *testing.T) {
		dir := t.TempDir()
		w := New(dir)
		buf := &Buffers{}

		if err := Write(config.FormatPB, false, &w, "1.json", 201, body, buf); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(dir, "1.pb"))
		if err != nil {
			t.Fatal(err)
		}

		var envelope proto.Response
		if err := proto.Unmarshal(got, &envelope); err != nil {
			t.Fatalf("разбор конверта: %v", err)
		}
		if envelope.Status != 201 || envelope.Name != "1.json" || !bytes.Equal(envelope.Body, body) {
			t.Errorf("конверт = %+v, ожидалось status=201 name=1.json body=%q", envelope, body)
		}
	})

	t.Run("ошибка каталога сообщается", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "nope")
		w := New(missing)

		err := Write(config.FormatJSON, false, &w, "1.json", 200, body, &Buffers{})
		if err == nil {
			t.Fatal("ожидалась ошибка записи")
		}
	})
}

// TestIndentBody проверяет форматирование тела переиспользуемым буфером и его сброс.
func TestIndentBody(t *testing.T) {
	buf := &Buffers{}

	got := indentBody([]byte(`{"a":1}`), buf)
	if !bytes.Contains(got, []byte("\n ")) {
		t.Errorf("не отформатировано: %q", got)
	}

	if again := indentBody(got, buf); !bytes.Contains(again, []byte("\n ")) {
		t.Errorf("повторное форматирование потеряло отступ: %q", again)
	}

	raw := []byte("not json")
	if back := indentBody(raw, buf); !bytes.Equal(back, raw) {
		t.Errorf("не-JSON изменён: %q, ожидалось %q", back, raw)
	}
}
