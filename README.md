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
BenchmarkRun/1/json-10               223           4747768 ns/op           0.86 MB/s       28508 B/op        125 allocs/op
BenchmarkRun/1/pb-10                 302           3956495 ns/op           1.04 MB/s       28469 B/op        124 allocs/op
BenchmarkRun/1/jsonl-10              298           3960297 ns/op           1.03 MB/s       27328 B/op        118 allocs/op
BenchmarkRun/1000/json-10             21          86289435 ns/op          47.47 MB/s    13248572 B/op      41340 allocs/op
BenchmarkRun/1000/pb-10               13          87546984 ns/op          46.79 MB/s    13243226 B/op      41423 allocs/op
BenchmarkRun/1000/jsonl-10            27          40541833 ns/op         101.03 MB/s    13065775 B/op      37475 allocs/op
BenchmarkRun/10000/json-10             2         746931500 ns/op          54.84 MB/s    132038804 B/op    402528 allocs/op
BenchmarkRun/10000/pb-10               2         908463146 ns/op          45.09 MB/s    132374976 B/op    412551 allocs/op
BenchmarkRun/10000/jsonl-10            2         510957625 ns/op          80.16 MB/s    130531952 B/op    382499 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/client
cpu: Apple M4
BenchmarkNew-10         665762032                1.670 ns/op           0 B/op          0 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/config
cpu: Apple M4
BenchmarkParse-10                1645346               728.2 ns/op          1808 B/op         29 allocs/op
BenchmarkNormalize-10           125471088                9.581 ns/op           0 B/op          0 allocs/op
BenchmarkValidate-10            10664572               110.5 ns/op           144 B/op          1 allocs/op
BenchmarkGetFormat-10           620719353                1.925 ns/op           0 B/op          0 allocs/op
BenchmarkGetDirs-10                51967             22920 ns/op            8536 B/op        111 allocs/op
BenchmarkNew-10                    92838             12951 ns/op            4680 B/op         71 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/post
cpu: Apple M4
BenchmarkPost-10            4058            280996 ns/op          260883 B/op        970 allocs/op
BenchmarkWork-10           20479             58955 ns/op          69.48 MB/s       62744 B/op        126 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/post/grow
cpu: Apple M4
BenchmarkUp-10          681694884                1.661 ns/op           0 B/op          0 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/post/read
cpu: Apple M4
BenchmarkFile/reused-buffer/1KB-10        141153              7790 ns/op         131.45 MB/s         408 B/op          4 allocs/op
BenchmarkFile/reused-buffer/64KB-10       100418              9966 ns/op        6576.19 MB/s         408 B/op          4 allocs/op
BenchmarkFile/reused-buffer/1MB-10         39627             30294 ns/op        34612.94 MB/s        434 B/op          4 allocs/op
BenchmarkFile/reused-buffer/10MB-10         2692            408156 ns/op        25690.57 MB/s       4303 B/op          4 allocs/op
BenchmarkFile/os-read-file/1KB-10         145262              8150 ns/op         125.65 MB/s        1560 B/op          5 allocs/op
BenchmarkFile/os-read-file/64KB-10        101152             11867 ns/op        5522.74 MB/s       74136 B/op          5 allocs/op
BenchmarkFile/os-read-file/1MB-10          17516             68655 ns/op        15273.04 MB/s    1057179 B/op          5 allocs/op
BenchmarkFile/os-read-file/10MB-10          1696            662453 ns/op        15828.69 MB/s   10494372 B/op          5 allocs/op
BenchmarkFile/buffer-alloc/1KB-10         148917              8131 ns/op         125.93 MB/s        1944 B/op          6 allocs/op
BenchmarkFile/buffer-alloc/64KB-10        104078             11512 ns/op        5692.74 MB/s       66456 B/op          6 allocs/op
BenchmarkFile/buffer-alloc/1MB-10          17260             69708 ns/op        15042.33 MB/s    1049499 B/op          6 allocs/op
BenchmarkFile/buffer-alloc/10MB-10          1749            701832 ns/op        14940.55 MB/s   10486691 B/op          6 allocs/op
BenchmarkFile/parallel-10                  53085             22161 ns/op        47315.54 MB/s        612 B/op          4 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/post/send
cpu: Apple M4
BenchmarkRequest/small-10                  40524             28669 ns/op            8285 B/op         84 allocs/op
BenchmarkRequest/1KB-10                    42498             28336 ns/op            8307 B/op         84 allocs/op
BenchmarkRequest/10KB-10                   41845             28383 ns/op            8319 B/op         84 allocs/op
BenchmarkRequest/64KB-10                   41776             28637 ns/op            8353 B/op         84 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/post/write
cpu: Apple M4
BenchmarkWrite-10                  43732             27780 ns/op         147.44 MB/s         296 B/op          4 allocs/op
BenchmarkAppendJSONLine-10        128391              9432 ns/op         434.26 MB/s           3 B/op          1 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/proto
cpu: Apple M4
BenchmarkMarshalAppend/small-10                 181072468                6.707 ns/op           0 B/op          0 allocs/op
BenchmarkMarshalAppend/4KiB-10                  31475374                38.67 ns/op            0 B/op          0 allocs/op
BenchmarkMarshalAppend/64KiB-10                  1475395               931.2 ns/op             0 B/op          0 allocs/op
BenchmarkUnmarshal/small-10                     41928963                27.68 ns/op     1011.63 MB/s          24 B/op          2 allocs/op
BenchmarkUnmarshal/4KiB-10                       3871747               304.5 ns/op      13498.41 MB/s       4104 B/op          2 allocs/op
BenchmarkUnmarshal/64KiB-10                       388987              3043 ns/op        21538.70 MB/s      65544 B/op          2 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/server
cpu: Apple M4
BenchmarkEcho-10           41653             27838 ns/op           0.29 MB/s        8052 B/op         84 allocs/op
```
```
goos: darwin
goarch: arm64
pkg: poster/internal/utils
cpu: Apple M4
BenchmarkMakeFileInDir/1KB-10              44455             27329 ns/op            2344 B/op          6 allocs/op
BenchmarkMakeFileInDir/64KB-10             24878             50368 ns/op          131368 B/op          6 allocs/op
```
