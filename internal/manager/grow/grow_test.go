package grow

import (
	"math"
	"testing"
)

// TestUp проверяет рост буфера:
// кратное наращивание, прямое выделение под большой файл и защиту от переполнения при умножении.
func TestUp(t *testing.T) {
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
			if got := Up(test.capacity, test.need, test.increase); got != test.want {
				t.Errorf("grow(%d, %d, %d) = %d, ожидалось %d",
					test.capacity, test.need, test.increase, got, test.want)
			}
		})
	}
}
