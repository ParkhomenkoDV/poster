// package progress выводит прогресс в одну перетирающуюся строку.
//
// Бар создается в New,
// счет ведется через Add и AddError,
// отрисовка через Show (блокирующий вызов) или Start (в горутине).
//
// Один Бар рассчитан на один поток вывода!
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

// Bar - индикатор прогресса выполения какой-либо работы.
type Bar struct {
	description string
	interval    time.Duration
	total       uint64
	done        atomic.Uint64
	errs        atomic.Uint64
	length      uint8
	showETA     bool
	showSpeed   bool
	leave       bool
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
	if ctx.Err() != nil {
		return
	}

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
	fmt.Fprint(os.Stdout, b.format(prevDone, b.errs.Load(), prevDone, 0)) // первая отрисовка до ticker
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			done := b.done.Load()
			elapsed := time.Since(prevTime)
			fmt.Fprint(os.Stdout, b.format(done, b.errs.Load(), prevDone, elapsed))
			prevDone = done
			prevTime = time.Now()
		}
	}
}

// format форматирует строку прогресса по единому снимку счетчиков.
func (b *Bar) format(done, errs, prevDone uint64, elapsed time.Duration) string {
	// Очищаем текущую строку перед выводом, чтобы избежать артефактов.
	var line string = fmt.Sprintf(clearLine+"%s ", b.description)

	if b.total > 0 {
		line += fmt.Sprintf("%3d%% %s %d/%d ", min(done*100/b.total, 100), b.getLoad(done), done, b.total)
	} else {
		line += fmt.Sprintf("%d ", done)
	}

	// Счётчик ошибок
	if errs != 0 {
		line += fmt.Sprintf("❌ %d ", errs)
	}

	rate := float64(done-prevDone) / elapsed.Seconds()
	if done <= prevDone { // отсутствие прогресса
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

	var (
		h = totalSec / 3600        // часы
		m = (totalSec % 3600) / 60 // минуты
		s = totalSec % 60          // секунды
	)

	// Буфер достаточного размера: до 10 цифр часов + 'h' + 2 цифры минут + 'm' + 2 цифры секунд + 's' = 18
	buf := make([]byte, 0, 20)
	buf = strconv.AppendInt(buf, h, 10)
	buf = append(buf, 'h')
	buf = strconv.AppendInt(buf, m, 10)
	buf = append(buf, 'm')
	buf = strconv.AppendInt(buf, s, 10)
	buf = append(buf, 's')
	return string(buf)
}
