package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// Status отвечает фиксированным статусом и телом.
func Status(tb testing.TB, status int, body string) (*httptest.Server, *atomic.Int64) {
	tb.Helper()

	var served atomic.Int64

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			served.Add(1)
			_, _ = io.Copy(io.Discard, r.Body)

			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}),
	)
	tb.Cleanup(server.Close)

	return server, &served
}

// Echo отвечает 200 эхом тела и считает принятые запросы.
func Echo(tb testing.TB) (*httptest.Server, *atomic.Int64) {
	tb.Helper()

	var served atomic.Int64

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			served.Add(1)

			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)
		}),
	)
	tb.Cleanup(server.Close)

	return server, &served
}

// Blocked держит каждый запрос до close(release); о первом запросе сообщает в inflight.
//
// Ответ не пишется вовсе, поэтому вызывающий обязан закрыть release раньше, чем сработает
// Cleanup закрывающий сервер: httptest.Server.Close ждёт возврата хендлеров.
func Blocked(tb testing.TB) (*httptest.Server, chan struct{}, chan struct{}) {
	tb.Helper()

	inflight := make(chan struct{}, 1)
	release := make(chan struct{})

	server := httptest.NewServer(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			select {
			case inflight <- struct{}{}:
			default:
			}
			<-release
		}),
	)
	tb.Cleanup(server.Close)

	return server, inflight, release
}
