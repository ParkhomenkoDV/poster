package utils

import (
	"strings"
	"testing"
)

// MakeJSONWithSize собирает валидный JSON длиной ровно size байт.
func MakeJSONWithSize(tb testing.TB, size int) []byte {
	tb.Helper()

	const envelope = `{"data":""}`
	if size <= len(envelope) {
		tb.Fatalf("размер %d меньше служебной обёртки %d байт", size, len(envelope))
	}

	return []byte(`{"data":"` + strings.Repeat("a", size-len(envelope)) + `"}`)
}
