# Poster

Массовая отправка HTTP-запросов (POST) с JSON-телами из файлов и сохранение ответов.

![](./assets/images/poster.jpg)

- Параллельная обработка файлов с помощью пула воркеров.
- Переиспользование HTTP-соединений (keep-alive).
- Буферизация чтения файлов для минимизации аллокаций.
- Прогресс-бар с отображением скорости и ETA.
- Гибкое логирование (JSON-формат, уровни, вывод в файл или stdout).
- Форматирование ответов (`-indent`) опционально.
- Graceful shutdown по сигналам SIGINT/SIGTERM.
- Полный набор тестов и бенчмарков.

## Requirements

- Go 1.25 или выше
- Сервер, принимающий POST-запросы с `Content-Type`: `application/json`

## Usage

1. Поднять сервер по адресу `URL`
2. Запустить Poster командой:
 
```bash
go run poster.go [-url <URL>] [-req <dir>] [-valid] [-indent] [-timeout N] [-workers N] [-log S]
```

Флаг        | Описание                                | По умолчанию
------------|-----------------------------------------|------------------------------
`url`       | URL сервера для отправки запросов       | `http://localhost:8080/execute`
`req`       | Директория с JSON-файлами запросов или один .json-файл | `./requests`
`valid`     | Проверка валидности JSON ответа         | `false`
`indent`    | Форматирование ответа                   | `false`
`timeout`   | Таймаут HTTP-запросов (секунды)         | `5`
`workers`   | Количество параллельных воркеров        | `runtime.NumCPU()`
`log`       | Уровень логирования (`""`, `debug`, `info`, `warn`, `error`) | `""` (не логировать)

3. Результат прогона находится в директории `responses`: ответ на каждую заявку сохраняется в `responses/<name>.json`

## Build

```bash
go build -o=poster poster.go
./poster
```

## Structure
```
poster/
├── internal/
│   ├── client/
│   │   └── client.go      # Клиент
│   ├── config/
│   │   └── config.go      # Конфигурация программы
│   ├── consts/
│   │   └── consts.go      # Константы
│   ├── post/
|   │   ├── read/
|   │   │   └── read.go    # Чтение запроса
|   │   ├── send/
|   │   │   └── send.go    # Отправка запроса
|   │   ├── write/
|   │   │   └── write.go   # Запись ответа
│   │   └── post.go        # Конвеер для отправки запросов
│   ├── server/
│   │   └── server.go      # Тест-сервер
│   ├── utils/
│   │   └── utils.go       # Инструменты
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
            responses/*.json
            responses/*.pb
            responses/responses.jsonl
```
Каждый воркер читает файл, отправляет запрос, сохраняет ответ. Используется общий пул соединений HTTP.

## Benchmarks

