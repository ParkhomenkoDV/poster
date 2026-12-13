package logger

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGetLevel(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    slog.Level
		wantErr bool
	}{
		{"debug", "debug", slog.LevelDebug, false},
		{"DEBUG upper", "DEBUG", slog.LevelDebug, false},
		{"info", "info", slog.LevelInfo, false},
		{"empty → off", "", levelOff, false},
		{"warn", "warn", slog.LevelWarn, false},
		{"warning", "warning", slog.LevelWarn, false},
		{"error", "error", slog.LevelError, false},
		{"fatal alias", "fatal", slog.LevelError, false},
		{"off", "off", levelOff, false},
		{"spaces trimmed", "  info  ", slog.LevelInfo, false},
		{"unknown", "trace", 0, true},
		{"unknown garbage", "verbose", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := getLevel(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("getLevel(%q) expected error, got %v", tt.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("getLevel(%q) unexpected error: %v", tt.input, err)
			}
			if got != tt.want {
				t.Errorf("getLevel(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestNew_OffLevel(t *testing.T) {
	l, closeFn, err := New("off", "", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if l == nil {
		t.Fatal("logger is nil")
	}
	l.Info("must not appear") // DiscardHandler — просто не должно паниковать
	if err := closeFn(); err != nil {
		t.Errorf("close: %v", err)
	}
}

func TestNew_UnknownLevel(t *testing.T) {
	_, _, err := New("trace", filepath.Join(t.TempDir(), "log.json"), false)
	if err == nil {
		t.Fatal("expected error for unknown level")
	}
}

func TestNew_EmptyOutputFile(t *testing.T) {
	_, _, err := New("info", "", false)
	if err == nil {
		t.Fatal("expected error for empty output file")
	}
}

// readFirstRecord читает первую JSON-запись из файла.
func readFirstRecord(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 0 || lines[0] == "" {
		t.Fatalf("no records in file %s", path)
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return rec
}

func TestNew_AddSourceDefaultOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.json")
	l, closeFn, err := New("info", path, false)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	l.Info("hello")
	if err := closeFn(); err != nil {
		t.Fatalf("close: %v", err)
	}

	rec := readFirstRecord(t, path)
	if _, ok := rec["source"]; ok {
		t.Errorf("source must be absent, got: %v", rec["source"])
	}
}

func TestNew_AddSourceEnabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.json")
	l, closeFn, err := New("info", path, true)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	l.Info("hello")
	if err := closeFn(); err != nil {
		t.Fatalf("close: %v", err)
	}

	rec := readFirstRecord(t, path)
	src, ok := rec["source"].(map[string]any)
	if !ok {
		t.Fatalf("source must be present, got: %v", rec["source"])
	}
	if _, ok := src["file"]; !ok {
		t.Errorf("source.file missing: %v", src)
	}
	if _, ok := src["line"]; !ok {
		t.Errorf("source.line missing: %v", src)
	}
}

func TestNew_LevelFiltering(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.json")
	l, closeFn, err := New("warn", path, false)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	l.Debug("dropped")
	l.Info("dropped")
	l.Warn("kept-warn")
	l.Error("kept-error")
	if err := closeFn(); err != nil {
		t.Fatalf("close: %v", err)
	}

	data, _ := os.ReadFile(path)
	s := string(data)
	if strings.Contains(s, "dropped") {
		t.Errorf("debug/info must be filtered, got: %s", s)
	}
	if !strings.Contains(s, "kept-warn") || !strings.Contains(s, "kept-error") {
		t.Errorf("expected warn and error, got: %s", s)
	}

	// Регрессия: warn должен иметь уровень WARN, а не ERROR
	rec := readFirstRecord(t, path)
	if lvl, ok := rec["level"].(string); !ok || lvl != "WARN" {
		t.Errorf("expected level WARN for warn call, got %v", rec["level"])
	}
}

func TestNew_AppendMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.json")

	l1, close1, err := New("info", path, false)
	if err != nil {
		t.Fatalf("New 1: %v", err)
	}
	l1.Info("first")
	if err := close1(); err != nil {
		t.Fatalf("close 1: %v", err)
	}

	l2, close2, err := New("info", path, false)
	if err != nil {
		t.Fatalf("New 2: %v", err)
	}
	l2.Info("second")
	if err := close2(); err != nil {
		t.Fatalf("close 2: %v", err)
	}

	data, _ := os.ReadFile(path)
	s := string(data)
	if !strings.Contains(s, "first") || !strings.Contains(s, "second") {
		t.Errorf("append mode failed, got: %s", s)
	}
}

func TestNew_CloseIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.json")
	_, closeFn, err := New("info", path, false)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := closeFn(); err != nil {
		t.Errorf("first close: %v", err)
	}
	if err := closeFn(); err != nil {
		t.Errorf("second close: %v", err)
	}
}
