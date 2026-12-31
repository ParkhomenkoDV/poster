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
// Все возвращаемые из пакетов срезы указывают на память этих буферов и действительны до следующего обращения того же воркера.
type Buffers struct {
	Read   []byte
	Encode []byte
	Body   bytes.Buffer
	indent bytes.Buffer
}

// Write сохраняет тело ответа в файл fileName.
//
// Ошибкой считается сбой записи файлa.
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
