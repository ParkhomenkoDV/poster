package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"poster/internal/client"
	"poster/internal/config"
	"poster/internal/consts"
	"poster/internal/post"

	"github.com/ParkhomenkoDV/Go/pkg/logger"
)

const res = "responses"    // Директория с результатами
const logFile = "log.json" // Файл, в который пишется JSON-лог.

const (
	exitOK    = 0
	exitError = 1
)

func main() {
	cfg, err := config.New(res)
	if err != nil {
		fmt.Printf("Ошибка конфигурации %+v: %v", cfg, err)
		os.Exit(exitError)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Создание логгера
	lgr, closeLog, err := logger.New(cfg.Log, logFile, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Ошибка инициализации логгера: %v\n", err)
		os.Exit(exitError)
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
			slog.Int("dirs", len(cfg.Dirs)),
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

	if err := os.MkdirAll(cfg.Res, 0755); err != nil {
		lgr.LogAttrs(ctx, slog.LevelError, "Ошибка создания директории для ответов",
			slog.String("directory", cfg.Res),
			slog.String("error", err.Error()),
		)
		os.Exit(exitError)
	}

	if len(cfg.Dirs) == 0 {
		lgr.LogAttrs(ctx, slog.LevelInfo, "В папке requests не найдено JSON файлов")
		os.Exit(exitOK)
	}
	lgr.LogAttrs(ctx, slog.LevelInfo, "Найдены файлы для отправки",
		slog.Int("count", len(cfg.Dirs)),
		slog.Uint64("workers", cfg.Workers),
	)

	transport := &http.Transport{
		MaxIdleConns:        int(cfg.Workers), // Максимальное общее количество "бездействующих" (idle) соединений в пуле ко всем хостам.
		MaxIdleConnsPerHost: int(cfg.Workers), // Максимальное количество idle-соединений к одному конкретному хосту.
		MaxConnsPerHost:     int(cfg.Workers), // Максимальное общее количество соединений к одному хосту (idle + active).

		WriteBufferSize: 64 * consts.KB,
		ReadBufferSize:  64 * consts.KB,

		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
	}
	client, err := client.New(transport, time.Duration(cfg.Timeout)*time.Second)
	if err != nil {
		lgr.LogAttrs(ctx, slog.LevelError, "Ошибка создания HTTP-клиента", slog.String("error", err.Error()))
		os.Exit(exitError)
	}
	defer transport.CloseIdleConnections()

	// Запускаем обработку
	start := time.Now()
	results, err := post.Pipeline(ctx, cfg, client)
	totalDuration := time.Since(start)

	if err != nil {
		lgr.LogAttrs(ctx, slog.LevelError, "Ошиюка записи ответов",
			slog.String("directiry", cfg.Res),
			slog.String("error", err.Error()),
		)
	}

	// Считаем статистику
	successCount, errorCount := 0, 0
	for _, result := range results {
		if result.Err != nil {
			errorCount++
			lgr.LogAttrs(ctx, slog.LevelError, "❌",
				slog.String("filename", result.FileName),
				slog.String("error", result.Err.Error()),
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
	fmt.Printf("📊 ИТОГО: Успешно %d | Ошибок %d | Обработано %d из %d\n", successCount, errorCount, len(results), len(cfg.Dirs))
	fmt.Printf("⏱️ Общее время: %v\n", totalDuration.Round(time.Millisecond))
	fmt.Printf("⚡ Скорость: %.2f файлов/сек\n", float64(len(results))/totalDuration.Seconds())
	if ctx.Err() != nil {
		fmt.Print("⏹️ Рассылка остановлена по сигналу\n")
		os.Exit(exitError)
	}
	if err != nil {
		os.Exit(exitError)
	}
}
