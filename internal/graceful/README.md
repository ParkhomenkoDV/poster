# graceful

Пакет `graceful` предоставляет отмену контекста по сигналам ОС для
graceful shutdown долгоживущих процессов.

## Установка

```bash
go get your/module/path/graceful
```

## Использование

```go
package main

import (
    "context"
    "log/slog"
    "time"

    "your/module/path/graceful"
)

func main() {
    ctx, cancel := context.WithCancel(context.Background())
    defer cancel()

    // Запускаем воркеры, которые слушают ctx.Done().
    go worker(ctx)

    // Блокируемся, пока не придёт SIGINT/SIGTERM или ctx не отменится.
    sig := graceful.Shutdown(ctx, cancel,
        graceful.WithLogger(slog.Default()),
    )
    if sig != nil {
        slog.Info("shutdown by signal", "signal", sig.String())
    } else {
        slog.Info("shutdown by context")
    }

    // Даём воркерам время завершиться (или используйте sync.WaitGroup).
    time.Sleep(time.Second)
}
```

## API

### `Shutdown`

```go
func Shutdown(ctx context.Context, cancel context.CancelFunc, opts ...Option) os.Signal
```

Подписывается на сигналы ОС и вызывает `cancel`, когда сигнал получен.
Блокируется, пока не придёт сигнал или `ctx` не будет отменён.

Возвращает:

- `os.Signal` — сигнал, инициировавший shutdown;
- `nil` — если `ctx` был отменён первым (или `cancel == nil`).

**Требования к аргументам:**

- `cancel` должен быть `CancelFunc` от `ctx` (или идемпотентной функцией).
  Если `cancel` не связан с `ctx`, `Shutdown` не увидит `ctx.Done()` и
  будет блокироваться до прихода сигнала.
- `cancel == nil` → немедленный возврат `nil`.
- `ctx == nil` → используется `context.Background()`; в этом случае
  `Shutdown` завершится только по сигналу.

**Повторные вызовы:** безопасны. Каждый вызов устанавливает свою подписку
на сигналы и снимает её при возврате. `signal.Notify` доставляет сигнал
во все подписанные каналы, поэтому параллельные вызовы `Shutdown` с
разными `ctx`/`cancel` получат сигнал одновременно.

### `Option`

```go
type Option func(*config)
```

### `WithSignals`

```go
func WithSignals(sigs ...os.Signal) Option
```

Переопределяет набор сигналов. Пустой список игнорируется — остаются
сигналы по умолчанию (`SIGINT`, `SIGTERM`).

Слайс копируется, поэтому мутация переданного слайса после вызова
`WithSignals` не влияет на конфигурацию.

### `WithLogger`

```go
func WithLogger(l *slog.Logger) Option
```

Переопределяет логгер. Передача `nil` отключает логирование.

Логгер захватывается в момент вызова `Shutdown`; последующий
`slog.SetDefault(...)` на уже запущенный `Shutdown` не влияет.

### `DefaultSignals`

```go
var DefaultSignals = [...]os.Signal{syscall.SIGINT, syscall.SIGTERM}
```

Сигналы по умолчанию. Массив; `Shutdown` копирует его содержимое при
каждом вызове, поэтому мутация `DefaultSignals` извне не влияет на уже
запущенные `Shutdown`, но повлияет на последующие.

## Поведение при ошибках

| Ситуация | Поведение |
|---|---|
| `cancel == nil` | Немедленный возврат `nil` |
| `ctx == nil` | Используется `context.Background()`; выход только по сигналу |
| `WithSignals()` без аргументов | Игнорируется, остаются сигналы по умолчанию |
| `WithLogger(nil)` | Логирование отключено |

## Ограничения

- Нет встроенного таймаута ожидания завершения работы. Если он нужен —
  используйте `sync.WaitGroup` или отдельный канал завершения в
  вызывающем коде.
- Нет обработки «повторного сигнала как немедленного выхода». Если
  пользователь дважды нажмёт Ctrl+C, второй сигнал может быть отброшен
  (буфер канала = 1).
- Связь `cancel` ↔ `ctx` не проверяется в рантайме — это ответственность
  вызывающего.