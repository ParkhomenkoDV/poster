# Poster

Массовая отправка HTTP-запросов (POST) с JSON-телами из файлов и сохранение ответов.

![](./assets/images/poster.jpg)

- Параллельная обработка файлов с помощью пула воркеров.
- Переиспользование HTTP-соединений (keep-alive).
- Буферизация чтения файлов для минимизации аллокаций.
- Прогресс-бар с отображением скорости и ETA.
- Гибкое логирование (JSON-формат, уровни, вывод в файл или stdout).
- Форматирование ответов (`-indent`) опционально.
- Сохранение ответов в json (`-format=json`) / protobuf-конверт (`-format=pb`)
- Graceful shutdown по сигналам SIGINT/SIGTERM.
- Полный набор тестов и бенчмарков.

## Requirements

- Go 1.25 или выше
- Сервер, принимающий POST-запросы с `Content-Type`: `application/json`

## Usage

1. Поднять сервер по адресу `URL`
2. Запустить Poster командой:
 
```bash
go run poster.go [-url <URL>] [-req <dir>] [-indent] [-timeout N] [-workers N] [-log S]
```

Флаг        | Описание                           | По умолчанию
------------|------------------------------------|------------------------------
`url`       | URL сервера для отправки запросов  | `http://localhost:8080/execute`
`req`       | Директория с JSON-файлами запросов | `./requests`
`indent`    | Форматирование ответа              | `false`
`timeout`   | Таймаут HTTP-запросов (секунды)    | `10`
`workers`   | Количество параллельных воркеров   | `runtime.NumCPU()`
`log`       | Уровень логирования (`""`, `debug`, `info`, `warn`, `error`) | `""` (не логировать)

3. Результат прогона находится в директории `responses`

## Build

```bash
go build -o poster poster.go
./poster
```

## Structure
```
poster/
├── internal/
│   ├── config/
│   │   └── config.go      # Конфигурация программы
│   ├── logger/
│   │   └── logger.go      # Логгер
│   ├── proto/
│   │   |── envelope.go    # Кодирование
│   │   └── response.proto # Protobuf
├── requests/              # Директория с запросами
│   ├── 1.json
│   ├── 2.json
│   └── ...
├── responses/             # Директория с ответами (создается автоматически)
│   ├── 1.json
│   ├── 2.json
│   └── ...
├── vendor/                # Внешние зависисмости
│   └── ...
├── go.mod                 # Модуль Go
├── Makefile               # Команды
├── poster.go              # Основной файл программы
└── README.md              # Документация
```

## Architecture
```
requests/*.json
       |
       v
  [taskChan] --> workers (goroutines)
       |         |
       |         v
       |    readFile() -> валидация
       |         |
       |         v
       |    sendRequest() (HTTP POST)
       |         |
       |         v
       |    saveResponse()
       |         |
       |         v
       +----> resultChan
                  |
                  v
            сбор статистики
                  |
                  v
            responses/*.json | .pb
```
Каждый воркер читает файл, отправляет запрос, сохраняет ответ. Используется общий пул соединений HTTP.

## Benchmarks

```
goos: darwin
goarch: arm64
pkg: poster
cpu: Apple M4
BenchmarkReadFile/single/1KB-10                   161312              7528 ns/op             408 B/op          4 allocs/op
BenchmarkReadFile/single/100KB-10                  98797             10201 ns/op             409 B/op          4 allocs/op
BenchmarkReadFile/single/1MB-10                    41065             29319 ns/op             433 B/op          4 allocs/op
BenchmarkReadFile/single/10MB-10                    2601            392454 ns/op            4439 B/op          4 allocs/op
BenchmarkReadFile/buffer/cap-512-10                40658             29724 ns/op             433 B/op          4 allocs/op
BenchmarkReadFile/buffer/cap-1024-10               40047             29640 ns/op             434 B/op          4 allocs/op
BenchmarkReadFile/buffer/cap-4096-10               40303             30145 ns/op             434 B/op          4 allocs/op
BenchmarkReadFile/buffer/cap-16384-10              40112             30253 ns/op             434 B/op          4 allocs/op
BenchmarkReadFile/buffer/cap-65536-10              40136             30055 ns/op             434 B/op          4 allocs/op
BenchmarkReadFile/buffer/cap-1048576-10            40082             29849 ns/op             408 B/op          4 allocs/op
BenchmarkReadFile/parallel-10                      52100             22643 ns/op             609 B/op          4 allocs/op
BenchmarkSendRequest/small-10                      39844             29145 ns/op            8220 B/op         86 allocs/op
BenchmarkSendRequest/medium-10                     39238             29984 ns/op           10118 B/op         90 allocs/op
BenchmarkSendRequest/large-10                      34771             34104 ns/op           40959 B/op         99 allocs/op
Benchmark_saveResponse/indent-10                   42356             27487 ns/op            1770 B/op          7 allocs/op
Benchmark_saveResponse/no-indent-10                46374             26855 ns/op             328 B/op          4 allocs/op
```