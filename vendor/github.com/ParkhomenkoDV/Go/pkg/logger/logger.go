package logger

import (
	"fmt"
	"log/slog"
	"math"
	"os"
	"strings"
	"sync"
)

// levelOff — маркерное значение, означающее «логирование выключено».
const levelOff = slog.Level(math.MaxInt)

// New создаёт логгер по имени уровня и пути к файлу лога.
// Возвращает логгер, функцию закрытия и ошибку.
func New(levelName, outputFile string, addSource bool) (*slog.Logger, func() error, error) {
	level, err := getLevel(levelName)
	if err != nil {
		return nil, nil, err
	}

	if level == levelOff {
		return slog.New(slog.DiscardHandler), func() error { return nil }, nil
	}

	file, err := os.OpenFile(outputFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, nil, fmt.Errorf("открытие файла логов %s: %w", outputFile, err)
	}

	handler := slog.NewJSONHandler(file, &slog.HandlerOptions{
		Level:     level,
		AddSource: addSource,
	})
	return slog.New(handler), sync.OnceValue(file.Close), nil
}

// getLevel разбирает имя уровня логирования.
func getLevel(levelName string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(levelName)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error", "fatal":
		return slog.LevelError, nil
	case "", "off":
		return levelOff, nil
	default:
		return 0, fmt.Errorf("неизвестный уровень логирования %q", levelName)
	}
}
