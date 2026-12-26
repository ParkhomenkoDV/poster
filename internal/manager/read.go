package manager

import (
	"fmt"
	"io"
	"os"
)

// ReadFile читает файл, переиспользуя буфер
func ReadFile(dir string, buf *[]byte) ([]byte, int64, error) {
	file, err := os.Open(dir)
	if err != nil {
		return nil, 0, fmt.Errorf("opening file: %w", err)
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return nil, 0, fmt.Errorf("getting file info: %w", err)
	}

	fileSize := stat.Size()

	// Расширяем буфер если нужно
	if int64(cap(*buf)) < fileSize {
		*buf = make([]byte, fileSize)
	}

	// Читаем в пред-выделенный буфер
	data := (*buf)[:fileSize]
	n, err := io.ReadFull(file, data)
	if err != nil {
		return nil, 0, fmt.Errorf("reading file: %w", err)
	}

	return data[:n], fileSize, nil
}
