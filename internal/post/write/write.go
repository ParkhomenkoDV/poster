package write

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"poster/internal/config"
)

// Buffers — рабочий набор одного воркера: переиспользуется между файлами прогона.
//
// Все возвращаемые из пакетов срезы указывают на память этих буферов и действительны
// до следующего обращения того же воркера.
//
// Исключение — chunk: после передачи писателю (см. append, flush) блок воркеру больше
// не принадлежит, следующий берётся из пула стока.
type Buffers struct {
	chunk  *bytes.Buffer
	Read   []byte
	Encode []byte
	Body   bytes.Buffer
	indent bytes.Buffer
}

// Write пишет тело ответа fileName во все включённые режимы.
//
// Каталог ответов один для всех режимов и берётся из стока jsonl — вызывать его отдельно
// незачем.
//
// Ошибкой считается сбой записи файлового стока: modes == config.FormatNone — штатный
// режим, в нём прогон завершается без файлов на диске. Сбои всех включённых файловых
// стоков сообщаются вместе — успешно записанный ответ не теряется из-за упавшего соседа.
//
// Общий .jsonl ошибкой не оборачивает: он пишется отдельной горутиной, и её сбой
// возвращается вызывающему Post как ошибка всего прогона, а не одного файла.
func Write(
	cfg config.Config,
	fileName string,
	statusCode int,
	body []byte,
	buf *Buffers,
) error {
	fileBody := body
	if cfg.Indent {
		fileBody = indentBody(body, buf)
	}

	if err := os.WriteFile(filepath.Join(cfg.Res, fileName), fileBody, 0o644); err != nil {
		return err
	}

	return nil
}

// indentBody форматирует тело переиспользуемым буфером воркера. Не-JSON возвращается
// как есть; включён ли -indent, решает вызывающий — впустую он не считается.
func indentBody(body []byte, buf *Buffers) []byte {
	buf.indent.Reset()
	if err := json.Indent(&buf.indent, body, "", " "); err != nil {
		return body
	}

	return buf.indent.Bytes()
}
