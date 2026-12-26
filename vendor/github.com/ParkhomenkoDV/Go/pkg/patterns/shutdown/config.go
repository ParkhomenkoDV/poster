package shutdown

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"syscall"
	"time"
)

// Stop — хук завершения одного компонента.
// Получает контекст, который несёт значения родительского ctx,
// но отцеплен от его отмены; становится отменённым по истечении
// таймаута shutdown.
type Stop func(context.Context) error

type config struct {
	logger   *slog.Logger
	onSignal func(os.Signal)
	signals  []os.Signal
	stops    []Stop
	workers  uint
	timeout  time.Duration
}

func (cfg *config) signalNames() (names []string) {
	names = make([]string, len(cfg.signals))
	for i, s := range cfg.signals {
		names[i] = s.String()
	}
	return names
}

func (cfg *config) logf(ctx context.Context, level slog.Level, msg string, args ...any) {
	if cfg.logger != nil {
		cfg.logger.Log(ctx, level, msg, args...)
	}
}

// Option — настройка graceful shutdown.
type Option func(*config)

func new(opts ...Option) (*config, error) {
	// значения по умолчанию
	cfg := &config{
		signals: []os.Signal{syscall.SIGINT, syscall.SIGTERM},
		timeout: 10 * time.Second,
		logger:  slog.Default(),
		workers: 1,
	}
	// применяем пользовательские опции
	for _, opt := range opts {
		opt(cfg)
	}

	if err := validate(cfg); err != nil {
		return cfg, err
	}

	return cfg, nil
}

var (
	ErrInvalidTimeout = errors.New("timeout must be > 0")
	ErrInvalidWorkers = errors.New("workers must be >= 1")
)

func validate(cfg *config) error {
	for i, s := range cfg.stops {
		if s == nil {
			return fmt.Errorf("stop[%d] is nil", i)
		}
	}
	if cfg.timeout <= 0 {
		return ErrInvalidTimeout
	}
	if cfg.workers == 0 {
		return ErrInvalidWorkers
	}
	return nil
}

// WithSignals заменяет набор сигналов, инициирующих shutdown.
// Пустой список полностью отключает подписку на сигналы:
// Graceful будет ждать только отмены ctx.
func WithSignals(sigs ...os.Signal) Option {
	return func(c *config) { c.signals = sigs }
}

// WithTimeout задаёт, сколько времени отводится на shutdown после его запуска.
// Значение <= 0 отклоняется валидацией с ошибкой ErrInvalidTimeout.
func WithTimeout(d time.Duration) Option {
	return func(c *config) { c.timeout = d }
}

// WithStops добавляет хуки завершения, которые будут выполнены после сигнала или отмены ctx.
// Если среди хуков есть nil, Graceful вернёт ошибку.
func WithStops(stops ...Stop) Option {
	return func(c *config) { c.stops = append(c.stops, stops...) }
}

// WithLogger задаёт логгер для сообщений о жизненном цикле.
// nil отключает логирование.
// По умолчанию используется slog.Default().
func WithLogger(l *slog.Logger) Option {
	return func(c *config) { c.logger = l }
}

// WithWorkers задаёт число одновременных Stop-хуков.
// При n > 1 порядок выполнения не гарантируется, и зависимости между хуками соблюдаться не будут.
func WithWorkers(n uint) Option {
	return func(c *config) { c.workers = n }
}

// WithOnSignal регистрирует callback, который вызывается при получении сигнала shutdown, до запуска Stop-хуков.
// Не вызывается, если shutdown инициирован отменой ctx.
func WithOnSignal(fn func(os.Signal)) Option {
	return func(c *config) { c.onSignal = fn }
}
