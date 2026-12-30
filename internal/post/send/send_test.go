package send

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"poster/internal/server"
	"testing"
	"time"
)

// TestRequest проверяет успешный путь: заголовки запроса, тело и статус ответа,
// переиспользование буфера между вызовами.
func TestRequest(t *testing.T) {
	ctx := context.Background()

	t.Run("эхо возвращается как есть", func(t *testing.T) {
		var gotContentType, gotAccept string

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotContentType = r.Header.Get("Content-Type")
			gotAccept = r.Header.Get("Accept")
			_, _ = w.Write([]byte(`{"ok":true}`))
		}))
		defer server.Close()

		body, status, err := Request(ctx, server.URL, &http.Client{Timeout: 5 * time.Second},
			[]byte(`{"id":1}`), new(bytes.Buffer))
		if err != nil {
			t.Fatalf("sendRequest: %v", err)
		}
		if status != http.StatusOK {
			t.Errorf("статус = %d, ожидалось %d", status, http.StatusOK)
		}
		if want := `{"ok":true}`; string(body) != want {
			t.Errorf("тело = %q, ожидалось %q", body, want)
		}
		if want := "application/json"; gotContentType != want {
			t.Errorf("Content-Type = %q, ожидалось %q", gotContentType, want)
		}
		if want := "application/json"; gotAccept != want {
			t.Errorf("Accept = %q, ожидалось %q", gotAccept, want)
		}
	})

	t.Run("пустое тело 204 возвращается пустым", func(t *testing.T) {
		server, _ := server.Status(http.StatusNoContent, "")
		defer server.Close()

		body, status, err := Request(ctx, server.URL, &http.Client{Timeout: 5 * time.Second},
			[]byte(`{}`), new(bytes.Buffer))
		if err != nil {
			t.Fatalf("sendRequest: %v", err)
		}
		if status != http.StatusNoContent {
			t.Errorf("статус = %d, ожидалось %d", status, http.StatusNoContent)
		}
		if len(body) != 0 {
			t.Errorf("тело = %q, ожидалось пусто", body)
		}
	})

	t.Run("буфер переиспользуется без хвоста предыдущего ответа", func(t *testing.T) {
		payloads := [][]byte{bytes.Repeat([]byte("a"), 8*1024), []byte(`{"small":true}`)}

		server, _ := server.Echo()
		defer server.Close()

		client := &http.Client{Timeout: 5 * time.Second}
		buf := bytes.NewBuffer(make([]byte, 0, 64))

		for i, payload := range payloads {
			body, _, err := Request(ctx, server.URL, client, payload, buf)
			if err != nil {
				t.Fatalf("шаг %d: sendRequest: %v", i, err)
			}
			if !bytes.Equal(body, payload) {
				t.Errorf("шаг %d: тело = %d байт, ожидалось %d байт", i, len(body), len(payload))
			}
		}
	})
}

// TestRequestErrors проверяет не-2xx, обрыв соединения и отмену контекста.
func TestRequestErrors(t *testing.T) {
	ctx := context.Background()
	client := &http.Client{Timeout: 5 * time.Second}
	buf := bytes.NewBuffer(make([]byte, 0, 64))

	t.Run("не-2xx возвращает тело ответа вместе с ошибкой", func(t *testing.T) {
		server, _ := server.Status(http.StatusServiceUnavailable, `{"error":"down"}`)
		defer server.Close()

		body, status, err := Request(ctx, server.URL, client, []byte(`{}`), buf)
		if err == nil {
			t.Fatal("ожидалась ошибка для статуса 503")
		}
		if status != http.StatusServiceUnavailable {
			t.Errorf("статус = %d, ожидалось %d", status, http.StatusServiceUnavailable)
		}
		if want := `{"error":"down"}`; string(body) != want {
			t.Errorf("тело ответа = %q, ожидалось %q", body, want)
		}
	})

	t.Run("статусы вне 2xx ошибочны", func(t *testing.T) {
		tests := []struct {
			name   string
			status int
		}{
			{status: http.StatusMultipleChoices, name: "300 не перенаправляется"},
			{status: http.StatusBadRequest, name: "400"},
			{status: http.StatusInternalServerError, name: "500"},
		}

		for _, test := range tests {
			server, _ := server.Status(test.status, `{"e":1}`)
			defer server.Close()

			body, status, err := Request(ctx, server.URL, client, []byte(`{}`), buf)
			if err == nil {
				t.Errorf("%s: ожидалась ошибка", test.name)
			}
			if status != test.status {
				t.Errorf("%s: статус = %d, ожидалось %d", test.name, status, test.status)
			}
			if len(body) == 0 {
				t.Errorf("%s: тело ответа не возвращено вместе с ошибкой", test.name)
			}
		}
	})

	t.Run("обрыв тела на уровне транспорта", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hijacker, ok := w.(http.Hijacker)
			if !ok {
				t.Error("сервер не поддерживает Hijacker")
				return
			}

			conn, writer, err := hijacker.Hijack()
			if err != nil {
				t.Errorf("Hijack: %v", err)
				return
			}
			defer conn.Close()

			// Обещаем 100 байт и обрываем соединение на пяти.
			_, _ = writer.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\n12345")
			_ = writer.Flush()
		}))
		defer server.Close()

		body, status, err := Request(ctx, server.URL, client, []byte(`{}`), buf)
		if err == nil {
			t.Fatal("ожидалась ошибка при обрезанном теле ответа")
		}
		if status != http.StatusOK {
			t.Errorf("статус = %d, ожидалось %d", status, http.StatusOK)
		}
		if body != nil {
			t.Errorf("при ошибке чтения тело = %q, ожидалось nil", body)
		}
	})

	t.Run("сервер недоступен", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		url := server.URL
		server.Close()

		body, status, err := Request(ctx, url, client, []byte(`{}`), buf)
		if err == nil {
			t.Fatal("ожидалась ошибка соединения")
		}
		if status != 0 {
			t.Errorf("статус = %d, ожидалось 0", status)
		}
		if body != nil {
			t.Errorf("при ошибке тело = %q, ожидалось nil", body)
		}
	})

	t.Run("некорректный URL", func(t *testing.T) {
		body, status, err := Request(ctx, "://localhost/execute", client, []byte(`{}`), buf)
		if err == nil {
			t.Fatal("ожидалась ошибка разбора URL")
		}
		if status != 0 {
			t.Errorf("статус = %d, ожидалось 0", status)
		}
		if body != nil {
			t.Errorf("при ошибке тело = %q, ожидалось nil", body)
		}
	})

	t.Run("отменённый контекст", func(t *testing.T) {
		server, _ := server.Echo()
		defer server.Close()

		cancelled, cancel := context.WithCancel(ctx)
		cancel()

		_, status, err := Request(cancelled, server.URL, client, []byte(`{}`), buf)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("ошибка = %v, ожидалось context.Canceled", err)
		}
		if status != 0 {
			t.Errorf("статус = %d, ожидалось 0", status)
		}
	})

	t.Run("отмена во время ожидания ответа", func(t *testing.T) {
		// Хендлер держит соединение до close(release): ориентация на r.Context().Done() не
		// гарантирует, что сервер вообще заметит закрытие клиента, а httptest.Server.Close
		// ждёт возврата хендлера и на этом зависает.
		server, _, release := server.Blocked()
		defer close(release)
		defer server.Close()

		requestCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		go cancel()

		_, _, err := Request(requestCtx, server.URL, client, []byte(`{}`), buf)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("ошибка = %v, ожидалось context.Canceled", err)
		}
	})
}
