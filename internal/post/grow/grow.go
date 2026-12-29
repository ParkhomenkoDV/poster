package grow

import "math"

// Up возвращает емкость не меньше need, наращивая имеющуюся в increase.
func Up(capacity, need, increase uint64) uint64 {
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
