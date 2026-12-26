// Package shutdown — корректное завершение Go-программ.
package shutdown

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"time"
)

// Graceful блокируется до получения сигнала (или отмены ctx),
// затем выполняет Stop-хуки.
// Возвращает объединённую ошибку (errors.Join) или nil.
func Graceful(ctx context.Context, opts ...Option) error {
	cfg, err := new(opts...)
	if err != nil {
		return err
	}

	cfg.logf(ctx, slog.LevelInfo, "shutdown: waiting for signal or context cancellation",
		"signals", cfg.signalNames(),
		"timeout", cfg.timeout,
		"workers", cfg.workers,
		"stops", len(cfg.stops),
	)

	// Если сигналы отключены явно — не подписываемся вообще.
	var sigCh chan os.Signal
	if len(cfg.signals) > 0 {
		sigCh = make(chan os.Signal, 1)
		signal.Notify(sigCh, cfg.signals...)
		defer signal.Stop(sigCh)
	}

	select {
	case <-ctx.Done():
		cfg.logf(ctx, slog.LevelInfo, "shutdown: context cancelled", "err", ctx.Err())
	case sig := <-sigCh:
		cfg.logf(ctx, slog.LevelInfo, "shutdown: signal received", "signal", sig.String())
		if cfg.onSignal != nil {
			cfg.onSignal(sig)
		}
	}

	// Контекст для Stop-хуков: значения родительского ctx сохраняются,
	// отмена — отцеплена, дедлайн — по cfg.timeout.
	hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.timeout)
	defer cancel()

	start := time.Now()
	err = stop(hctx, cfg)
	if err != nil {
		cfg.logf(ctx, slog.LevelError, "shutdown: finished with error", "duration", time.Since(start), "err", err)
	} else {
		cfg.logf(ctx, slog.LevelInfo, "shutdown: finished successfully", "duration", time.Since(start))
	}

	return err
}

// stopResult — результат выполнения одного Stop-хука.
// index позволяет сопоставить лог с порядком, в котором
// хуки были переданы в WithStops.
type stopResult struct {
	index int
	err   error
	dur   time.Duration
}

func stop(ctx context.Context, cfg *config) error {
	if len(cfg.stops) == 0 {
		return nil
	}

	workers := min(cfg.workers, uint(len(cfg.stops)))

	// Последовательное выполнение: порядок сохранён.
	if workers == 1 {
		var errs []error
		for i, s := range cfg.stops {
			start := time.Now()
			err := s(ctx)
			dur := time.Since(start)
			if err != nil {
				cfg.logf(ctx, slog.LevelError, "shutdown: stop failed", "index", i, "duration", dur, "err", err)
				errs = append(errs, err)
			} else {
				cfg.logf(ctx, slog.LevelInfo, "shutdown: stop completed", "index", i, "duration", dur)
			}
			if ctx.Err() != nil {
				cfg.logf(ctx, slog.LevelWarn, "shutdown: timeout exceeded, remaining stops skipped",
					"skipped", len(cfg.stops)-i-1,
					"err", ctx.Err())
				break
			}
		}
		return errors.Join(errs...)
	}

	// Параллельное выполнение: порядок не гарантируется.
	resultCh := make(chan stopResult, len(cfg.stops))
	sem := make(chan struct{}, workers)

	for i, s := range cfg.stops {
		go func(idx int) {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				resultCh <- stopResult{index: idx, err: ctx.Err()}
				return
			}
			defer func() { <-sem }()
			start := time.Now()
			err := s(ctx)
			resultCh <- stopResult{
				index: idx,
				err:   err,
				dur:   time.Since(start),
			}
		}(i)
	}

	var (
		completed = 0
		errs      []error
	)
	for range cfg.stops {
		select {
		case result := <-resultCh:
			completed++
			if result.err != nil {
				cfg.logf(ctx, slog.LevelError, "shutdown: stop failed", "index", result.index, "duration", result.dur, "err", result.err)
				errs = append(errs, result.err)
			} else {
				cfg.logf(ctx, slog.LevelInfo, "shutdown: stop completed", "index", result.index, "duration", result.dur)
			}
		case <-ctx.Done():
			cfg.logf(ctx, slog.LevelWarn, "shutdown: timeout exceeded, returning partial results; remaining stops may still be running",
				"completed", completed,
				"total", len(cfg.stops),
				"err", ctx.Err())
			errs = append(errs, ctx.Err())
			return errors.Join(errs...)
		}
	}
	return errors.Join(errs...)
}
