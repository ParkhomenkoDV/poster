// Имитация HTTP сервера.
package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"time"
)

// Status отвечает фиксированным статусом и телом.
func Status(status int, body string) (*httptest.Server, *atomic.Int64) {
	var served atomic.Int64

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			served.Add(1)
			_, _ = io.Copy(io.Discard, r.Body)

			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}),
	)

	return server, &served
}

// Echo отвечает 200 эхом тела и считает принятые запросы.
func Echo() (*httptest.Server, *atomic.Int64) {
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

	return server, &served
}

// Duration отвечает через dur 200 эхом тела и считает принятые запросы.
func Duration(dur time.Duration) (*httptest.Server, *atomic.Int64) {
	var served atomic.Int64

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()

			served.Add(1)

			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)

			time.Sleep(time.Since(start))
		}),
	)

	return server, &served
}

// Blocked держит каждый запрос до close(release); о первом запросе сообщает в inflight.
//
// Ответ не пишется вовсе, поэтому вызывающий обязан закрыть release раньше, чем сработает
// Cleanup закрывающий сервер: httptest.Server.Close ждёт возврата хендлеров.
func Blocked() (*httptest.Server, chan struct{}, chan struct{}) {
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

	return server, inflight, release
}
