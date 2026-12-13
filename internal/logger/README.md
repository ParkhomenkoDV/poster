# Benchmarks
```
goos: darwin
goarch: arm64
pkg: poster/internal/logger
cpu: Apple M4
BenchmarkLogInfo-10                      1963886               604.3 ns/op           777 B/op          7 allocs/op
BenchmarkLogDebug-10                     2001892               598.5 ns/op           809 B/op          7 allocs/op
BenchmarkLogError-10                     2004452               598.6 ns/op           809 B/op          7 allocs/op
BenchmarkLogWithOneField-10              1923366               621.9 ns/op          1130 B/op          8 allocs/op
BenchmarkLogWithTenFields-10             1000000              1135 ns/op            1869 B/op         10 allocs/op
BenchmarkLogWithFieldsMerge-10           1200650               999.5 ns/op          1290 B/op          8 allocs/op
BenchmarkLogParallel-10                  1753888               661.7 ns/op          1135 B/op          8 allocs/op
BenchmarkLogWithCallerInfo-10            1951092               611.9 ns/op           809 B/op          7 allocs/op
BenchmarkLogNoOutput-10                  3001392               409.2 ns/op           296 B/op          3 allocs/op
```