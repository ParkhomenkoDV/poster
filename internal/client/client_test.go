package client

import (
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestNew(t *testing.T) {
	tests := []struct {
		name        string
		transport   *http.Transport
		timeout     time.Duration
		wantErr     error
		wantTimeout time.Duration
	}{
		{
			name:        "success",
			transport:   &http.Transport{MaxIdleConns: 42},
			timeout:     5 * time.Second,
			wantTimeout: 5 * time.Second,
		},
		{
			name:      "nil transport",
			transport: nil,
			timeout:   time.Second,
			wantErr:   ErrNilTransport,
		},
		{
			name:      "zero timeout",
			transport: &http.Transport{},
			timeout:   0,
			wantErr:   ErrInvalidTimeout,
		},
		{
			name:      "negative timeout",
			transport: &http.Transport{},
			timeout:   -time.Second,
			wantErr:   ErrInvalidTimeout,
		},
		{
			name:      "both invalid (nil transport has priority)",
			transport: nil,
			timeout:   0,
			wantErr:   ErrNilTransport,
		},
		{
			name:        "positive timeout preserved",
			transport:   &http.Transport{},
			timeout:     123 * time.Millisecond,
			wantTimeout: 123 * time.Millisecond,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c, err := New(test.transport, test.timeout)

			if test.wantErr != nil {
				if !errors.Is(err, test.wantErr) {
					t.Errorf("err = %v, want %v", err, test.wantErr)
				}
				if c != nil {
					t.Errorf("expected nil client on error, got %v", c)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if c == nil {
				t.Fatal("expected non-nil client")
			}
			if c.Timeout != test.wantTimeout {
				t.Errorf("timeout = %v, want %v", c.Timeout, test.wantTimeout)
			}
			if c.Transport != test.transport {
				t.Errorf("transport = %v, want %v", c.Transport, test.transport)
			}
		})
	}
}
