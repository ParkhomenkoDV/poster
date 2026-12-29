package manager

import (
	"bytes"
	"poster/internal/consts"
	"poster/internal/manager/write/utils"
	"testing"
)

// BenchmarkSendRequest измеряет round-trip одного запроса через sendRequest; сервер отвечает
// эхом. Буфер ответа один на под-замер — так же, как у воркера.
func BenchmarkSendRequest(b *testing.B) {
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
		payloads[s.name] = utils.BenchPayload(b, s.size)
	}

	stub, _ := echoServer(b)
	ctx := b.Context()

	for _, s := range sizes {
		payload := payloads[s.name]

		b.Run(s.name, func(b *testing.B) {
			client := testClient(1)
			buf := &bytes.Buffer{}

			// Один запрос прогревает соединение, иначе первый замер включает handshake TCP.
			if _, _, err := sendRequest(ctx, stub.URL, client, payload, buf); err != nil {
				b.Fatalf("прогрев соединения: %v", err)
			}

			b.ReportAllocs()
			b.SetBytes(int64(len(payload)))
			b.ResetTimer()

			for b.Loop() {
				if _, _, err := sendRequest(ctx, stub.URL, client, payload, buf); err != nil {
					b.Fatalf("sendRequest: %v", err)
				}
			}
		})
	}
}
