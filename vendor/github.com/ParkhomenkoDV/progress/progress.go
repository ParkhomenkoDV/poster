package progress

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	clearLine   = "\033[2K\r" // Стирает текущую строку и возвращает курсор в ее начало
	minInterval = 5 * time.Millisecond
)

type Bar struct {
	interval    time.Duration // Частота обновления
	description string        // Описание
	length      uint8         // Длина окна (0 - не отображать)
	total       uint64        // Общее количество единиц работы (0 – неизвестно)
	done        atomic.Uint64 // Количетсво готовых задач
	errs        atomic.Uint64 // Количество ошибок
	showETA     bool          // Показывать оценочное время до завершения
	showSpeed   bool          // Показывать скорость обработки (шт/сек)
	leave       bool          // Оставить прогресс после завершения
}

func New(
	interval time.Duration,
	description string,
	length uint8,
	total uint64,
	showETA, showSpeed, leave bool,
) *Bar {
	return &Bar{
		interval:    max(interval, minInterval),
		description: description,
		length:      length,
		total:       total,
		showETA:     showETA,
		showSpeed:   showSpeed,
		leave:       leave,
	}
}

// Add увеличивает счётчик обработанных элементов на delta.
func (b *Bar) Add(delta uint64) {
	b.done.Add(delta)
}

// AddError увеличивает счётчик ошибок на delta.
func (b *Bar) AddError(delta uint64) {
	b.errs.Add(delta)
}

// Start запускает прогресс-бар в фоне.
// Возвращает функцию stop, которую нужно вызвать по окончании работы.
func (b *Bar) Start(ctx context.Context) (stop func()) {
	ctx, cancel := context.WithCancel(ctx) // контекст отмены

	var wg sync.WaitGroup // ждун

	wg.Go(func() {
		b.Show(ctx)
	})

	return func() {
		cancel()
		wg.Wait()
	}
}

// Show запускает периодический вывод прогресса выполнения.
func (b *Bar) Show(ctx context.Context) {
	ticker := time.NewTicker(b.interval)
	defer ticker.Stop()

	prevDone := b.done.Load()
	prevTime := time.Now()

	defer func() {
		if !b.leave {
			fmt.Fprint(os.Stdout, clearLine) // стираем строку
			return
		}

		done := b.done.Load()
		fmt.Fprint(os.Stdout, b.format(done, b.errs.Load(), done, 0)) // выводим заполненный прогресс
		fmt.Fprint(os.Stdout, "\n")                                   // переходим на новую строку
	}()

	// Выводим прогресс
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			fmt.Fprint(os.Stdout, b.format(b.done.Load(), b.errs.Load(), prevDone, time.Since(prevTime)))
			// обновляем предыдущие значения после вывода
			prevDone = b.done.Load()
			prevTime = time.Now()
		}
	}
}

// format форматирует строку прогресса по единому снимку счетчиков.
func (b *Bar) format(done, err, prevDone uint64, elapsed time.Duration) string {
	// Очищаем текущую строку перед выводом, чтобы избежать артефактов.
	var line string = fmt.Sprintf(clearLine+"%s ", b.description)

	if b.total > 0 {
		line += fmt.Sprintf("%3d%% %s %d/%d ", min(done*100/b.total, 100), b.getLoad(done), done, b.total)
	} else {
		line += fmt.Sprintf("%d ", done)
	}

	// Счётчик ошибок
	if err != 0 {
		line += fmt.Sprintf("❌ %d ", err)
	}

	rate := float64(done-prevDone) / elapsed.Seconds()
	if elapsed < 0 || done <= prevDone || rate <= 0 { // время вспять, отсутсвие прогресса, деление на 0 дает неверное ETA
		return line
	}

	// ETA (оценочное время до завершения)
	if b.showETA && b.total > 0 && done < b.total {
		line += fmt.Sprintf("⏰ %s ", formatDuration(time.Duration(float64(b.total-done)/rate)))
	}

	// Скорость (it/sec)
	if b.showSpeed {
		line += fmt.Sprintf("⚡️ %.1f it/s ", rate)
	}

	return line
}

// getLoad - получение линии загрузки.
func (b *Bar) getLoad(done uint64) string {
	if b.length == 0 || b.total == 0 {
		return ""
	}
	length := uint64(b.length)
	filled := length
	if done < b.total {
		filled = done * uint64(b.length) / b.total
	}
	return "|" + strings.Repeat("-", int(filled)) + strings.Repeat(" ", int(length-filled)) + "|"
}

// formatDuration форматирует длительность в удобочитаемый вид.
func formatDuration(dur time.Duration) string {
	totalSec := int64(dur.Round(time.Second) / time.Second)
	neg := totalSec < 0
	if neg {
		totalSec = -totalSec
	}

	var (
		h = totalSec / 3600        // часы
		m = (totalSec % 3600) / 60 // минуты
		s = totalSec % 60          // секунды
	)

	// Буфер достаточного размера: знак + до 10 цифр часов + 'h' + 2 цифры минут + 'm' + 2 цифры секунд + 's' = 18
	buf := make([]byte, 0, 20)
	if neg {
		buf = append(buf, '-')
	}
	buf = strconv.AppendInt(buf, h, 10)
	buf = append(buf, 'h')
	buf = strconv.AppendInt(buf, m, 10)
	buf = append(buf, 'm')
	buf = strconv.AppendInt(buf, s, 10)
	buf = append(buf, 's')
	return string(buf)
}
