# proto

## Benchmarks

```
goos: darwin
goarch: arm64
pkg: poster/internal/proto
cpu: Apple M4
BenchmarkMarshalAppend/small-10                 184155561                6.168 ns/op           0 B/op          0 allocs/op
BenchmarkMarshalAppend/4KiB-10                  30864792                39.02 ns/op            0 B/op          0 allocs/op
BenchmarkMarshalAppend/64KiB-10                  1282306               892.3 ns/op             0 B/op          0 allocs/op
BenchmarkUnmarshal/small-10                     43103704                27.65 ns/op     1012.51 MB/s          24 B/op          2 allocs/op
BenchmarkUnmarshal/4KiB-10                       3788302               317.9 ns/op      12926.73 MB/s       4104 B/op          2 allocs/op
BenchmarkUnmarshal/64KiB-10                       363021              3173 ns/op        20658.82 MB/s      65544 B/op          2 allocs/op
```