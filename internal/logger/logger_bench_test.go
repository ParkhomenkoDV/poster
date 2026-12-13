package logger

import (
	"log/slog"
	"path/filepath"
	"testing"
)

// bLogger — вспомогательная функция: создаёт логгер и регистрирует закрытие.
func bLogger(b *testing.B, level string, addSource bool) *slog.Logger {
	b.Helper()
	path := filepath.Join(b.TempDir(), "bench.log")
	l, closeFn, err := New(level, path, addSource)
	if err != nil {
		b.Fatalf("New: %v", err)
	}
	b.Cleanup(func() {
		if err := closeFn(); err != nil {
			b.Errorf("close: %v", err)
		}
	})
	return l
}

// BenchmarkGetLevel — стоимость разбора имени уровня.
func BenchmarkGetLevel(b *testing.B) {
	levels := []string{"debug", "info", "warn", "warning", "error", "fatal", "off", "", "  INFO  "}
	b.ReportAllocs()
	for _, name := range levels {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := getLevel(name); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkNew — стоимость создания логгера (открытие файла).
func BenchmarkNew(b *testing.B) {
	dir := b.TempDir()
	path := filepath.Join(dir, "new.log")
	b.ReportAllocs()

	for b.Loop() {
		_, closeFn, err := New("info", path, false)
		if err != nil {
			b.Fatal(err)
		}
		_ = closeFn()
	}
}

// BenchmarkNew_Off — создание логгера с off (DiscardHandler, файл не открывается).
func BenchmarkNew_Off(b *testing.B) {
	b.ReportAllocs()

	for b.Loop() {
		_, closeFn, err := New("off", "", false)
		if err != nil {
			b.Fatal(err)
		}
		_ = closeFn()
	}
}

// BenchmarkLog_AddSource — влияние AddSource на стоимость записи.
func BenchmarkLog_AddSource(b *testing.B) {
	cases := []struct {
		name      string
		addSource bool
	}{
		{"NoSource", false},
		{"WithSource", true},
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			l := bLogger(b, "debug", c.addSource)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				l.Info("benchmark message", "key", "value", "n", i)
			}
		})
	}
}

// BenchmarkLog_Levels — стоимость записи на разных уровнях (фильтрация).
func BenchmarkLog_Levels(b *testing.B) {
	cases := []struct {
		name     string
		logLevel string
		logFn    func(*slog.Logger)
	}{
		{"Debug_at_Debug", "debug", func(l *slog.Logger) { l.Debug("m") }},
		{"Info_at_Debug", "debug", func(l *slog.Logger) { l.Info("m") }},
		{"Debug_at_Info_filtered", "info", func(l *slog.Logger) { l.Debug("m") }},
		{"Info_at_Info", "info", func(l *slog.Logger) { l.Info("m") }},
		{"Warn_at_Info", "info", func(l *slog.Logger) { l.Warn("m") }},
		{"Error_at_Info", "info", func(l *slog.Logger) { l.Error("m") }},
		{"Info_at_Warn_filtered", "warn", func(l *slog.Logger) { l.Info("m") }},
		{"Error_at_Off_filtered", "off", func(l *slog.Logger) { l.Error("m") }},
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			l := bLogger(b, c.logLevel, false)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				c.logFn(l)
			}
		})
	}
}

// BenchmarkLog_WithAttrs — накладные расходы структурного логирования.
func BenchmarkLog_WithAttrs(b *testing.B) {
	l := bLogger(b, "info", false)
	b.Run("Plain", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			l.Info("message", "k", "v")
		}
	})
	b.Run("WithAttrs", func(b *testing.B) {
		child := l.With("service", "api", "version", "1.0")
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			child.Info("message", "k", "v")
		}
	})
	b.Run("WithGroup", func(b *testing.B) {
		child := l.WithGroup("req").With("id", 42)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			child.Info("message", "k", "v")
		}
	})
}

// BenchmarkDiscard — базовая стоимость DiscardHandler (off).
func BenchmarkDiscard(b *testing.B) {
	l := slog.New(slog.DiscardHandler)
	b.ReportAllocs()

	for b.Loop() {
		l.Info("message", "k", "v")
	}
}

// BenchmarkLogParallel — конкурентная запись (файл общий, но хендлер потокобезопасен).
func BenchmarkLogParallel(b *testing.B) {
	l := bLogger(b, "info", false)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			l.Info("parallel message", "k", "v")
		}
	})
}

// BenchmarkClose — стоимость закрытия (sync.OnceValue).
func BenchmarkClose(b *testing.B) {
	dir := b.TempDir()
	path := filepath.Join(dir, "close.log")
	b.ReportAllocs()

	for b.Loop() {
		_, closeFn, err := New("info", path, false)
		if err != nil {
			b.Fatal(err)
		}
		_ = closeFn()
	}
}

// BenchmarkCloseRepeated — повторный close (должен быть очень дешёвым).
func BenchmarkCloseRepeated(b *testing.B) {
	path := filepath.Join(b.TempDir(), "close.log")
	_, closeFn, err := New("info", path, false)
	if err != nil {
		b.Fatal(err)
	}
	_ = closeFn() // первый вызов — реальное закрытие
	b.ReportAllocs()

	for b.Loop() {
		_ = closeFn()
	}
}
