package post

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"poster/internal/config"
	"poster/internal/post/read"
	"poster/internal/post/send"
	"poster/internal/post/write"

	"github.com/ParkhomenkoDV/Go/pkg/progress"
)

var (
	errInvalidRequest  = errors.New("запрос не является допустимым JSON")
	errInvalidResponse = errors.New("тело ответа не является допустимым JSON")
)

// queueDepth — множитель глубины очередей задач и результатов на одного воркера.
const queueDepth = 2

// result содержит результат обработки файла.
type result struct {
	Err          error         `doc:"Ошибка"`
	FileName     string        `doc:"Имя файла"`
	FileSize     uint64        `doc:"Размер файла"`
	RequestSize  int           `doc:"Размер JSON запроса"`
	ResponseSize int           `doc:"Размер JSON ответа"`
	Duration     time.Duration `doc:"Время обработки"`
	StatusCode   int           `doc:"HTTP статус код"`
}

// Pipeline раздаёт файлы воркерам и возвращает результат по каждому обработанному файлу.
//
// Порядок результатов не определён.
// Файлы, до которых не дошла очередь из-за отмены ctx, результата не получают.
func Pipeline(ctx context.Context, cfg config.Config, client *http.Client) ([]result, error) {
	workers := min(cfg.Workers, uint64(len(cfg.Dirs)))
	queue := workers * queueDepth

	mainFile := write.Writer{Dir: cfg.Res}
	if cfg.Format&config.FormatJSONL != 0 {
		mainFile.Start(workers, queueDepth)
	}

	tasks := make(chan string, queue)
	results := make(chan result, queue)

	bar := progress.New(time.Second, "📁 POST:", 50, uint64(len(cfg.Dirs)), true, true, false)
	stopBar := bar.Start(context.Background())
	defer stopBar()

	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			work(ctx, cfg, client, bar, tasks, results, &mainFile)
		})
	}

	// Задачи раздаёт отдельная горутина: каналы ограничены, и главный поток не должен
	// блокироваться на заполнении очереди, пока собирает результаты.
	go func() {
		defer close(tasks)
		for _, fileDir := range cfg.Dirs {
			select {
			case tasks <- fileDir:
			case <-ctx.Done():
				return
			}
		}
	}()

	go func() {
		wg.Wait()
		close(results)
	}()

	collected := make([]result, 0, len(cfg.Dirs))
	for res := range results {
		collected = append(collected, res)
	}

	return collected, mainFile.Close()
}

// work берёт задачи из очереди, пока контекст не отменён, и обрабатывает каждую сама:
// чтение, отправка, сохранение, проверка ответа.
//
// Буферы воркера живут здесь же и переходят от файла к файлу.
// Этапы идут конвейером.
// Первый же сбой выставляет res.Err, а остальные этапы отсекаются проверкой res.Err == nil.
func work(
	ctx context.Context,
	cfg config.Config,
	client *http.Client,
	bar *progress.Bar,
	taskChan <-chan string,
	resultChan chan<- result,
	mainFile *write.Writer,
) {
	buf := &write.Buffers{Read: make([]byte, 0, read.InitCapacity)}
	defer mainFile.Flush(buf)

	for fileDir := range taskChan {
		select {
		case <-ctx.Done():
			return // остаток очереди не разбираем
		default:
		}

		var (
			start      = time.Now()
			res        = result{FileName: filepath.Base(fileDir)}
			body       []byte
			statusCode int
		)

		jsonData, fileSize, err := read.File(fileDir, &buf.Read)
		if err != nil {
			res.Err = fmt.Errorf("чтение запроса: %w", err)
		} else {
			res.FileSize = fileSize
			res.RequestSize = len(jsonData)
		}

		// Запрос проверяется всегда: послать не-JSON означает испортить обработку на стороне сервера.
		if res.Err == nil && !json.Valid(jsonData) {
			res.Err = errInvalidRequest
		}

		if res.Err == nil {
			body, statusCode, err = send.Request(ctx, cfg.URL, client, jsonData, &buf.Body)
			res.StatusCode = statusCode

			if err != nil {
				res.Err = fmt.Errorf("отправка запроса: %w", err)
			} else {
				res.ResponseSize = len(body)
			}
		}

		if res.Err == nil {
			saveErr := write.Write(cfg.Format, cfg.Indent, mainFile, res.FileName, statusCode, body, buf)
			if saveErr != nil {
				res.Err = fmt.Errorf("сохранение ответа: %w", saveErr)
			}
		}

		// Ответ проверяется после сохранения: бракованное тело оставляем на диске для разбора.
		if res.Err == nil && cfg.Valid && !json.Valid(body) {
			res.Err = errInvalidResponse
		}

		res.Duration = time.Since(start)
		if res.Err != nil {
			bar.AddError(1)
		}
		bar.Add(1)

		select {
		case resultChan <- res:
		case <-ctx.Done():
			return
		}
	}
}
