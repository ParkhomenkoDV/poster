package utils

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestMakeJSONWithSize проверяет длину, валидность и отказ на слишком маленьком размере.
func TestMakeJSONWithSize(t *testing.T) {
	tests := []struct {
		name    string
		size    int
		wantErr bool
	}{
		{name: "минимально допустимый", size: 12},
		{name: "больше обёртки", size: 100},
		{name: "меньше обёртки", size: 11, wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body, err := MakeJSONWithSize(test.size)

			if test.wantErr {
				if err == nil {
					t.Fatal("ожидалась ошибка")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(body) != test.size {
				t.Errorf("длина = %d, ожидалось %d", len(body), test.size)
			}
			if !json.Valid(body) {
				t.Errorf("невалидный JSON: %q", body)
			}
		})
	}
}

// TestMakeFileInDir проверяет создание файла заданного размера и возврат пути.
func TestMakeFileInDir(t *testing.T) {
	dir := t.TempDir()

	path, err := MakeFileInDir(dir, "req.json", 64)
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dir, "req.json") {
		t.Errorf("путь = %q, ожидалось %q", path, filepath.Join(dir, "req.json"))
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 64 {
		t.Errorf("размер файла = %d, ожидалось 64", info.Size())
	}

	if _, err := MakeFileInDir(dir, "bad.json", 4); err == nil {
		t.Error("ожидалась ошибка на размере меньше обёртки")
	}
}
