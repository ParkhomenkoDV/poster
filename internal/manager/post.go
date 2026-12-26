package manager

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"poster/internal/consts"
	"sync"
	"time"

	"github.com/ParkhomenkoDV/Go/pkg/progress"
)

// Post запускает конвейерную обработку
func (m *Manager) Post(
	ctx context.Context,
	fileDirs []string,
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
	for range m.Workers {
		wg.Add(1)
		go work(ctx, m, bar, m.URL, client, tasks, resultChan, &wg)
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
	m *Manager,
	bar *progress.Bar,
	url string,
	client *http.Client,
	taskChan <-chan string,
	resultChan chan<- result,
	wg *sync.WaitGroup,
) {
	defer wg.Done()

	// Локальный буфер для чтения и записи файлов
	readBuf := make([]byte, 0, 32*consts.KB) // начальный размер
	encodeBuf := make([]byte, 0, 32*consts.KB)

	for fileDir := range taskChan {
		select {
		case <-ctx.Done():
			resultChan <- result{
				FileName: filepath.Base(fileDir),
				Err:      ctx.Err(),
			}
			bar.AddError(1)
			bar.Add(1)
			continue
		default:
		}

		fileName := filepath.Base(fileDir)
		startTime := time.Now()

		// Читаем файл
		jsonData, fileSize, err := ReadFile(fileDir, &readBuf)
		if err != nil {
			resultChan <- result{
				FileName: fileName,
				Duration: time.Since(startTime),
				Err:      err,
			}
			bar.AddError(1)
			bar.Add(1)
			continue
		}

		// Валидируем JSON
		if !json.Valid(jsonData) {
			resultChan <- result{
				FileName:    fileName,
				FileSize:    fileSize,
				RequestSize: len(jsonData),
				Duration:    time.Since(startTime),
				Err:         fmt.Errorf("invalid JSON"),
				StatusCode:  0,
			}
			bar.AddError(1)
			bar.Add(1)
			continue
		}

		// Отправляем HTTP запрос
		response, statusCode, err := SendRequest(ctx, url, client, jsonData)
		if err != nil {
			resultChan <- result{
				FileName:     fileName,
				FileSize:     fileSize,
				RequestSize:  len(jsonData),
				ResponseSize: 0,
				Duration:     time.Since(startTime),
				StatusCode:   statusCode,
				Err:          fmt.Errorf("отправка: %w", err),
			}
			bar.AddError(1)
			bar.Add(1)
			continue
		}

		// Сохраняем ответ
		saveErr := m.Write(fileName, statusCode, response, &encodeBuf)
		totalDuration := time.Since(startTime)
		if saveErr != nil {
			resultChan <- result{
				FileName:     fileName,
				FileSize:     fileSize,
				RequestSize:  len(jsonData),
				ResponseSize: len(response),
				Duration:     totalDuration,
				StatusCode:   statusCode,
				Err:          fmt.Errorf("saving response: %w", saveErr),
			}
			bar.AddError(1)
		} else {
			resultChan <- result{
				FileName:     fileName,
				FileSize:     fileSize,
				RequestSize:  len(jsonData),
				ResponseSize: len(response),
				Duration:     totalDuration,
				StatusCode:   statusCode,
				Err:          nil,
			}
		}

		// Обновляем статистику
		bar.Add(1)
	}
}
