# Progress

Пакет `progress` предоставляет прогресс-бар с периодическим обновлением для Go-приложений.

Бар рисует одну перетирающуюся строку. 
Первый кадр - сразу при старте, последующие - через `interval`.
Один бар расчитан на один поток вывода! Несколько баров затирают друг друга!

## Requirements

Go 1.25 или выше

## Install

```bash
go get github.com/ParkhomenkoDV/Go/pkg/progress
```

## Usage

### Fields

| Поле         | Тип             | Описание                                                |
|--------------|-----------------|---------------------------------------------------------|
| `interval`   | `time.Duration` | Частота обновления кадра (не меньше 5 мс).              |
| `description`| `string`        | Текст, выводимый перед прогресс-баром.                  |
| `length`     | `uint8`         | Длина шкалы в символах (0 – не отображать).             |
| `total`      | `uint64`        | Общее количество единиц работы (0 – неизвестно).        |
| `showETA`    | `bool`          | Показывать оценочное время до завершения.               |
| `showSpeed`  | `bool`          | Показывать скорость обработки (`it/s`).                 |
| `leave`      | `bool`          | Оставить последний кадр после завершения.               |

### Auto
```go
package main

import (
    "context"
    "errors"
    "time"
    
    "github.com/ParkhomenkoDV/Go/pkg/progress"
)

func work() error {
    return errors.New("Элемент не обработан")
}

func main() {
    bar := progress.New(1*time.Second, "Loading", 50, 100, true, true, true)
    defer bar.Start(context.Background())()

    // Симуляция работы
    go func() {
        for range 1000 {
            bar.Add(1)
            if err := work(); err != nil {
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
    
    "github.com/ParkhomenkoDV/Go/pkg/progress"
)

func main() {
    var (
        wgBar sync.WaitGroup // ждун
        bar   = progress.New(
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
    wgBar.Go(func() {
        bar.Show(ctxBar)
    })
    
    for range 100 {
        bar.Add(1)
        time.Sleep(100 * time.Millisecond) // Симуляция работы
    }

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
pkg: github.com/ParkhomenkoDV/Go/pkg/progress
cpu: Apple M4
BenchmarkAdd-10                 39396144                37.94 ns/op            0 B/op          0 allocs/op
BenchmarkAddError-10            34805307                38.81 ns/op            0 B/op          0 allocs/op
BenchmarkGetLoad-10             45493964                25.53 ns/op           64 B/op          1 allocs/op
BenchmarkFormatDuration-10      11172004               106.4 ns/op            40 B/op          5 allocs/op
```

## License

MIT