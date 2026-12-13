# logger

Пакет `logger` — тонкая обёртка над стандартным `log/slog` для создания JSON-логгера, пишущего в файл.

# Usage

```go
func main() {
	log, closeFn, err := logger.New("info", "app.log", false)
	if err != nil {
		panic(err)
	}
	defer func() {
		if err := closeFn(); err != nil {
			// логгер уже может быть недоступен — пишем в stderr
			slog.Error("закрытие логгера", "err", err)
		}
	}()

	log.Info("сервис запущен", "port", 8080)
	log.Warn("низкий запас диска", "free_mb", 120)
	log.Error("ошибка запроса", "code", 500)
}
```

# Result 

```json
{"time":"2024-01-01T12:00:00.000Z","level":"INFO","msg":"сервис запущен","port":8080}
{"time":"2024-01-01T12:00:01.000Z","level":"WARN","msg":"низкий запас диска","free_mb":120}
{"time":"2024-01-01T12:00:02.000Z","level":"ERROR","msg":"ошибка запроса","code":500}
```

# Benchmarks
```
goos: darwin
goarch: arm64
pkg: poster/internal/logger
cpu: Apple M4
BenchmarkGetLevel/debug-10      222738679                5.288 ns/op           0 B/op          0 allocs/op
BenchmarkGetLevel/info-10       249735782                4.740 ns/op           0 B/op          0 allocs/op
BenchmarkGetLevel/warn-10       253316332                4.751 ns/op           0 B/op          0 allocs/op
BenchmarkGetLevel/warning-10    183472644                6.527 ns/op           0 B/op          0 allocs/op
BenchmarkGetLevel/error-10      209531058                5.749 ns/op           0 B/op          0 allocs/op
BenchmarkGetLevel/fatal-10      218045209                5.596 ns/op           0 B/op          0 allocs/op
BenchmarkGetLevel/off-10        277379232                4.324 ns/op           0 B/op          0 allocs/op
BenchmarkGetLevel/#00-10        438966171                2.737 ns/op           0 B/op          0 allocs/op
BenchmarkGetLevel/__INFO__-10   61381466                18.87 ns/op            8 B/op          1 allocs/op
BenchmarkNew-10                   157382              7429 ns/op             576 B/op         11 allocs/op
BenchmarkNew_Off-10             77907745                15.03 ns/op           16 B/op          1 allocs/op
BenchmarkLog_AddSource/NoSource-10                874972              1455 ns/op               8 B/op          0 allocs/op
BenchmarkLog_AddSource/WithSource-10              635674              1942 ns/op             592 B/op          7 allocs/op
BenchmarkLog_Levels/Debug_at_Debug-10             982431              1226 ns/op               0 B/op          0 allocs/op
BenchmarkLog_Levels/Info_at_Debug-10              993640              1276 ns/op               0 B/op          0 allocs/op
BenchmarkLog_Levels/Debug_at_Info_filtered-10           295300718                4.048 ns/op           0 B/op          0 allocs/op
BenchmarkLog_Levels/Info_at_Info-10                       948194              1223 ns/op               0 B/op          0 allocs/op
BenchmarkLog_Levels/Warn_at_Info-10                       992053              1229 ns/op               0 B/op          0 allocs/op
BenchmarkLog_Levels/Error_at_Info-10                      994777              1225 ns/op               0 B/op          0 allocs/op
BenchmarkLog_Levels/Info_at_Warn_filtered-10            294455524                4.069 ns/op           0 B/op          0 allocs/op
BenchmarkLog_Levels/Error_at_Off_filtered-10            341022644                3.513 ns/op           0 B/op          0 allocs/op
BenchmarkLog_WithAttrs/Plain-10                           924394              1301 ns/op               0 B/op          0 allocs/op
BenchmarkLog_WithAttrs/WithAttrs-10                       660884              1543 ns/op               0 B/op          0 allocs/op
BenchmarkLog_WithAttrs/WithGroup-10                       944788              1551 ns/op               0 B/op          0 allocs/op
BenchmarkDiscard-10                                     284188968                4.228 ns/op           0 B/op          0 allocs/op
BenchmarkLog_Parallel-10                                  597955              1970 ns/op               0 B/op          0 allocs/op
BenchmarkClose-10                                         155604              7511 ns/op             576 B/op         11 allocs/op
BenchmarkClose_Repeated-10                              640561698                1.870 ns/op           0 B/op          0 allocs/op
```