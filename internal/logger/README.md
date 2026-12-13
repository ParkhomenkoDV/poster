# Benchmarks
```
goos: darwin
goarch: arm64
pkg: poster/internal/logger
cpu: Apple M4
BenchmarkLogInfo-10                      2044110               577.7 ns/op           584 B/op          5 allocs/op
BenchmarkLogDebug-10                     2099517               570.4 ns/op           600 B/op          5 allocs/op
BenchmarkLogError-10                     2098640               569.8 ns/op           600 B/op          5 allocs/op
BenchmarkLogWithOneField-10              2080996               576.2 ns/op           905 B/op          6 allocs/op
BenchmarkLogWithTenFields-10             1000000              1065 ns/op            1438 B/op          8 allocs/op
BenchmarkLogWithFieldsMerge-10           1256013               955.1 ns/op           985 B/op          6 allocs/op
BenchmarkLogParallel-10                  1627353               717.3 ns/op           910 B/op          6 allocs/op
BenchmarkLogWithCallerInfo-10            2066293               580.2 ns/op           600 B/op          5 allocs/op
BenchmarkLogNoOutput-10                  2863772               418.5 ns/op           296 B/op          3 allocs/op
```