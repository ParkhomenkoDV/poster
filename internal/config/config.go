package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

var (
	logLevels = map[string]struct{}{
		"":      {},
		"debug": {},
		"info":  {},
		"warn":  {},
		"error": {},
	}

	ErrEmptyRes       = errors.New("result directory must not be empty")
	ErrEmptyReq       = errors.New("req must not be empty")
	ErrInvalidURL     = errors.New("invalid url")
	ErrInvalidTimeout = errors.New("timeout must be > 0")
	ErrInvalidWorkers = errors.New("workers must be >= 1")
	ErrInvalidLog     = errors.New("invalid log level")
	ErrResEqReq       = errors.New("res must not equal req")
)

type Config struct {
	Res string `doc:"Директория с ответами"`
	flags
}

// Конструктор конфигурации.
func New(res string) (cfg Config, err error) {
	if res == "" {
		return cfg, ErrEmptyRes
	}

	cfg.flags, err = parse(os.Args[1:])
	if err != nil {
		return cfg, err
	}

	normalize(&cfg)

	if err := validate(cfg); err != nil {
		return cfg, err
	}

	info, err := os.Stat(cfg.Req)
	switch {
	case err != nil:
		return cfg, fmt.Errorf("req=%s: %w", cfg.Req, err)
	case !info.IsDir() && !strings.EqualFold(filepath.Ext(cfg.Req), ".json"):
		return cfg, fmt.Errorf("req=%s must be a directory or a .json file", cfg.Req)
	}

	parentDir := filepath.Dir(cfg.Req)
	cfg.Res = filepath.Join(parentDir, res)
	if filepath.Clean(cfg.Res) == filepath.Clean(cfg.Req) {
		return cfg, fmt.Errorf("%w: res=%s, req=%s", ErrResEqReq, cfg.Res, cfg.Req)
	}

	return cfg, nil
}

// Нормализация значений.
func normalize(cfg *Config) {
	cfg.Log = strings.ToLower(cfg.Log)
}

// validate проверяет значения флагов.
func validate(cfg Config) error {
	if cfg.Req == "" {
		return ErrEmptyReq
	}

	if _, err := url.ParseRequestURI(cfg.URL); err != nil {
		return fmt.Errorf("%w: %q: %v", ErrInvalidURL, cfg.URL, err)
	}

	if cfg.Timeout == 0 {
		return ErrInvalidTimeout
	}

	if cfg.Workers < 1 {
		return ErrInvalidWorkers
	}

	if _, ok := logLevels[cfg.Log]; !ok {
		return fmt.Errorf(
			"%w: %q (want one of: \"\", debug, info, warn, error)",
			ErrInvalidLog, cfg.Log,
		)
	}

	return nil
}
