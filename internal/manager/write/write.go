package write

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"poster/internal/config"
	"poster/internal/consts"
	"poster/internal/manager/grow"
	"poster/internal/proto"
)

const (
	// jsonlChunkSize — порог передачи блока единственному писателю: строки общего файла
	// копятся в блоке этого размера и уходят одним обращением к диску.
	jsonlChunkSize = 64 * consts.KB
)

// Buffers — рабочий набор одного воркера: переиспользуется между файлами прогона.
//
// Все возвращаемые из пакетов срезы указывают на память этих буферов и действительны
// до следующего обращения того же воркера.
//
// Исключение — chunk: после передачи писателю (см. append, flush) блок воркеру больше
// не принадлежит, следующий берётся из пула стока.
type Buffers struct {
	Read   []byte        // тело запроса с диска
	Body   bytes.Buffer  // тело ответа от сервера
	indent bytes.Buffer  // тело, отформатированное по -indent
	Encode []byte        // pb-конверт
	chunk  *bytes.Buffer // незакрытый блок общего .jsonl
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
	modes config.Format,
	indent bool,
	jsonl *Writer,
	fileName string,
	statusCode int,
	body []byte,
	buf *Buffers,
) error {
	var errs []error

	// Тело форматируется один раз на оба файловых режима: -json и -pb при -indent пишут
	// одни и те же байты. В jsonl форматирование не идёт — строка обязана остаться
	// одной, поэтому там используется исходное тело.
	if modes&(config.FormatJSON|config.FormatPB) != 0 {
		fileBody := body
		if indent {
			fileBody = indentBody(body, buf)
		}

		if modes&config.FormatJSON != 0 {
			if err := os.WriteFile(filepath.Join(jsonl.Dir, fileName), fileBody, 0o644); err != nil {
				errs = append(errs, err)
			}
		}
		if modes&config.FormatPB != 0 {
			if err := pb(jsonl.Dir, fileName, statusCode, fileBody, buf); err != nil {
				errs = append(errs, err)
			}
		}
	}

	if modes&config.FormatJSONL != 0 {
		jsonl.append(buf, fileName, statusCode, body)
	}

	return errors.Join(errs...)
}

// pb упаковывает ответ в protobuf-конверт и пишет его в dir вместо .json в .pb.
//
// Тело передаётся уже приведённым к виду файловых режимов.
func pb(dir, fileName string, statusCode int, body []byte, buf *Buffers) error {
	envelope := proto.Response{Status: int32(statusCode), Name: fileName, Body: body}

	size := uint64(proto.Size(&envelope))
	if uint64(cap(buf.Encode)) < size {
		buf.Encode = make([]byte, 0, grow.Up(uint64(cap(buf.Encode)), size, 2))
	}
	buf.Encode = proto.MarshalAppend(buf.Encode[:0], &envelope)

	name := strings.TrimSuffix(fileName, ".json") + ".pb"
	return os.WriteFile(filepath.Join(dir, name), buf.Encode, 0o644)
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
