package config

import (
	"flag"
	"fmt"
	"runtime"
)

type flags struct {
	URL     string `doc:"Адрес сервера"`
	Req     string `doc:"Директория с запросами json или json файл запроса"`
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
		Req:     *req,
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
