package manager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"poster/internal/config"
	"poster/internal/consts"
	"sync"
	"time"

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

// Post раздаёт файлы воркерам и возвращает результат по каждому обработанному файлу.
//
// Порядок результатов не определён.
// Файлы, до которых не дошла очередь из-за отмены ctx, результата не получают.
func (m *Manager) Post(ctx context.Context, fileDirs []string, client *http.Client) ([]result, error) {
	workers := min(m.Workers, uint64(len(fileDirs)))
	queue := workers * queueDepth

	mainFile := jsonlSink{dir: m.Res}
	if m.Format&config.FormatJSONL != 0 {
		mainFile.start(workers)
	}

	tasks := make(chan string, queue)
	results := make(chan result, queue)

	bar := progress.New(time.Second, "📁 POST:", 50, uint64(len(fileDirs)), true, true, false)
	stopBar := bar.Start(context.Background())
	defer stopBar()

	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			m.work(ctx, client, bar, tasks, results, &mainFile)
		})
	}

	// Задачи раздаёт отдельная горутина: каналы ограничены, и главный поток не должен
	// блокироваться на заполнении очереди, пока собирает результаты.
	go func() {
		defer close(tasks)
		for _, fileDir := range fileDirs {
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

	collected := make([]result, 0, len(fileDirs))
	for res := range results {
		collected = append(collected, res)
	}

	return collected, mainFile.close()
}

// work берёт задачи из очереди, пока контекст не отменён, и обрабатывает каждую сама:
// чтение, отправка, сохранение, проверка ответа.
//
// Буферы воркера живут здесь же и переходят от файла к файлу.
//
// Этапы идут конвейером: первый же сбой выставляет res.Err, а остальные этапы
// отсекаются проверкой res.Err == nil. Так подсчёт прогресс-бара выполняется ровно один
// раз на файл и воркер не выходит из цикла на бракованном файле.
func (m *Manager) work(
	ctx context.Context,
	client *http.Client,
	bar *progress.Bar,
	taskChan <-chan string,
	resultChan chan<- result,
	mainFile *jsonlSink,
) {
	buf := &buffers{read: make([]byte, 0, 32*consts.KB)}
	defer mainFile.flush(buf)

	for fileDir := range taskChan {
		select {
		case <-ctx.Done():
			return // остаток очереди не разбираем: неотправленные файлы просто останутся необработанными
		default:
		}

		var (
			start      = time.Now()
			res        = result{FileName: filepath.Base(fileDir)}
			body       []byte
			statusCode int
		)

		jsonData, fileSize, err := readFile(fileDir, &buf.read)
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
			body, statusCode, err = sendRequest(ctx, m.URL, client, jsonData, &buf.body)
			res.StatusCode = statusCode

			if err != nil {
				res.Err = fmt.Errorf("отправка запроса: %w", err)
			} else {
				res.ResponseSize = len(body)
			}
		}

		if res.Err == nil {
			saveErr := save(m.Format, m.Indent, mainFile, res.FileName, statusCode, body, buf)
			if saveErr != nil {
				res.Err = fmt.Errorf("сохранение ответа: %w", saveErr)
			}
		}

		// Ответ проверяется после сохранения: бракованное тело оставляем на диске для разбора.
		if res.Err == nil && m.Valid && !json.Valid(body) {
			res.Err = errInvalidResponse
		}

		res.Duration = time.Since(start)
		if res.Err != nil {
			bar.AddError(1)
		}
		bar.Add(1)

		resultChan <- res
	}
}
