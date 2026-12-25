package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"poster/internal/config"
	"poster/internal/logger"
	"poster/internal/proto"

	"github.com/ParkhomenkoDV/progress"
	json "github.com/goccy/go-json"
)

const KB = 1024

const logFile = "log.json" // Файл, в который пишется JSON-лог.

// result содержит результат обработки файла
type result struct {
	err          error         `doc:"Ошибка"`
	fileName     string        `doc:"Имя файла"`
	fileSize     int64         `doc:"Размер файла"`
	requestSize  int           `doc:"Размер JSON запроса"`
	responseSize int           `doc:"Размер JSON ответа"`
	duration     time.Duration `doc:"Время обработки"`
	statusCode   int           `doc:"HTTP статус код"`
}

func main() {
	cfg, err := config.New()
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
			slog.Int("timeout", cfg.Timeout),
			slog.Int("workers", cfg.Workers),
			slog.Bool("indent", cfg.Indent),
			slog.Bool("json", cfg.JSON),
			slog.Bool("pb", cfg.PB),
			slog.String("level", cfg.Log),
			slog.String("file", logFile),
		),
	)

	// graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		select {
		case sig := <-sigChan:
			lgr.LogAttrs(ctx, slog.LevelWarn, "Signal received, shutting down gracefully",
				slog.String("signal", sig.String()),
			)
			cancel()
		case <-ctx.Done():
		}
	}()

	// Получаем родительскую директорию
	parentDir := filepath.Dir(cfg.Req)

	// Создание директории для ответов, если её нет
	responsesDir := filepath.Join(parentDir, "responses")
	if err := os.MkdirAll(responsesDir, 0755); err != nil {
		lgr.LogAttrs(ctx, slog.LevelError, "Ошибка создания директории для ответов",
			slog.String("directory", responsesDir),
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
		slog.Int("workers", cfg.Workers),
	)

	// Создание HTTP клиента с пулом соединений
	client := &http.Client{
		Timeout: time.Duration(cfg.Timeout) * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        cfg.Workers, // Максимальное общее количество "бездействующих" (idle) соединений в пуле ко всем хостам.
			MaxIdleConnsPerHost: cfg.Workers, // Максимальное количество idle-соединений к одному конкретному хосту.
			MaxConnsPerHost:     cfg.Workers, // Максимальное общее количество соединений к одному хосту (idle + active).

			WriteBufferSize: 64 * KB,
			ReadBufferSize:  64 * KB,

			IdleConnTimeout:       90 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
		},
	}

	// Запускаем обработку
	startTime := time.Now()
	results := post(cfg, ctx, fileDirs, responsesDir, client)
	totalDuration := time.Since(startTime)

	// Считаем статистику
	successCount, errorCount := 0, 0
	for _, result := range results {
		if result.err != nil {
			errorCount++
			lgr.LogAttrs(ctx, slog.LevelError, "❌",
				slog.String("filename", result.fileName),
				slog.Any("error", result.err),
			)
		} else {
			successCount++
			lgr.LogAttrs(ctx, slog.LevelInfo, "✅",
				slog.String("filename", result.fileName),
				slog.Int("statusCode", result.statusCode),
				slog.Int64("duration", result.duration.Milliseconds()),
			)
		}
	}

	fmt.Println()
	fmt.Printf("📊 ИТОГО: Успешно %d | Ошибок %d | Всего %d\n", successCount, errorCount, len(fileDirs))
	fmt.Printf("⏱️ Общее время: %v\n", totalDuration.Round(time.Millisecond))
	fmt.Printf("⚡ Скорость: %.2f файлов/сек\n", float64(len(fileDirs))/totalDuration.Seconds())
}

// post запускает конвейерную обработку
func post(
	cfg *config.Config,
	ctx context.Context,
	fileDirs []string,
	responsesDir string,
	client *http.Client,
) []result {
	tasks := make(chan string, len(fileDirs))      // канал задач
	resultChan := make(chan result, len(fileDirs)) // Канал результатов

	// Заполняем очередь задач
	for _, dir := range fileDirs {
		tasks <- dir
	}
	close(tasks) // Закрываем смену

	bar := progress.New(time.Second, "✉️ POST:", 50, uint64(len(fileDirs)), true, true, false)
	cancelBar := bar.Start(context.Background())

	var wg sync.WaitGroup // Счётчик рабочих
	// Запускаем рабочих
	for range cfg.Workers {
		wg.Add(1)
		go work(ctx, cfg, bar, client, responsesDir, tasks, resultChan, &wg)
	}

	// Ждём окончания смены
	go func() {
		wg.Wait()
		close(resultChan)
	}()

	// Собираем результаты
	results := make([]result, 0, len(fileDirs))
	for result := range resultChan {
		results = append(results, result)
	}

	cancelBar()

	return results
}

