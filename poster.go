package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"poster/internal/client"
	"poster/internal/config"
	"poster/internal/consts"

	"poster/internal/logger"
	"poster/internal/manager"

	"github.com/ParkhomenkoDV/Go/pkg/patterns/shutdown"
)

const res = "responses"    // Директория с результатами
const logFile = "log.json" // Файл, в который пишется JSON-лог.

func main() {
	cfg, err := config.New(res)
	if err != nil {
		fmt.Printf("Ошибка конфигурации %+v: %v", cfg, err)
		os.Exit(1)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Создание логгера
	lgr, closeLog, err := logger.New(cfg.Log, logFile, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Ошибка инициализации логгера: %v\n", err)
		os.Exit(1)
	}

	// Добавляем поля по умолчанию
	lgr = lgr.With(slog.String("app", "poster"), slog.Int("pid", os.Getpid()))

	defer func() {
		lgr.LogAttrs(ctx, slog.LevelInfo, "Приложение завершено")
		if err := closeLog(); err != nil {
			fmt.Fprintf(os.Stderr, "Закрытие файла логов %s: %v\n", logFile, err)
		}
	}()

	lgr.LogAttrs(ctx, slog.LevelInfo, "Логгер инициализирован",
		slog.String("file", logFile),
	)

	lgr.LogAttrs(ctx, slog.LevelInfo, "Запуск приложения",
		slog.Group("config",
			slog.String("url", cfg.URL),
			slog.String("req", cfg.Req),
			slog.String("res", cfg.Res),
			slog.Bool("valid", cfg.Valid),
			slog.Bool("indent", cfg.Indent),
			slog.Bool("json", cfg.JSON),
			slog.Bool("pb", cfg.PB),
			slog.Uint64("timeout", cfg.Timeout),
			slog.Uint64("workers", cfg.Workers),
			slog.String("level", cfg.Log),
			slog.String("file", logFile),
		),
	)

	shutdown.Graceful(ctx,
		shutdown.WithStops(), // TODO
		shutdown.WithTimeout(5*time.Second),
		shutdown.WithLogger(lgr),
	)

	if err := os.MkdirAll(cfg.Res, 0755); err != nil {
		lgr.LogAttrs(ctx, slog.LevelError, "Ошибка создания директории для ответов",
			slog.String("directory", cfg.Res),
			slog.Any("error", err.Error()),
		)
	}

	// Получение списка файлов
	fileDirs, err := filepath.Glob(filepath.Join(cfg.Req, "*.json"))
	if err != nil {
		lgr.LogAttrs(ctx, slog.LevelError, "Ошибка чтения директории с запросами",
			slog.String("directory", cfg.Req),
			slog.Any("error", err.Error()),
		)
		_ = closeLog()
		os.Exit(1)
	}

	if len(fileDirs) == 0 {
		lgr.LogAttrs(ctx, slog.LevelInfo, "В папке requests не найдено JSON файлов")
		return
	}
	lgr.LogAttrs(ctx, slog.LevelInfo, "Найдены файлы для отправки",
		slog.Int("count", len(fileDirs)),
		slog.Uint64("workers", cfg.Workers),
	)

	client, err := client.New(
		&http.Transport{
			MaxIdleConns:        int(cfg.Workers), // Максимальное общее количество "бездействующих" (idle) соединений в пуле ко всем хостам.
			MaxIdleConnsPerHost: int(cfg.Workers), // Максимальное количество idle-соединений к одному конкретному хосту.
			MaxConnsPerHost:     int(cfg.Workers), // Максимальное общее количество соединений к одному хосту (idle + active).

			WriteBufferSize: 64 * consts.KB,
			ReadBufferSize:  64 * consts.KB,

			IdleConnTimeout:       90 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
		},
		time.Duration(cfg.Timeout)*time.Second,
	)

	// Запускаем обработку
	m := manager.New(cfg)
	results := m.Post(ctx, fileDirs, client)
	totalDuration := time.Since(m.Birthdate)

	// Считаем статистику
	successCount, errorCount := 0, 0
	for _, result := range results {
		if result.Err != nil {
			errorCount++
			lgr.LogAttrs(ctx, slog.LevelError, "❌",
				slog.String("filename", result.FileName),
				slog.Any("error", result.Err),
			)
		} else {
			successCount++
			lgr.LogAttrs(ctx, slog.LevelInfo, "✅",
				slog.String("filename", result.FileName),
				slog.Int("statusCode", result.StatusCode),
				slog.Int64("duration", result.Duration.Milliseconds()),
			)
		}
	}

	fmt.Println()
	fmt.Printf("📊 ИТОГО: Успешно %d | Ошибок %d | Всего %d\n", successCount, errorCount, len(fileDirs))
	fmt.Printf("⏱️ Общее время: %v\n", totalDuration.Round(time.Millisecond))
	fmt.Printf("⚡ Скорость: %.2f файлов/сек\n", float64(len(fileDirs))/totalDuration.Seconds())
}
