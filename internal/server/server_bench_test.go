package server

import (
	"io"
	"strings"
	"testing"
)

// BenchmarkEcho измеряет пропуск одного эхо-запроса через httptest-сервер.
func BenchmarkEcho(b *testing.B) {
	srv, _ := Echo()
	defer srv.Close()

	client := srv.Client()
	body := []byte(`{"id":1}`)

	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	b.ResetTimer()

	for b.Loop() {
		resp, err := client.Post(srv.URL, "application/json", strings.NewReader(string(body)))
		if err != nil {
			b.Fatal(err)
		}
		if _, err := io.Copy(io.Discard, resp.Body); err != nil {
			b.Fatal(err)
		}
		resp.Body.Close()
	}
}