```
goos: darwin
goarch: arm64
pkg: poster
cpu: Apple M4
BenchmarkRun/json:1/workers1-10                      231           4708235 ns/op           0.87 MB/s       28718 B/op        125 allocs/op
BenchmarkRun/json:1/workers16-10                     290           4021033 ns/op           1.02 MB/s       28614 B/op        125 allocs/op
BenchmarkRun/json:1/workers32-10                     300           3960050 ns/op           1.03 MB/s       28361 B/op        124 allocs/op
BenchmarkRun/json:1/workers64-10                     294           3981501 ns/op           1.03 MB/s       28385 B/op        124 allocs/op
BenchmarkRun/json:1/workers128-10                    300           3942568 ns/op           1.04 MB/s       28382 B/op        125 allocs/op
BenchmarkRun/json:1000/workers1-10                     8         160721912 ns/op          25.49 MB/s    13139785 B/op      41021 allocs/op
BenchmarkRun/json:1000/workers16-10                   10         110936575 ns/op          36.92 MB/s    13224602 B/op      41801 allocs/op
BenchmarkRun/json:1000/workers32-10                    9         115278796 ns/op          35.53 MB/s    13436329 B/op      42369 allocs/op
BenchmarkRun/json:1000/workers64-10                   10         112059633 ns/op          36.55 MB/s    13783484 B/op      43310 allocs/op
BenchmarkRun/json:1000/workers128-10                   9         115535412 ns/op          35.45 MB/s    14230781 B/op      44837 allocs/op
BenchmarkRun/json:10000/workers1-10                    1        1382472833 ns/op          29.63 MB/s    130924112 B/op    393482 allocs/op
BenchmarkRun/json:10000/workers16-10                   1        1114942791 ns/op          36.74 MB/s    133930056 B/op    414983 allocs/op
BenchmarkRun/json:10000/workers32-10                   1        1109329500 ns/op          36.92 MB/s    134121528 B/op    416252 allocs/op
BenchmarkRun/json:10000/workers64-10                   1        1136301792 ns/op          36.05 MB/s    135965888 B/op    418497 allocs/op
BenchmarkRun/json:10000/workers128-10                  1        1143521417 ns/op          35.82 MB/s    135904112 B/op    419377 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/client
cpu: Apple M4
BenchmarkNew-10         724837562                1.610 ns/op           0 B/op          0 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/config
cpu: Apple M4
BenchmarkParse-10                2715340               438.2 ns/op          1160 B/op         20 allocs/op
BenchmarkNormalize-10           124177218                9.641 ns/op           0 B/op          0 allocs/op
BenchmarkValidate-10            11565549               103.5 ns/op           144 B/op          1 allocs/op
BenchmarkGetDirs-10                53127             22990 ns/op            8536 B/op        111 allocs/op
BenchmarkNew-10                    96104             12446 ns/op            4008 B/op         62 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/post
cpu: Apple M4
BenchmarkPost-10            2623            454183 ns/op          262673 B/op       1008 allocs/op
BenchmarkWork-10           14833             81599 ns/op          50.20 MB/s       63059 B/op        130 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/post/read
cpu: Apple M4
BenchmarkFile/reused-buffer/1KB-10        150478              7815 ns/op         131.03 MB/s         408 B/op          4 allocs/op
BenchmarkFile/reused-buffer/64KB-10       120507              9747 ns/op        6723.76 MB/s         408 B/op          4 allocs/op
BenchmarkFile/reused-buffer/1MB-10         39714             30517 ns/op        34359.93 MB/s        434 B/op          4 allocs/op
BenchmarkFile/reused-buffer/10MB-10         2672            411380 ns/op        25489.22 MB/s       4332 B/op          4 allocs/op
BenchmarkFile/os-read-file/1KB-10         144631              8187 ns/op         125.08 MB/s        1560 B/op          5 allocs/op
BenchmarkFile/os-read-file/64KB-10        102098             11666 ns/op        5617.78 MB/s       74136 B/op          5 allocs/op
BenchmarkFile/os-read-file/1MB-10          16586             71612 ns/op        14642.47 MB/s    1057178 B/op          5 allocs/op
BenchmarkFile/os-read-file/10MB-10          1609            669364 ns/op        15665.27 MB/s   10494369 B/op          5 allocs/op
BenchmarkFile/buffer-alloc/1KB-10         149808              7817 ns/op         131.00 MB/s        1944 B/op          6 allocs/op
BenchmarkFile/buffer-alloc/64KB-10        105141             11331 ns/op        5783.56 MB/s       66456 B/op          6 allocs/op
BenchmarkFile/buffer-alloc/1MB-10          17972             67078 ns/op        15632.15 MB/s    1049498 B/op          6 allocs/op
BenchmarkFile/buffer-alloc/10MB-10          1726            667079 ns/op        15718.91 MB/s   10486692 B/op          6 allocs/op
BenchmarkFile/parallel-10                  53294             21427 ns/op        48936.49 MB/s        610 B/op          4 allocs/op
BenchmarkUp-10                          714562887                1.650 ns/op           0 B/op          0 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/post/send
cpu: Apple M4
BenchmarkRequest/small-10                  41703             28267 ns/op            8291 B/op         84 allocs/op
BenchmarkRequest/1KB-10                    42375             27984 ns/op            8334 B/op         84 allocs/op
BenchmarkRequest/10KB-10                   41086             28363 ns/op            8349 B/op         84 allocs/op
BenchmarkRequest/64KB-10                   42595             28088 ns/op            8376 B/op         84 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/post/write
cpu: Apple M4
BenchmarkWrite-10          46182             26402 ns/op         155.14 MB/s         296 B/op          4 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/server
cpu: Apple M4
BenchmarkEcho-10           41186             28295 ns/op           0.28 MB/s        8044 B/op         84 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/utils
cpu: Apple M4
BenchmarkMakeFileInDir/1KB-10              44532             26954 ns/op            2360 B/op          6 allocs/op
BenchmarkMakeFileInDir/64KB-10             20502             51817 ns/op          131384 B/op          6 allocs/op
```
