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
|   │   ├── grow/
|   │   │   └── grow.go    # Управление размером буффера
|   │   ├── read/
|   │   │   └── read.go    # Чтение запроса
|   │   ├── send/
|   │   │   └── send.go    # Отправка запроса
|   │   ├── write/
|   │   │   └── write.go   # Запись ответа
│   │   └── post.go        # Конвеер для отправки запросов
│   ├── proto/
│   │   |── envelope.go    # Кодирование
│   │   └── response.proto # Protobuf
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
BenchmarkRun/1/1/json-10                     236           4673653 ns/op           0.88 MB/s       28698 B/op        125 allocs/op
BenchmarkRun/1/1/pb-10                       298           3971643 ns/op           1.03 MB/s       28237 B/op        124 allocs/op
BenchmarkRun/1/1/jsonl-10                    296           3990327 ns/op           1.03 MB/s       27211 B/op        118 allocs/op
BenchmarkRun/1/16/json-10                    298           3984373 ns/op           1.03 MB/s       28232 B/op        124 allocs/op
BenchmarkRun/1/16/pb-10                      296           3981308 ns/op           1.03 MB/s       28319 B/op        124 allocs/op
BenchmarkRun/1/16/jsonl-10                   296           3989739 ns/op           1.03 MB/s       27167 B/op        118 allocs/op
BenchmarkRun/1/32/json-10                    292           3993003 ns/op           1.03 MB/s       28125 B/op        124 allocs/op
BenchmarkRun/1/32/pb-10                      298           3989521 ns/op           1.03 MB/s       28125 B/op        124 allocs/op
BenchmarkRun/1/32/jsonl-10                   298           3970562 ns/op           1.03 MB/s       27262 B/op        118 allocs/op
BenchmarkRun/1/64/json-10                    296           3980058 ns/op           1.03 MB/s       28239 B/op        124 allocs/op
BenchmarkRun/1/64/pb-10                      297           3997893 ns/op           1.02 MB/s       28394 B/op        124 allocs/op
BenchmarkRun/1/64/jsonl-10                   296           4013495 ns/op           1.02 MB/s       27424 B/op        118 allocs/op
BenchmarkRun/1/128/json-10                   296           4002516 ns/op           1.02 MB/s       28478 B/op        125 allocs/op
BenchmarkRun/1/128/pb-10                     295           3996639 ns/op           1.02 MB/s       28195 B/op        125 allocs/op
BenchmarkRun/1/128/jsonl-10                  292           4015542 ns/op           1.02 MB/s       27152 B/op        119 allocs/op
BenchmarkRun/1000/1/json-10                    7         160824393 ns/op          25.47 MB/s    13131190 B/op      40970 allocs/op
BenchmarkRun/1000/1/pb-10                      7         161131464 ns/op          25.42 MB/s    13124043 B/op      41247 allocs/op
BenchmarkRun/1000/1/jsonl-10                  10         105973383 ns/op          38.65 MB/s    12966806 B/op      37432 allocs/op
BenchmarkRun/1000/16/json-10                  14         110002735 ns/op          37.24 MB/s    13252556 B/op      41684 allocs/op
BenchmarkRun/1000/16/pb-10                     9         113258491 ns/op          36.17 MB/s    13325585 B/op      41881 allocs/op
BenchmarkRun/1000/16/jsonl-10                 34          32405667 ns/op         126.40 MB/s    13009066 B/op      37803 allocs/op
BenchmarkRun/1000/32/json-10                  13         111685250 ns/op          36.67 MB/s    13348069 B/op      42104 allocs/op
BenchmarkRun/1000/32/pb-10                     9         117695861 ns/op          34.80 MB/s    13431420 B/op      42344 allocs/op
BenchmarkRun/1000/32/jsonl-10                 33          34482636 ns/op         118.78 MB/s    13252469 B/op      38414 allocs/op
BenchmarkRun/1000/64/json-10                  13         115401587 ns/op          35.49 MB/s    13736529 B/op      43149 allocs/op
BenchmarkRun/1000/64/pb-10                     9         115691426 ns/op          35.40 MB/s    13683148 B/op      43277 allocs/op
BenchmarkRun/1000/64/jsonl-10                 31          35841497 ns/op         114.28 MB/s    13546682 B/op      39427 allocs/op
BenchmarkRun/1000/128/json-10                 12         124308260 ns/op          32.95 MB/s    14018415 B/op      44584 allocs/op
BenchmarkRun/1000/128/pb-10                    9         122744764 ns/op          33.37 MB/s    14088335 B/op      44797 allocs/op
BenchmarkRun/1000/128/jsonl-10                30          39401582 ns/op         103.96 MB/s    13806364 B/op      40725 allocs/op
BenchmarkRun/10000/1/json-10                   1        1364915708 ns/op          30.01 MB/s    130840736 B/op    391444 allocs/op
BenchmarkRun/10000/1/pb-10                     1        1648189083 ns/op          24.85 MB/s    131821200 B/op    411759 allocs/op
BenchmarkRun/10000/1/jsonl-10                  1        1284828333 ns/op          31.88 MB/s    130185080 B/op    391704 allocs/op
BenchmarkRun/10000/16/json-10                  2         955801270 ns/op          42.85 MB/s    133542412 B/op    404889 allocs/op
BenchmarkRun/10000/16/pb-10                    1        1138529875 ns/op          35.98 MB/s    133080376 B/op    414505 allocs/op
BenchmarkRun/10000/16/jsonl-10                 3         362059139 ns/op         113.13 MB/s    130293778 B/op    380817 allocs/op
BenchmarkRun/10000/32/json-10                  2         958638521 ns/op          42.73 MB/s    133867864 B/op    406314 allocs/op
BenchmarkRun/10000/32/pb-10                    1        1153690791 ns/op          35.50 MB/s    134203816 B/op    416399 allocs/op
BenchmarkRun/10000/32/jsonl-10                 3         365086000 ns/op         112.19 MB/s    131828858 B/op    383204 allocs/op
BenchmarkRun/10000/64/json-10                  2         961079958 ns/op          42.62 MB/s    135928704 B/op    409086 allocs/op
BenchmarkRun/10000/64/pb-10                    1        1155643208 ns/op          35.44 MB/s    137111480 B/op    419388 allocs/op
BenchmarkRun/10000/64/jsonl-10                 3         361568014 ns/op         113.28 MB/s    134418386 B/op    387425 allocs/op
BenchmarkRun/10000/128/json-10                 2         965544250 ns/op          42.42 MB/s    135496788 B/op    409833 allocs/op
BenchmarkRun/10000/128/pb-10                   1        1158600333 ns/op          35.35 MB/s    136050936 B/op    420941 allocs/op
BenchmarkRun/10000/128/jsonl-10                3         364788542 ns/op         112.28 MB/s    132816040 B/op    386327 allocs/op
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
