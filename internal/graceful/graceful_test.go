package graceful

import (
	"context"
	"log/slog"
	"os"
	"syscall"
	"testing"
	"time"
)

// sendSignal отправляет сигнал текущему процессу.
func sendSignal(t *testing.T, sig syscall.Signal) {
	t.Helper()
	if err := syscall.Kill(os.Getpid(), sig); err != nil {
		t.Fatalf("kill: %v", err)
	}
}

func TestShutdown_CancelNil(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if got := Shutdown(ctx, nil); got != nil {
		t.Fatalf("expected nil, got %v", got)
	}
}

func TestShutdown_CtxAlreadyDone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := Shutdown(ctx, cancel, WithSignals(syscall.SIGUSR1)); got != nil {
		t.Fatalf("expected nil, got %v", got)
	}
}

func TestShutdown_SignalTriggersCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan os.Signal, 1)
	go func() {
		done <- Shutdown(ctx, cancel, WithSignals(syscall.SIGUSR1))
	}()

	time.Sleep(50 * time.Millisecond)
	sendSignal(t, syscall.SIGUSR1)

	select {
	case got := <-done:
		if got != syscall.SIGUSR1 {
			t.Fatalf("expected SIGUSR1, got %v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("Shutdown did not return after signal")
	}

	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("ctx was not cancelled")
	}
}

func TestShutdown_CtxCancelledWhileWaiting(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan os.Signal, 1)
	go func() {
		done <- Shutdown(ctx, cancel, WithSignals(syscall.SIGUSR1))
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case got := <-done:
		if got != nil {
			t.Fatalf("expected nil, got %v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("Shutdown did not return after ctx cancel")
	}
}

func TestShutdown_CtxNil(t *testing.T) {
	// ctx == nil → Background(); выход только по сигналу.
	done := make(chan os.Signal, 1)
	go func() {
		done <- Shutdown(context.TODO(), func() {}, WithSignals(syscall.SIGUSR1))
	}()

	time.Sleep(50 * time.Millisecond)
	sendSignal(t, syscall.SIGUSR1)

	select {
	case got := <-done:
		if got != syscall.SIGUSR1 {
			t.Fatalf("expected SIGUSR1, got %v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("Shutdown did not return after signal")
	}
}

func TestWithSignals_EmptyIgnored(t *testing.T) {
	cfg := config{
		signals: append([]os.Signal(nil), DefaultSignals[:]...),
		logger:  slog.Default(),
	}
	WithSignals()(&cfg)
	if len(cfg.signals) != len(DefaultSignals) {
		t.Fatalf("expected default signals, got %v", cfg.signals)
	}
}

func TestWithSignals_CopiesInput(t *testing.T) {
	cfg := config{}
	user := []os.Signal{syscall.SIGUSR1, syscall.SIGUSR2}
	WithSignals(user...)(&cfg)
	user[0] = syscall.SIGKILL

	if cfg.signals[0] != syscall.SIGUSR1 {
		t.Fatalf("WithSignals did not copy input: got %v", cfg.signals[0])
	}
}

func TestWithLogger_NilDisablesLogging(t *testing.T) {
	cfg := config{logger: slog.Default()}
	WithLogger(nil)(&cfg)
	if cfg.logger != nil {
		t.Fatalf("expected nil logger, got %v", cfg.logger)
	}
}

func TestDefaultSignals_NotMutated(t *testing.T) {
	original := DefaultSignals
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	Shutdown(ctx, cancel, WithSignals(syscall.SIGUSR1))

	for i := range DefaultSignals {
		if DefaultSignals[i] != original[i] {
			t.Fatalf("DefaultSignals mutated at %d", i)
		}
	}
}
