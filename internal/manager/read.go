package manager

import (
	"fmt"
	"io"
	"os"
)

// readFile читает файл, переиспользуя буфер
func readFile(dir string, buf *[]byte) ([]byte, uint64, error) {
	file, err := os.Open(dir)
	if err != nil {
		return nil, 0, fmt.Errorf("opening file: %w", err)
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return nil, 0, fmt.Errorf("getting file info: %w", err)
	}

	fileSize := uint64(stat.Size())

	// Расширяем буфер если нужно
	if uint64(cap(*buf)) < fileSize {
		*buf = make([]byte, grow(uint64(cap(*buf)), fileSize, 2))
	}

	// Читаем в пред-выделенный буфер
	data := (*buf)[:fileSize]
	n, err := io.ReadFull(file, data)
	if err != nil {
		return nil, 0, fmt.Errorf("reading file: %w", err)
	}

	return data[:n], fileSize, nil
}

// grow возвращает емкость не меньше need, наращивая имеющуюся в increase.
func grow(capacity, need, increase uint64) uint64 {
	switch {
	case need <= capacity:
		return capacity
	case 0 < capacity && 0 < capacity*increase && need <= capacity*increase:
		return capacity * increase
	default:
		return need
	}
}
