package config

import (
	"errors"
	"fmt"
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

	ErrEmptyRes = errors.New("result directory must not be empty")
	ErrResEqReq = errors.New("res must not equal req")
)

type format uint8

const (
	formatNone         = 0         // ответы не сохраняются.
	formatJSON  format = 1 << iota // /<name>.json
	formatPB                       // /<name>.pb
	formatJSONL                    // /responses.jsonl
)

type Config struct {
	Dirs   []string `doc:"Список с путями до файлов"`
	Res    string   `doc:"Директория с ответами"`
	Format format
	flags
}

// Конструктор конфигурации.
func New(res string) (Config, error) {
	if res == "" { // Директория с ответами обязана существовать
		return Config{}, ErrEmptyRes
	}

	flags, err := parse(os.Args[1:])
	if err != nil {
		return Config{}, err
	}
	normalize(&flags)
	if err := validate(flags); err != nil {
		return Config{}, err
	}

	parentDir := filepath.Dir(flags.req)
	resDir := filepath.Join(parentDir, res)
	if filepath.Clean(resDir) == filepath.Clean(flags.req) { // совпадение директорий запросов и ответов запрещено
		return Config{}, fmt.Errorf("%w: res=%s, req=%s", ErrResEqReq, resDir, flags.req)
	}

	dirs, err := getDirs(flags.req)
	if err != nil {
		return Config{}, err
	}

	return Config{
		flags:  flags,
		Dirs:   dirs,
		Res:    resDir,
		Format: getFormat(flags),
	}, nil
}

// getDirs возвращает:
// - пути до запросов, если передана директория
// - путь до запроса, если передан файл
func getDirs(req string) ([]string, error) {
	info, err := os.Stat(req)
	if err != nil {
		return nil, fmt.Errorf("req=%s: %w", req, err)
	}
	if !info.IsDir() && !strings.EqualFold(filepath.Ext(req), ".json") {
		return []string{req}, nil
	}
	return filepath.Glob(filepath.Join(req, "*json"))
}

func getFormat(f flags) (form format) {
	if f.JSON {
		form |= formatJSON
	}
	if f.PB {
		form |= formatPB
	}
	if f.JSONL {
		form |= formatJSONL
	}
	return form
}
