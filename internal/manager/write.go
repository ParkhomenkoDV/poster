package manager

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"poster/internal/config"
	"poster/internal/consts"
	"poster/internal/proto"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	// jsonlName — имя общего файла ответов в режиме config.FormatJSONL.
	jsonlName = "responses.jsonl"

	// jsonlBufSize — размер буфера общего файла ответов.
	jsonlBufSize = 64 * consts.KB

	// pbExt — расширение файла ответа в режиме config.FormatPB.
	pbExt = ".pb"

	// initialReadCap — стартовая ёмкость читательского буфера воркера: типовое тело
	// запроса помещается в неё без перераспределения на первом же файле.
	initialReadCap = 32 * consts.KB
)

// jsonlSink — общий файл ответов: одна строка JSON на ответ, пишется всеми воркерами.
type jsonlSink struct {
	dir string // каталог ответов: в него же пишутся .json и .pb — см. save

	mu   sync.Mutex // файл и буфер общие для всех воркеров
	file *os.File
	buf  *bufio.Writer
}

// buffers — рабочий набор одного воркера: переиспользуется между файлами прогона.
//
// Все возвращаемые из пакетов срезы указывают на память этих буферов и действительны
// до следующего обращения того же воркера.
type buffers struct {
	read   []byte       // тело запроса с диска
	body   bytes.Buffer // тело ответа от сервера
	indent bytes.Buffer // тело, отформатированное по -indent
	encode []byte       // pb-конверт
	line   bytes.Buffer // строка общего .jsonl
}

// save пишет тело ответа fileName во все включённые режимы modes.
//
// Каталог ответов один для всех режимов и берётся из стока jsonl — вызывать его отдельно
// незачем.
//
// Ошибкой считается только сбой записи: modes == config.FormatNone — штатный режим, в нём
// прогон завершается без файлов на диске. Сбои всех включённых стоков сообщаются
// вместе — успешно записанный ответ не теряется из-за упавшего соседа.
func save(
	modes config.Format,
	indent bool,
	jsonl *jsonlSink,
	fileName string,
	statusCode int,
	body []byte,
	buf *buffers,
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
			if err := os.WriteFile(filepath.Join(jsonl.dir, fileName), fileBody, 0o644); err != nil {
				errs = append(errs, err)
			}
		}
		if modes&config.FormatPB != 0 {
			if err := savePB(jsonl.dir, fileName, statusCode, fileBody, buf); err != nil {
				errs = append(errs, err)
			}
		}
	}

	if modes&config.FormatJSONL != 0 {
		if err := jsonl.append(buf, fileName, statusCode, body); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

// savePB упаковывает ответ в protobuf-конверт и пишет его в dir вместо .json в .pb.
//
// Тело передаётся уже приведённым к виду файловых режимов.
func savePB(dir, fileName string, statusCode int, body []byte, buf *buffers) error {
	envelope := proto.Response{Status: int32(statusCode), Name: fileName, Body: body}

	size := uint64(proto.Size(&envelope))
	if uint64(cap(buf.encode)) < size {
		buf.encode = make([]byte, 0, grow(uint64(cap(buf.encode)), size, 2))
	}
	buf.encode = proto.MarshalAppend(buf.encode[:0], &envelope)

	name := strings.TrimSuffix(fileName, ".json") + pbExt
	return os.WriteFile(filepath.Join(dir, name), buf.encode, 0o644)
}

// indentBody форматирует тело переиспользуемым буфером воркера. Не-JSON возвращается
// как есть; включён ли -indent, решает вызывающий — впустую он не считается.
func indentBody(body []byte, buf *buffers) []byte {
	buf.indent.Reset()
	if err := json.Indent(&buf.indent, body, "", " "); err != nil {
		return body
	}

	return buf.indent.Bytes()
}

// append дописывает один ответ строкой, при первом вызове создавая файл с перезаписью.
//
// -indent здесь не применяется: форматированное тело перестало бы быть одной строкой,
// поэтому оно уплотняется json.Compact.
func (s *jsonlSink) append(buf *buffers, fileName string, statusCode int, body []byte) error {
	appendJSONLine(&buf.line, fileName, statusCode, body)

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.file == nil {
		if err := s.open(); err != nil {
			return err
		}
	}

	if _, err := s.buf.Write(buf.line.Bytes()); err != nil {
		return fmt.Errorf("запись %s: %w", jsonlName, err)
	}

	return nil
}

// close выгружает буфер и закрывает файл. Возвращает nil, если файл не открывался.
func (s *jsonlSink) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.file == nil {
		return nil
	}

	err := s.buf.Flush()
	if closeErr := s.file.Close(); err == nil {
		err = closeErr
	}
	s.file = nil
	s.buf = nil

	if err != nil {
		return fmt.Errorf("закрытие %s: %w", jsonlName, err)
	}

	return nil
}

// open создаёт общий файл ответов; вызывается под мьютексом.
func (s *jsonlSink) open() error {
	file, err := os.OpenFile(filepath.Join(s.dir, jsonlName), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("открытие %s: %w", jsonlName, err)
	}

	s.file = file
	s.buf = bufio.NewWriterSize(file, jsonlBufSize)

	return nil
}

// appendJSONLine пишет ответ одной строкой вида {"name":...,"status":...,"body":...} —
// тот же набор полей, что и pb-конверта.
func appendJSONLine(dst *bytes.Buffer, fileName string, statusCode int, body []byte) {
	dst.Reset()
	dst.WriteString(`{"name":`)
	writeJSONString(dst, fileName)
	dst.WriteString(`,"status":`)
	dst.WriteString(strconv.FormatInt(int64(statusCode), 10))
	dst.WriteString(`,"body":`)

	// Тело уплотняется вместо копирования: если это не JSON, json.Compact откатывает
	// dst и возвращает ошибку — тогда тело пишется JSON-строкой.
	if err := json.Compact(dst, body); err != nil {
		writeJSONString(dst, string(body))
	}
	dst.WriteString("}\n")
}

const hexDigits = "0123456789abcdef"

// writeJSONString пишет строку значением JSON.
//
// strconv.Quote для этого не годится: байты вне UTF-8 он экранирует как \xff, а такой
// escape в JSON недопустим. Здесь UTF-8 сохраняется как есть, а невалидные байты
// переходят в \ufffd — так же, как это делает encoding/json.
func writeJSONString(dst *bytes.Buffer, s string) {
	dst.WriteByte('"')

	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)

		switch {
		case r == utf8.RuneError && size == 1:
			dst.WriteString(`\ufffd`)

		case r == '"':
			dst.WriteString(`\"`)

		case r == '\\':
			dst.WriteString(`\\`)

		case r == '\n':
			dst.WriteString(`\n`)

		case r == '\r':
			dst.WriteString(`\r`)

		case r == '\t':
			dst.WriteString(`\t`)

		case r < 0x20:
			dst.WriteString(`\u00`)
			dst.WriteByte(hexDigits[r>>4])
			dst.WriteByte(hexDigits[r&0xF])

		default:
			dst.WriteString(s[:size])
		}

		s = s[size:]
	}

	dst.WriteByte('"')
}
