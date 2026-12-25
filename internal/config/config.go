package config

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
)

var logLevels = []string{"", "debug", "info", "warn", "error"}

type Config struct {
	URL     string `doc:"Адрес сервера"`
	Req     string `doc:"Директория с запросами json или json файл запроса"`
	Log     string `doc:"Уровень логирования ('', 'debug', 'info', 'warn', 'error')"`
	Timeout int    `doc:"Max время для ответа"`
	Workers int    `doc:"Количество параллельных работников"`
	Valid   bool   `doc:"Проверка валидности ответа"`
	Indent  bool   `doc:"Форматирование ответа"`
	JSON    bool   `doc:"Формат сохранения ответов в .json"`
	PB      bool   `doc:"Формат сохранения ответов в .pb"`
	JSONL   bool   `doc:"Формат сохранения ответов в .jsonl"`
}

func New() (*Config, error) {
	flags, err := parse()
	if err != nil {
		return &Config{}, err
	}

	if flags.Req == "" {
		return &Config{}, fmt.Errorf("empty requests directory: %s", flags.Req)
	}
	if _, err := os.Stat(flags.Req); os.IsNotExist(err) {
		return &Config{}, fmt.Errorf("no found dir:%s", flags.Req)
	}
	if flags.Timeout <= 0 {
		return &Config{}, fmt.Errorf("timeout=%v must be > 0", flags.Timeout)
	}
	if flags.Workers < 1 {
		return &Config{}, fmt.Errorf("workers=%v must be >= 1", flags.Workers)
	}
	flags.Log = strings.ToLower(flags.Log)
	if !slices.Contains(logLevels, flags.Log) {
		return &Config{}, fmt.Errorf("log=%v must be one of %v", flags.Log, logLevels)
	}

	return flags, nil
}

func parse() (*Config, error) {
	url := flag.String(
		"url",
		"http://localhost:8080/execute",
		"Server address",
	)
	req := flag.String(
		"req",
		"requests",
		"Директория с запросами json",
	)
	valid := flag.Bool(
		"valid",
		false,
		"Valid response",
	)
	indent := flag.Bool(
		"indent",
		false,
		"Format response",
	)
	j := flag.Bool(
		"json",
		false,
		"Response format on disk '.json'",
	)
	pb := flag.Bool(
		"pb",
		false,
		"Response format on disk '.pb'",
	)
	jl := flag.Bool(
		"jsonl",
		false,
		"Response format on disk '.jsonl'",
	)
	timeout := flag.Int(
		"timeout",
		10,
		"Max response timeout in seconds",
	)
	workers := flag.Int(
		"workers",
		runtime.NumCPU(),
		"Number of parallel workers",
	)
	log := flag.String(
		"log",
		"",
		"Log level ('', 'debug', 'info', 'warn', 'error')",
	)

	flag.Parse()

	return &Config{
		URL:     *url,
		Req:     *req,
		Valid:   *valid,
		Indent:  *indent,
		JSON:    *j,
		PB:      *pb,
		JSONL:   *jl,
		Timeout: *timeout,
		Workers: *workers,
		Log:     *log,
	}, nil
}
