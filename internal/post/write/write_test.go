package write

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"poster/internal/config"
)

// TestWrite проверяет запись тела ответа в файл директории ответа.
func TestWrite(t *testing.T) {
	body := []byte(`{"ok":true}`)

	t.Run("json сохраняет тело как есть", func(t *testing.T) {
		dir := t.TempDir()
		buf := &Buffers{}

		if err := Write(config.Config{Res: dir, Flags: config.Flags{Indent: false}}, "1.json", 200, body, buf); err != nil {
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
		buf := &Buffers{}
		src := []byte(`{"a":1}`)

		if err := Write(config.Config{Res: dir, Flags: config.Flags{Indent: true}}, "1.json", 200, src, buf); err != nil {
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

	t.Run("ошибка каталога сообщается", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "nope")

		err := Write(config.Config{Res: missing, Flags: config.Flags{Indent: false}}, "1.json", 200, body, &Buffers{})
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
