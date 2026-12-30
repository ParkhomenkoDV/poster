package read

import (
	"fmt"
	"io"
	"math"
	"os"

	"poster/internal/consts"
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
		*buf = make([]byte, growUp(uint64(cap(*buf)), fileSize, 2))
	}

	// Читаем в пред-выделенный буфер
	data := (*buf)[:fileSize]
	n, err := io.ReadFull(file, data)
	if err != nil {
		return nil, 0, fmt.Errorf("reading file: %w", err)
	}

	return data[:n], fileSize, nil
}

// growUp возвращает емкость не меньше need, наращивая имеющуюся в increase.
func growUp(capacity, need, increase uint64) uint64 {
	if capacity == 0 || increase == 0 {
		return need
	}
	if capacity > math.MaxUint64/increase {
		return need // не можем безопасно умножить
	}
	if need <= capacity*increase {
		return capacity * increase
	}
	return need
}
