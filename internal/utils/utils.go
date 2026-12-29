package utils

import (
	"fmt"
	"strings"
)

// MakeJSONWithSize собирает валидный JSON длиной ровно size байт.
func MakeJSONWithSize(size int) ([]byte, error) {
	const envelope = `{"data":""}`

	if size <= len(envelope) {
		return nil, fmt.Errorf("размер %d меньше служебной обёртки %d байт", size, len(envelope))
	}

	return []byte(`{"data":"` + strings.Repeat("a", size-len(envelope)) + `"}`), nil
}
