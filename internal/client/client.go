package client

import (
	"errors"
	"net/http"
	"time"
)

var (
	// ErrNilTransport возвращается, если transport == nil.
	ErrNilTransport = errors.New("client: transport must not be nil")

	// ErrInvalidTimeout возвращается, если timeout <= 0.
	ErrInvalidTimeout = errors.New("client: timeout must be positive")
)

// New создаёт HTTP-клиент с пулом соединений.
// Возвращает ошибку, если transport == nil или timeout <= 0.
func New(transport *http.Transport, timeout time.Duration) (*http.Client, error) {
	if transport == nil {
		return nil, ErrNilTransport
	}
	if timeout <= 0 {
		return nil, ErrInvalidTimeout
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}, nil
}
