package manager

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// TestReadFile проверяет чтение файлов разным начальным размером буфера.
func TestReadFile(t *testing.T) {
	const small = `{"id":1}`

	tests := []struct {
		name       string
		want       []byte
		initialCap int
	}{
		{name: "файл меньше буфера", want: []byte(small), initialCap: initReadCap},
		{name: "ёмкость равна размеру файла", want: []byte(small), initialCap: len(small)},
		{name: "ёмкость меньше файла", want: bytes.Repeat([]byte("x"), initReadCap+1), initialCap: 16},
		{name: "пустой файл", want: nil, initialCap: initReadCap},
		{name: "многострочный JSON", want: []byte("{\n  \"a\": [1, 2, 3]\n}\n"), initialCap: initReadCap},
		{name: "байты не ASCII", want: []byte(`{"s":"привет"}`), initialCap: initReadCap},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "request.json")
			if err := os.WriteFile(path, test.want, 0644); err != nil {
				t.Fatal(err)
			}

			buf := make([]byte, 0, test.initialCap)

			data, size, err := readFile(path, &buf)
			if err != nil {
				t.Fatalf("readFile: %v", err)
			}

			if size != uint64(len(test.want)) {
				t.Errorf("размер = %d, ожидалось %d", size, len(test.want))
			}
			if !bytes.Equal(data, test.want) {
				t.Errorf("данные = %q, ожидалось %q", data, test.want)
			}
			if cap(buf) < len(test.want) {
				t.Errorf("ёмкость буфера = %d, должно хватать для %d байт", cap(buf), len(test.want))
			}
		})
	}
}

// TestReadFileBufferReuse проверяет переиспользование буфера:
// чтение меньшего файла после большего не должно тянуть хвост предыдущих данных и перевыделять память.
func TestReadFileBufferReuse(t *testing.T) {
	dir := t.TempDir()

	big := bytes.Repeat([]byte("b"), 64*1024)
	small := []byte(`{"id":2}`)

	bigPath := filepath.Join(dir, "big.json")
	smallPath := filepath.Join(dir, "small.json")

	if err := os.WriteFile(bigPath, big, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(smallPath, small, 0644); err != nil {
		t.Fatal(err)
	}

	steps := []struct {
		path string
		want []byte
	}{
		{path: smallPath, want: small},
		{path: bigPath, want: big},
		{path: smallPath, want: small},
		{path: bigPath, want: big},
	}

	buf := make([]byte, 0, 1024)

	for i, step := range steps {
		data, size, err := readFile(step.path, &buf)
		if err != nil {
			t.Fatalf("шаг %d: readFile: %v", i, err)
		}
		if !bytes.Equal(data, step.want) {
			t.Errorf("шаг %d: данные = %d байт, ожидалось %d байт", i, len(data), len(step.want))
		}
		if size != uint64(len(step.want)) {
			t.Errorf("шаг %d: размер = %d, ожидалось %d", i, size, len(step.want))
		}
	}

	grown := cap(buf)
	data, _, err := readFile(smallPath, &buf)
	if err != nil {
		t.Fatalf("readFile после роста: %v", err)
	}
	if len(data) != len(small) {
		t.Errorf("длина = %d, ожидалось %d", len(data), len(small))
	}
	if cap(buf) != grown {
		t.Errorf("буфер перевыделен при чтении меньшего файла: ёмкость %d, ожидалось %d", cap(buf), grown)
	}
}

// TestReadFileErrors проверяет отказ на недоступном файле и на каталоге вместо файла.
func TestReadFileErrors(t *testing.T) {
	dir := t.TempDir()

	subDir := filepath.Join(dir, "requests")
	if err := os.Mkdir(subDir, 0755); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		path string
	}{
		{name: "файла нет", path: filepath.Join(dir, "missing.json")},
		{name: "каталог вместо файла", path: subDir},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			buf := make([]byte, 0, 16)

			data, size, err := readFile(test.path, &buf)
			if err == nil {
				t.Fatalf("ожидалась ошибка, получено %d байт данных", len(data))
			}
			if data != nil || size != 0 {
				t.Errorf("при ошибке данные = %q, размер = %d, ожидалось nil/0", data, size)
			}
		})
	}
}

// TestGrow проверяет рост буфера: кратное наращивание, прямое выделение под большой файл
// и защиту от переполнения при умножении.
func TestGrow(t *testing.T) {
	tests := []struct {
		name     string
		capacity uint64
		need     uint64
		increase uint64
		want     uint64
	}{
		{name: "нулевая ёмкость — ровно под файл", capacity: 0, need: 100, increase: 2, want: 100},
		{name: "нулевой множитель — ровно под файл", capacity: 64, need: 100, increase: 0, want: 100},
		{name: "кратное наращивание", capacity: 64, need: 100, increase: 2, want: 128},
		{name: "граница кратного роста", capacity: 64, need: 128, increase: 2, want: 128},
		{name: "файл больше удвоенной ёмкости", capacity: 64, need: 200, increase: 2, want: 200},
		{name: "множитель больше ёмкости", capacity: 8, need: 600, increase: 16, want: 600},
		{
			name:     "переполнение при умножении",
			capacity: math.MaxUint64/2 + 1,
			need:     1 << 20,
			increase: 2,
			want:     1 << 20,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := grow(test.capacity, test.need, test.increase); got != test.want {
				t.Errorf("grow(%d, %d, %d) = %d, ожидалось %d",
					test.capacity, test.need, test.increase, got, test.want)
			}
		})
	}
}
