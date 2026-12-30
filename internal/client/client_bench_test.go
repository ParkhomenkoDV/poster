package client

import (
	"net/http"
	"testing"
	"time"
)

// BenchmarkNew измеряет создание клиента.
func BenchmarkNew(b *testing.B) {
	transport := &http.Transport{}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := New(transport, 5*time.Second); err != nil {
			b.Fatal(err)
		}
	}
}
