# Poster

Массовая отправка HTTP-запросов (POST) с JSON-телами из файлов и сохранение ответов.

![](./assets/images/poster.jpg)

- Параллельная обработка файлов с помощью пула воркеров.
- Переиспользование HTTP-соединений (keep-alive).
- Буферизация чтения файлов для минимизации аллокаций.
- Прогресс-бар с отображением скорости и ETA.
- Гибкое логирование (JSON-формат, уровни, вывод в файл или stdout).
- Форматирование ответов (pretty-print) опционально.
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
`log`       | Уровень логирования (`debug`, `info`, `warn`, `error`, `fatal`) | `""` (не логировать)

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
│   │   └── config.go     # Конфигурация программы
│   │   └── flags.go      # Флаги программы
│   ├── logger/
│   │   └── logger.go     # Логгер
│   ├── progress/
│   │   └── progress.go   # Прогресс бар
├── requests/             # Директория с запросами
│   ├── 1.json
│   ├── 2.json
│   └── ...
├── responses/            # Директория с ответами (создается автоматически)
│   ├── 1.json
│   ├── 2.json
│   └── ...
├── vendor/               # Внешние зависисмости
│   └── ...
├── go.mod                # Модуль Go
├── Makefile              # Команды
├── poster.go             # Основной файл программы
└── README.md             # Документация
```

## Architecture
```
requests/*.json
       |
       v
  [taskChan] --> workers (goroutines)
       |         |
       |         v
       |    readFile() -> валидация JSON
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
            responses/*.json
```
Каждый воркер читает файл, отправляет запрос, сохраняет ответ. Используется общий пул соединений HTTP.

## Benchmarks

```
goos: darwin
goarch: arm64
pkg: poster
cpu: Apple M4
BenchmarkReadFile/single/1KB-10                   128796              9924 ns/op             408 B/op          4 allocs/op
BenchmarkReadFile/single/100KB-10                  80323             12756 ns/op             410 B/op          4 allocs/op
BenchmarkReadFile/single/1MB-10                    32082             36030 ns/op             473 B/op          4 allocs/op
BenchmarkReadFile/single/10MB-10                    2288            485899 ns/op            9573 B/op          4 allocs/op
BenchmarkReadFile/buffer-sizes/cap-512-10                  37666             32021 ns/op             463 B/op          4 allocs/op
BenchmarkReadFile/buffer-sizes/cap-1024-10                 39501             32619 ns/op             461 B/op          4 allocs/op
BenchmarkReadFile/buffer-sizes/cap-4096-10                 36994             32278 ns/op             464 B/op          4 allocs/op
BenchmarkReadFile/buffer-sizes/cap-16384-10                38761             33670 ns/op             462 B/op          4 allocs/op
BenchmarkReadFile/buffer-sizes/cap-65536-10                36130             30654 ns/op             466 B/op          4 allocs/op
BenchmarkReadFile/buffer-sizes/cap-1048576-10              35862             30618 ns/op             408 B/op          4 allocs/op
BenchmarkReadFile/parallel-10                              51848             22519 ns/op             813 B/op          4 allocs/op
BenchmarkSendRequest/small-10                              40064             28333 ns/op            8227 B/op         86 allocs/op
BenchmarkSendRequest/medium-10                             41544             29317 ns/op           10105 B/op         90 allocs/op
BenchmarkSendRequest/large-10                              36746             32881 ns/op           40797 B/op         99 allocs/op
Benchmark_saveResponse/indent-10                           43849             30072 ns/op            1754 B/op          7 allocs/op
Benchmark_saveResponse/no-indent-10                        40638             27726 ns/op             312 B/op          4 allocs/op
```