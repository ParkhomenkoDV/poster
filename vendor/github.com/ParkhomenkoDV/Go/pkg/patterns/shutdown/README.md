# shutdown

Go-пакет для корректного (graceful) завершения программ: ловит сигналы
`SIGINT`/`SIGTERM`, даёт ограниченное время на завершение и выполняет
`Stop`-хуки последовательно или параллельно.

```go
shutdown.Graceful(ctx, opts...) error
```

Блокируется до получения сигнала или отмены `ctx`, затем запускает `Stop`-хуки
внутри контекста с дедлайном `WithTimeout`. Возвращает объединённую ошибку
(`errors.Join`) или `nil`.

## Установка

```bash
go get github.com/ParkhomenkoDV/Go/patterns/shutdown
```

## Быстрый старт

```go
package main

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"time"

	"github.com/ParkhomenkoDV/Go/patterns/shutdown"
)

func main() {
	db, err := sql.Open("postgres", "...")
	if err != nil {
		log.Fatal(err)
	}

	srv := &http.Server{Addr: ":8080"}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	err = shutdown.Graceful(context.Background(),
		shutdown.WithStops(
			func(ctx context.Context) error { return srv.Shutdown(ctx) },
			func(ctx context.Context) error { return db.Close() },
		),
		shutdown.WithTimeout(15*time.Second),
		shutdown.WithWorkers(2),
	)
	if err != nil {
		log.Printf("shutdown error: %v", err)
	}
}
```

## Как это работает

1. `Graceful` подписывается на сигналы (если список не пуст) и блокируется в
   `select` между `ctx.Done()` и каналом сигналов.
2. При срабатывании сигнала вызывается `WithOnSignal`-callback (если задан).
   При отмене `ctx` callback не вызывается.
3. Создаётся контекст для `Stop`-хуков:
   - значения родительского `ctx` сохраняются (`context.WithoutCancel`),
   - отмена родителя **не наследуется**,
   - дедлайн — `WithTimeout`.
4. Выполняются `Stop`-хуки:
   - `WithWorkers(1)` — **последовательно**, порядок сохраняется,
   - `WithWorkers(n>1)` — **параллельно**, порядок не гарантируется.
5. Возвращается `errors.Join(errs...)` или `nil`.

## Опции

| Опция | Назначение |
|-------|-----------|
| `WithSignals(sigs ...os.Signal)` | Заменяет набор сигналов. `WithSignals()` полностью отключает подписку — ждём только отмены `ctx`. По умолчанию `SIGINT`, `SIGTERM`. |
| `WithTimeout(d time.Duration)` | Таймаут выполнения `Stop`-хуков. `<= 0` → `ErrInvalidTimeout`. По умолчанию `10s`. |
| `WithStops(stops ...Stop)` | Добавляет хуки. Хук не должен быть `nil` — иначе ошибка валидации. |
| `WithLogger(l *slog.Logger)` | Логгер жизненного цикла. `nil` отключает логирование. По умолчанию `slog.Default()`. |
| `WithWorkers(n uint)` | Число одновременных хуков. `0` → `ErrInvalidWorkers`. По умолчанию `1`. |
| `WithOnSignal(fn func(os.Signal))` | Callback при получении сигнала. Вызывается до `Stop`-хуков, не вызывается при отмене `ctx`. |

## Поведение при таймауте

- **Последовательные хуки** (`workers=1`): как только `ctx` отменён, оставшиеся
  хуки **пропускаются**, в результат попадает `ctx.Err()`.
- **Параллельные хуки** (`workers>1`): при истечении таймаута `Graceful`
  возвращает **частичный результат** — ошибки уже завершившихся хуков плюс
  `ctx.Err()`. Незавершённые горутины продолжают работать, но их результат уже
  не читается. Это разумный компромисс: по таймауту «сдаёмся», но не блокируем
  вызывающего.

## Ошибки

```go
var (
	ErrInvalidTimeout = errors.New("timeout must be > 0")
	ErrInvalidWorkers = errors.New("workers must be >= 1")
)
```

`nil` в `Stop`-хуках возвращается как `fmt.Errorf("stop[%d] is nil", i)`.

## Контракт `Stop`

```go
type Stop func(context.Context) error
```

Контекст, переданный в хук:
- **содержит** все значения родительского `ctx` (`context.Value`),
- **не отменяется** при отмене родителя,
- **отменяется** по истечении `WithTimeout` (или если родительский `ctx` уже
  был с дедлайном раньше, но для хуков используется именно `WithTimeout`).

Это позволяет хукам использовать `ctx` для управления собственными
подзадачами (например, `srv.Shutdown(ctx)`) и одновременно не зависеть от
внешней отмены — она уже послужила сигналом к началу shutdown.

## Логирование

Все события пишутся через `slog`:

- `shutdown: waiting for signal or context cancellation`
- `shutdown: context cancelled`
- `shutdown: signal received`
- `shutdown: stop completed`
- `shutdown: stop failed`
- `shutdown: timeout exceeded, ...`
- `shutdown: finished successfully` / `shutdown: finished with error`

Атрибуты: `signals`, `timeout`, `workers`, `stops`, `index`, `duration`,
`err`, `skipped`, `completed`, `total`, `signal`.

## Потокобезопасность

`Graceful` можно вызывать из нескольких горутин одновременно. `signal.Notify`
использует внутренний рефкаунтинг Go, так что вложенные вызовы корректны.

## Ограничения

- **Windows**: `SIGTERM`/`SIGUSR1`/`SIGUSR2` не доставляются как сигналы;
  `os.Interrupt` работает. Для тестов сигналов есть `Skip` на Windows.
- **Параллельные хуки и таймаут**: при истечении таймаута горутины не
  принудительно завершаются — они должны сами реагировать на `ctx.Done()`.
- **Зависимости между хуками**: при `WithWorkers(n>1)` порядок не соблюдается;
  если хуки зависят друг от друга, используйте `WithWorkers(1)`.

## Тесты

```bash
go test ./...
go test -race ./...
go test -bench=. -benchmem ./...
```

## Лицензия

MIT