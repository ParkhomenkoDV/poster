package graceful

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
)

type config struct {
	signals []os.Signal
	logger  *slog.Logger
}

type Option func(*config)

func WithSignals(sigs ...os.Signal) Option {
	return func(c *config) {
		if len(sigs) > 0 {
			c.signals = append([]os.Signal(nil), sigs...)
		}
	}
}

func WithLogger(l *slog.Logger) Option {
	return func(c *config) { c.logger = l }
}

// Shutdown subscribes to OS signals and calls cancel when one is received.
//
// cancel must be the CancelFunc of ctx (or an idempotent function). If cancel
// is not tied to ctx, Shutdown will not observe ctx.Done() and will block
// until a signal arrives.
//
// Returns the signal that triggered shutdown, or nil if ctx was done first
// or cancel was nil.
func Shutdown(ctx context.Context, cancel context.CancelFunc, opts ...Option) os.Signal {
	if cancel == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	cfg := config{
		signals: append([]os.Signal(nil), DefaultSignals[:]...),
		logger:  slog.Default(),
	}
	for _, opt := range opts {
		opt(&cfg)
	}

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, cfg.signals...)
	defer signal.Stop(sigChan)

	select {
	case sig := <-sigChan:
		cancel()
		if cfg.logger != nil {
			cfg.logger.Info("signal received, shutting down", "signal", sig.String())
		}
		return sig

	case <-ctx.Done():
		return nil
	}
}
