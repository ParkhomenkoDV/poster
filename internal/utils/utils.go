package utils

import (
	"fmt"
	"os"
	"path/filepath"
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

// MakeFileInDir создаёт файл заданного размера и возвращает путь к нему.
func MakeFileInDir(dir, name string, size int) (string, error) {
	path := filepath.Join(dir, name)
	body, err := MakeJSONWithSize(size)
	if err != nil {
		return "", err
	}

	if err := os.WriteFile(path, body, 0644); err != nil {
		return "", fmt.Errorf("создание %s: %v", name, err)
	}

	return path, nil
}

// MakeFilesInDir создаёт каталог из count заявок тела requestK КиБ и возвращает его путь.
func MakeFilesInDir(dir string, size, count int) error {
	for i := range count {
		if _, err := MakeFileInDir(dir, fmt.Sprintf("%d.json", i), size); err != nil {
			return err
		}
	}

	return nil
}
