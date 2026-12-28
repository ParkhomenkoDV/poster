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
	ErrReqType  = errors.New("req must be a directory or a .json file")
)

type Format uint8

const (
	FormatNone         = 0         // ответы не сохраняются.
	FormatJSON  Format = 1 << iota // /<name>.json
	FormatPB                       // /<name>.pb
	FormatJSONL                    // /responses.jsonl
)

type Config struct {
	Dirs   []string `doc:"Список с путями до файлов"`
	Res    string   `doc:"Директория с ответами"`
	Format Format
	flags
}

// Конструктор конфигурации.
func New(res string) (Config, error) {
	if res == "" { // Название директори с ответами не может быть пустой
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
	if !info.IsDir() {
		if !strings.EqualFold(filepath.Ext(req), ".json") {
			return nil, fmt.Errorf("%w: req=%s", ErrReqType, req)
		}
		return []string{req}, nil
	}

	entries, err := os.ReadDir(req)
	if err != nil {
		return nil, fmt.Errorf("req=%s: %w", req, err)
	}

	dirs := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			continue
		}
		dirs = append(dirs, filepath.Join(req, entry.Name()))
	}

	return dirs, nil
}

func getFormat(f flags) (form Format) {
	if f.JSON {
		form |= FormatJSON
	}
	if f.PB {
		form |= FormatPB
	}
	if f.JSONL {
		form |= FormatJSONL
	}
	return form
}
