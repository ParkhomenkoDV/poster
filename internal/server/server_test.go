package server

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// TestStatus проверяет фиксированный статус, тело и счётчик запросов.
func TestStatus(t *testing.T) {
	srv, served := Status(http.StatusTeapot, `{"e":1}`)
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusTeapot {
		t.Errorf("статус = %d, ожидалось %d", resp.StatusCode, http.StatusTeapot)
	}
	if string(body) != `{"e":1}` {
		t.Errorf("тело = %q", body)
	}
	if got := served.Load(); got != 1 {
		t.Errorf("счётчик = %d, ожидалось 1", got)
	}
}

// TestEcho проверяет эхо тела, заголовок ответа и счётчик запросов.
func TestEcho(t *testing.T) {
	srv, served := Echo()
	defer srv.Close()

	payload := `{"id":1}`
	resp, err := http.Post(srv.URL, "application/json", strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("статус = %d, ожидалось 200", resp.StatusCode)
	}
	if string(body) != payload {
		t.Errorf("тело = %q, ожидалось %q", body, payload)
	}
	if got := served.Load(); got != 1 {
		t.Errorf("счётчик = %d, ожидалось 1", got)
	}
}

// TestBlocked проверяет, что сервер держит запрос до release и сообщает о нём в inflight.
func TestBlocked(t *testing.T) {
	srv, inflight, release := Blocked()
	// Порядок важен: release закрывается раньше Close, иначе Close ждёт незавершённый хендлер.
	defer srv.Close()
	defer close(release)

	go func() {
		resp, err := http.Get(srv.URL)
		if err == nil {
			resp.Body.Close()
		}
	}()

	select {
	case <-inflight:
	case <-t.Context().Done():
		t.Fatal("сервер не сообщил о входящем запросе")
	}
}