// work - конвейерный обработчик
func work(
	ctx context.Context,
	cfg *config.Config,
	bar *progress.Bar,
	client *http.Client,
	responsesDir string,
	taskChan <-chan string,
	resultChan chan<- result,
	wg *sync.WaitGroup,
) {
	defer wg.Done()

	// Локальный буфер для чтения и записи файлов
	readBuf := make([]byte, 0, 32*KB) // начальный размер
	encodeBuf := make([]byte, 0, 32*KB)

	for fileDir := range taskChan {
		select {
		case <-ctx.Done():
			resultChan <- result{
				fileName: filepath.Base(fileDir),
				err:      ctx.Err(),
			}
			bar.AddError(1)
			bar.Add(1)
			continue
		default:
		}

		fileName := filepath.Base(fileDir)
		startTime := time.Now()

		// Читаем файл
		jsonData, fileSize, err := readFile(fileDir, &readBuf)
		if err != nil {
			resultChan <- result{
				fileName: fileName,
				duration: time.Since(startTime),
				err:      err,
			}
			bar.AddError(1)
			bar.Add(1)
			continue
		}

		// Валидируем JSON
		if !json.Valid(jsonData) {
			resultChan <- result{
				fileName:    fileName,
				fileSize:    fileSize,
				requestSize: len(jsonData),
				duration:    time.Since(startTime),
				err:         fmt.Errorf("invalid JSON"),
				statusCode:  0,
			}
			bar.AddError(1)
			bar.Add(1)
			continue
		}

		// Отправляем HTTP запрос
		response, statusCode, err := sendRequest(ctx, client, cfg.URL, jsonData)
		if err != nil {
			resultChan <- result{
				fileName:     fileName,
				fileSize:     fileSize,
				requestSize:  len(jsonData),
				responseSize: 0,
				duration:     time.Since(startTime),
				statusCode:   statusCode,
				err:          fmt.Errorf("отправка: %w", err),
			}
			bar.AddError(1)
			bar.Add(1)
			continue
		}

		// Сохраняем ответ
		saveErr := saveResponse(cfg, fileName, responsesDir, statusCode, response, &encodeBuf)
		totalDuration := time.Since(startTime)
		if saveErr != nil {
			resultChan <- result{
				fileName:     fileName,
				fileSize:     fileSize,
				requestSize:  len(jsonData),
				responseSize: len(response),
				duration:     totalDuration,
				statusCode:   statusCode,
				err:          fmt.Errorf("saving response: %w", saveErr),
			}
			bar.AddError(1)
		} else {
			resultChan <- result{
				fileName:     fileName,
				fileSize:     fileSize,
				requestSize:  len(jsonData),
				responseSize: len(response),
				duration:     totalDuration,
				statusCode:   statusCode,
				err:          nil,
			}
		}

		// Обновляем статистику
		bar.Add(1)
	}
}

// readFile читает файл, переиспользуя буфер
func readFile(dir string, buf *[]byte) ([]byte, int64, error) {
	file, err := os.Open(dir)
	if err != nil {
		return nil, 0, fmt.Errorf("oppening file: %w", err)
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return nil, 0, fmt.Errorf("getting file info: %w", err)
	}

	fileSize := stat.Size()

	// Расширяем буфер если нужно
	if int64(cap(*buf)) < fileSize {
		*buf = make([]byte, fileSize)
	}

	// Читаем в пред-выделенный буфер
	data := (*buf)[:fileSize]
	n, err := io.ReadFull(file, data)
	if err != nil {
		return nil, 0, fmt.Errorf("reading file: %w", err)
	}

	return data[:n], fileSize, nil
}

// sendRequest отправляет HTTP запрос и возвращает ответ
func sendRequest(ctx context.Context, client *http.Client, url string, jsonData []byte) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(jsonData))
	if err != nil {
		return nil, 0, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Close = false // Не закрываем соединение после запроса

	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}

	// Проверяем статус
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return body, resp.StatusCode, fmt.Errorf("HTTP status: %d", resp.StatusCode)
	}

	return body, resp.StatusCode, nil
}

// saveResponse сохраняет ответ в файл.
func saveResponse(cfg *config.Config, fileName, dir string, statusCode int, body []byte, encodeBuf *[]byte) error {
	if cfg.Indent {
		var formatted bytes.Buffer
		if err := json.Indent(&formatted, body, "", "  "); err == nil {
			body = formatted.Bytes()
		}
		// Если форматирование не удалось (возможно, response не JSON), сохраняем как есть
	}

	if cfg.JSON {
		filePath := filepath.Join(dir, fileName)
		return os.WriteFile(filePath, body, 0644)
	}
	if cfg.PB {
		envelope := proto.Response{Status: int32(statusCode), Name: fileName, Body: body}
		buf := (*encodeBuf)[:0]
		if size := proto.Size(&envelope); uint(cap(buf)) < size {
			buf = make([]byte, 0, size)
		}
		buf = proto.MarshalAppend(buf, &envelope)
		*encodeBuf = buf
		body = buf
		fileName = strings.TrimSuffix(fileName, ".json") + ".pb"
		filePath := filepath.Join(dir, fileName)
		return os.WriteFile(filePath, body, 0644)
	}

	return nil
}
