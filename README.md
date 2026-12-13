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
│   │   └── config.go     # Конфигурация программы
│   ├── logger/
│   │   └── logger.go     # Логгер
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
BenchmarkReadFile/single/1KB-10                   157873              7566 ns/op             408 B/op          4 allocs/op
BenchmarkReadFile/single/100KB-10                 117807             10322 ns/op             408 B/op          4 allocs/op
BenchmarkReadFile/single/1MB-10                    40971             30756 ns/op             433 B/op          4 allocs/op
BenchmarkReadFile/single/10MB-10                    2521            468348 ns/op            4567 B/op          4 allocs/op
BenchmarkReadFile/buffer-sizes/cap-512-10                  40269             30195 ns/op             434 B/op          4 allocs/op
BenchmarkReadFile/buffer-sizes/cap-1024-10                 40161             30518 ns/op             434 B/op          4 allocs/op
BenchmarkReadFile/buffer-sizes/cap-4096-10                 40108             29763 ns/op             434 B/op          4 allocs/op
BenchmarkReadFile/buffer-sizes/cap-16384-10                39710             30712 ns/op             434 B/op          4 allocs/op
BenchmarkReadFile/buffer-sizes/cap-65536-10                39368             30156 ns/op             434 B/op          4 allocs/op
BenchmarkReadFile/buffer-sizes/cap-1048576-10              39997             30091 ns/op             408 B/op          4 allocs/op
BenchmarkReadFile/parallel-10                              50916             22778 ns/op             614 B/op          4 allocs/op
BenchmarkSendRequest/small-10                              39940             29297 ns/op            8217 B/op         86 allocs/op
BenchmarkSendRequest/medium-10                             39783             30068 ns/op           10109 B/op         90 allocs/op
BenchmarkSendRequest/large-10                              33134             34793 ns/op           40885 B/op         99 allocs/op
Benchmark_saveResponse/indent-10                           38046             28817 ns/op            1770 B/op          7 allocs/op
Benchmark_saveResponse/no-indent-10                        42140             26645 ns/op             328 B/op          4 allocs/op
```