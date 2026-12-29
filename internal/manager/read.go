package manager

import (
	"fmt"
	"io"
	"math"
	"os"

	"poster/internal/consts"
)

// initReadCap — стартовая ёмкость читательского буфера воркера:
// типовое тело запроса помещается в неё без перераспределения на первом же файле.
const initReadCap = 32 * consts.KB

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
