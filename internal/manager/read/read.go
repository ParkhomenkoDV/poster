package read

import (
	"fmt"
	"io"
	"os"

	"poster/internal/consts"
	"poster/internal/manager/grow"
)

// InitCapacity — стартовая ёмкость читательского буфера воркера.
const InitCapacity = 32 * consts.KB

// File читает файл, переиспользуя буфер.
func File(dir string, buf *[]byte) ([]byte, uint64, error) {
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
		*buf = make([]byte, grow.Up(uint64(cap(*buf)), fileSize, 2))
	}

	// Читаем в пред-выделенный буфер
	data := (*buf)[:fileSize]
	n, err := io.ReadFull(file, data)
	if err != nil {
		return nil, 0, fmt.Errorf("reading file: %w", err)
	}

	return data[:n], fileSize, nil
}
