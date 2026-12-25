# proto

## Benchmarks

```
goos: darwin
goarch: arm64
pkg: poster/internal/proto
cpu: Apple M4
BenchmarkMarshalAppend/small-10                 188107896                6.256 ns/op           0 B/op          0 allocs/op
BenchmarkMarshalAppend/4KiB-10                  30877730                39.76 ns/op            0 B/op          0 allocs/op
BenchmarkMarshalAppend/64KiB-10                  1375935               838.4 ns/op             0 B/op          0 allocs/op
```