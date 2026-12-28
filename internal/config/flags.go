package config

import (
	"errors"
	"flag"
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

type flags struct {
	URL     string `doc:"Адрес сервера"`
	req     string `doc:"Директория с запросами json или json файл запроса"`
	Log     string `doc:"Уровень логирования ('', 'debug', 'info', 'warn', 'error')"`
	Timeout uint64 `doc:"Max время для ответа"`
	Workers uint64 `doc:"Количество параллельных работников"`
	Valid   bool   `doc:"Проверка валидности ответа"`
	Indent  bool   `doc:"Форматирование ответа"`
	JSON    bool   `doc:"Формат сохранения ответов в .json"`
	PB      bool   `doc:"Формат сохранения ответов в .pb"`
	JSONL   bool   `doc:"Формат сохранения ответов в .jsonl"`
}

// parse разбирает args (обычно os.Args[1:]).
func parse(args []string) (flags, error) {
	fs := flag.NewFlagSet("config", flag.ContinueOnError)

	url := fs.String("url", "http://localhost:8080/execute", "Server address")
	req := fs.String("req", "requests", "Директория с запросами json")
	valid := fs.Bool("valid", false, "Valid response")
	indent := fs.Bool("indent", false, "Format response")
	jsonFmt := fs.Bool("json", false, "Response format on disk '.json'")
	pbFmt := fs.Bool("pb", false, "Response format on disk '.pb'")
	jlFmt := fs.Bool("jsonl", false, "Response format on disk '.jsonl'")
	timeout := fs.Uint64("timeout", 5, "Max response timeout in seconds")
	workers := fs.Uint64("workers", uint64(runtime.NumCPU()), "Number of parallel workers")
	logLevel := fs.String("log", "", "Log level ('', 'debug', 'info', 'warn', 'error')")

	if err := fs.Parse(args); err != nil {
		return flags{}, fmt.Errorf("parse flags: %w", err)
	}

	return flags{
		URL:     *url,
		req:     *req,
		Valid:   *valid,
		Indent:  *indent,
		JSON:    *jsonFmt,
		PB:      *pbFmt,
		JSONL:   *jlFmt,
		Timeout: *timeout,
		Workers: *workers,
		Log:     *logLevel,
	}, nil
}

// normalize - нормализирует входящие данные.
func normalize(f *flags) {
	if f.req != "" { // "" -> "."
		f.req = filepath.Clean(f.req) // "requests" = "requests/"
	}
	f.Log = strings.ToLower(f.Log)
}

var (
	ErrEmptyReq       = errors.New("req must not be empty")
	ErrInvalidURL     = errors.New("invalid url")
	ErrInvalidTimeout = errors.New("timeout must be > 0")
	ErrInvalidWorkers = errors.New("workers must be >= 1")
	ErrInvalidLog     = errors.New("invalid log level")
)

// validate проверяет значения флагов.
func validate(f flags) error {
	if f.req == "" {
		return ErrEmptyReq
	}

	if _, err := url.ParseRequestURI(f.URL); err != nil {
		return fmt.Errorf("%w: %q: %v", ErrInvalidURL, f.URL, err)
	}

	if f.Timeout == 0 {
		return ErrInvalidTimeout
	}

	if f.Workers < 1 {
		return ErrInvalidWorkers
	}

	if _, ok := logLevels[f.Log]; !ok {
		return fmt.Errorf(
			"%w: %q (want one of: \"\", debug, info, warn, error)",
			ErrInvalidLog, f.Log,
		)
	}

	return nil
}
