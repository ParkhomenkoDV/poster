# Poster

Массовая отправка HTTP-запросов (POST) с JSON-телами из файлов и сохранение ответов.

![](./assets/images/poster.jpg)

- Параллельная обработка файлов с помощью пула воркеров.
- Переиспользование HTTP-соединений (keep-alive).
- Буферизация чтения файлов для минимизации аллокаций.
- Прогресс-бар с отображением скорости и ETA.
- Гибкое логирование (JSON-формат, уровни, вывод в файл или stdout).
- Форматирование ответов (`-indent`) опционально.
- Сохранение ответов в json (`-json`) / protobuf-конверт (`-pb`)
- Graceful shutdown по сигналам SIGINT/SIGTERM.
- Полный набор тестов и бенчмарков.

## Requirements

- Go 1.25 или выше
- Сервер, принимающий POST-запросы с `Content-Type`: `application/json`

## Usage

1. Поднять сервер по адресу `URL`
2. Запустить Poster командой:
 
```bash
go run poster.go [-url <URL>] [-req <dir>] [-valid] [-indent] [-json] [-pb] [-jsonl] [-timeout N] [-workers N] [-log S]
```

Флаг        | Описание                                | По умолчанию
------------|-----------------------------------------|------------------------------
`url`       | URL сервера для отправки запросов       | `http://localhost:8080/execute`
`req`       | Директория с JSON-файлами запросов или один .json-файл | `./requests`
`valid`     | Проверка валидности JSON ответа         | `false`
`indent`    | Форматирование ответа                   | `false`
`json`      | Формат сохранения ответа в .json        | `false`
`pb`        | Формат сохранения ответа в .pb          | `false`
`jsonl`     | Формат сохранения ответа в .jsonl       | `false`
`timeout`   | Таймаут HTTP-запросов (секунды)         | `5`
`workers`   | Количество параллельных воркеров        | `runtime.NumCPU()`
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
BenchmarkReadFile/reused-buffer/1KB-10            152032              7592 ns/op         134.87 MB/s         408 B/op          4 allocs/op
BenchmarkReadFile/reused-buffer/64KB-10           122576              9504 ns/op        6895.48 MB/s         408 B/op          4 allocs/op
BenchmarkReadFile/reused-buffer/1MB-10             40846             29202 ns/op        35907.43 MB/s        433 B/op          4 allocs/op
BenchmarkReadFile/reused-buffer/10MB-10             2504            450281 ns/op        23287.14 MB/s       4595 B/op          4 allocs/op
BenchmarkReadFile/os-read-file/1KB-10             147192              8321 ns/op         123.06 MB/s        1560 B/op          5 allocs/op
BenchmarkReadFile/os-read-file/64KB-10             97288             12177 ns/op        5381.98 MB/s       74136 B/op          5 allocs/op
BenchmarkReadFile/os-read-file/1MB-10              15363             77912 ns/op        13458.38 MB/s    1057178 B/op          5 allocs/op
BenchmarkReadFile/os-read-file/10MB-10              1606            685533 ns/op        15295.79 MB/s   10494363 B/op          5 allocs/op
BenchmarkReadFile/buffer-alloc/1KB-10             148634              7964 ns/op         128.58 MB/s        1944 B/op          6 allocs/op
BenchmarkReadFile/buffer-alloc/64KB-10            101112             11804 ns/op        5551.87 MB/s       66456 B/op          6 allocs/op
BenchmarkReadFile/buffer-alloc/1MB-10              14641             80856 ns/op        12968.45 MB/s    1049498 B/op          6 allocs/op
BenchmarkReadFile/buffer-alloc/10MB-10              1477            683147 ns/op        15349.20 MB/s   10486686 B/op          6 allocs/op
BenchmarkReadFile/parallel-10                      52104             22847 ns/op        45895.87 MB/s        615 B/op          4 allocs/op
BenchmarkSendRequest/small-10                      37426             31362 ns/op           0.77 MB/s        9742 B/op         98 allocs/op
BenchmarkSendRequest/1KB-10                        36837             32574 ns/op          31.44 MB/s       13326 B/op        105 allocs/op
BenchmarkSendRequest/10KB-10                       26389             43585 ns/op         234.94 MB/s       61818 B/op        123 allocs/op
BenchmarkSendRequest/64KB-10                       12982             92181 ns/op         710.95 MB/s      308819 B/op        143 allocs/op
BenchmarkSaveResponse/json-10                      43119             29867 ns/op         274.28 MB/s         328 B/op          4 allocs/op
BenchmarkSaveResponse/json-indent-10               40130             30853 ns/op         265.52 MB/s       16829 B/op          5 allocs/op
BenchmarkSaveResponse/pb-10                        34790             33576 ns/op         243.98 MB/s         344 B/op          5 allocs/op
BenchmarkSaveResponse/pb-indent-10                 36807             33089 ns/op         247.58 MB/s       16842 B/op          6 allocs/op
BenchmarkWork/serial-10                            15852             77552 ns/op          52.82 MB/s       31969 B/op        126 allocs/op
BenchmarkWork/parallel-10                          50302             22810 ns/op         179.57 MB/s       30006 B/op        125 allocs/op
BenchmarkPost/100files-1worker-10                    144           8310016 ns/op          49.29 MB/s     3290215 B/op      12697 allocs/op
BenchmarkPost/100files-cpu-10                        297           4109869 ns/op          99.66 MB/s     3750602 B/op      12622 allocs/op
BenchmarkPost/1000files-cpu-10                        32          35501923 ns/op         115.37 MB/s    30967929 B/op     125356 allocs/op
```