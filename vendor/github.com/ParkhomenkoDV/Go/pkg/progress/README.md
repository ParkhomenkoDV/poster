# Progress

Пакет `progress` предоставляет прогресс-бар с периодическим обновлением для Go-приложений.

## Requirements

Go 1.25 или выше

## Install

```bash
go get github.com/ParkhomenkoDV/Go/progress
```

## Usage

### Fields

| Поле         | Тип             | Описание                                                |
|--------------|-----------------|---------------------------------------------------------|
| `interval`   | `time.Duration` | Частота обновления.                                     |
| `description`| `string`        | Текст, выводимый перед прогресс-баром.                  |
| `length`     | `uint8`         | Длина шкалы в символах (0 – не отображать).             |
| `total`      | `uint64`        | Общее количество единиц работы (0 – неизвестно).        |
| `showETA`    | `bool`          | Показывать оценочное время до завершения.               |
| `showSpeed`  | `bool`          | Показывать скорость обработки (шт/с).                   |
| `leave`      | `bool`          | Оставить прогресс полсе завершения.                     |

### Auto
```go
package main

import (
    "context"
    "time"
    
    "github.com/ParkhomenkoDV/Go/progress"
)

func main() {
    var (
        bar = progress.New(1*time.Second, "Loading", 50, 100, true, true, true)
    ) 
    defer bar.Start(context.Background())()

    // Симуляция работы
    go func() {
        for i := 0; i < 1000; i++ {
            bar.Add(1)
            if err := doWork(); err != nil {
                bar.AddError(1)
            }
        }
    }()
}
```

### Manual
```go
package main

import (
    "context"
    "time"
    
    "github.com/ParkhomenkoDV/Go/progress"
)

func main() {
    var (
        wgBar         sync.WaitGroup // ждун
        bar = progress.New(
            500*time.Millisecond, // интервал обновления
            "Loading",            // описание
            20,                   // длина шкалы
            100,                  // всего элементов
            true,                 // показывать ETA
            true,                 // показывать скорость
            true,                 // оставить прогресс после завершения
        )
        ctxBar, cancelBar = context.WithCancel(context.Background())
    ) 
    wgBar.Add(1) 
    go func() {
        defer wgBar.Done()
        bar.Show(ctxBar)
    }()

    go func() {
        // Симуляция работы
        for i := 0; i < 100; i++ {
            bar.Add(1)
            time.Sleep(100 * time.Millisecond)
        }
    }()

    cancelBar()
    wgBar.Wait()
}
```

## Result

```
Loading 100% |-------   | 69/100 ❌ 0 ⏰ 0h3m15s ⚡️ 100.0 it/s 
```

## Benchmarks
```
goos: darwin
goarch: arm64
pkg: github.com/ParkhomenkoDV/progress
cpu: Apple M4
BenchmarkAdd-10                 37953714                37.83 ns/op            0 B/op          0 allocs/op
BenchmarkAddError-10            34291021                38.46 ns/op            0 B/op          0 allocs/op
BenchmarkGetLoad-10             47274726                23.99 ns/op           64 B/op          1 allocs/op
BenchmarkFormatDuration-10       9480038               124.0 ns/op            48 B/op          6 allocs/op
```

## License

MIT