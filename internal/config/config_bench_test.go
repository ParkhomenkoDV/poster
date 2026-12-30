package config

import (
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkParse измеряет разбор аргументов командной строки.
func BenchmarkParse(b *testing.B) {
	args := []string{"-url", "http://localhost:8080/execute", "-req", "requests", "-json", "-workers", "4"}

	b.ReportAllocs()
	b.ResetTimer()

	for b.Loop() {
		if _, err := parse(args); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkNormalize измеряет нормализацию пути запросов.
func BenchmarkNormalize(b *testing.B) {
	f := flags{req: "requests"}

	b.ReportAllocs()
	b.ResetTimer()

	for b.Loop() {
		normalize(&f)
	}
}

// BenchmarkValidate измеряет валидацию готовых флагов.
func BenchmarkValidate(b *testing.B) {
	f := flags{URL: "http://localhost:8080/execute", req: "requests", Log: "info", Timeout: 5, Workers: 4}

	b.ReportAllocs()
	b.ResetTimer()

	for b.Loop() {
		if err := validate(f); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkGetFormat измеряет сборку маски форматов из флагов.
func BenchmarkGetFormat(b *testing.B) {
	f := flags{JSON: true, PB: true, JSONL: true}

	b.ReportAllocs()
	b.ResetTimer()

	for b.Loop() {
		if getFormat(f) != FormatJSON|FormatPB|FormatJSONL {
			b.Fatal("неверная маска")
		}
	}
}

// BenchmarkGetDirs измеряет перечитывание каталога запросов.
func BenchmarkGetDirs(b *testing.B) {
	dir := b.TempDir()
	for i := range 32 {
		name := filepath.Join(dir, string(rune('a'+i%26))+string(rune('a'+i/26))+".json")
		if err := os.WriteFile(name, []byte("{}"), 0600); err != nil {
			b.Fatal(err)
		}
	}

	b.ReportAllocs()
	b.ResetTimer()

	for b.Loop() {
		if _, err := getDirs(dir); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkNew измеряет полную сборку конфигурации: разбор, валидацию и обход каталога.
func BenchmarkNew(b *testing.B) {
	dir := b.TempDir()
	reqDir := filepath.Join(dir, "requests")
	if err := os.Mkdir(reqDir, 0755); err != nil {
		b.Fatal(err)
	}
	for i := range 8 {
		name := filepath.Join(reqDir, string(rune('a'+i))+".json")
		if err := os.WriteFile(name, []byte("{}"), 0600); err != nil {
			b.Fatal(err)
		}
	}

	origArgs := os.Args
	origWD, err := os.Getwd()
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		os.Args = origArgs
		_ = os.Chdir(origWD)
	})
	if err := os.Chdir(dir); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()

	for b.Loop() {
		os.Args = []string{"cmd", "-req", "requests", "-json", "-workers", "2"}
		if _, err := New("responses"); err != nil {
			b.Fatal(err)
		}
	}
}
