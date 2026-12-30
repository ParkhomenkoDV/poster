package send

import (
	"bytes"
	"net/http"
	"poster/internal/client"
	"poster/internal/consts"
	"poster/internal/server"
	"poster/internal/utils"
	"testing"
	"time"
)

// BenchmarkRequest измеряет round-trip одного запроса через sendRequest; сервер отвечает
// эхом. Буфер ответа один на под-замер — так же, как у воркера.
func BenchmarkRequest(b *testing.B) {
	sizes := []struct {
		name string
		size int
	}{
		{name: "small", size: 24},
		{name: "1KB", size: consts.KB},
		{name: "10KB", size: 10 * consts.KB},
		{name: "64KB", size: 64 * consts.KB},
	}

	payloads := make(map[string][]byte, len(sizes))
	for _, s := range sizes {
		if body, err := utils.MakeJSONWithSize(s.size); err != nil {
			payloads[s.name] = body
		}
	}

	server, _ := server.Echo()
	defer server.Close()

	ctx := b.Context()

	for _, s := range sizes {
		payload := payloads[s.name]

		b.Run(s.name, func(b *testing.B) {
			client, _ := client.New(
				&http.Transport{
					MaxIdleConns:        1,
					MaxIdleConnsPerHost: 1,
					MaxConnsPerHost:     1,
					WriteBufferSize:     64 * consts.KB,
					ReadBufferSize:      64 * consts.KB,
				},
				10*time.Second,
			)
			buf := &bytes.Buffer{}

			// Один запрос прогревает соединение, иначе первый замер включает handshake TCP.
			if _, _, err := Request(ctx, server.URL, client, payload, buf); err != nil {
				b.Fatalf("прогрев соединения: %v", err)
			}

			b.ReportAllocs()
			b.SetBytes(int64(len(payload)))
			b.ResetTimer()

			for b.Loop() {
				if _, _, err := Request(ctx, server.URL, client, payload, buf); err != nil {
					b.Fatalf("sendRequest: %v", err)
				}
			}
		})
	}
}
