package manager

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"poster/internal/config"
	"poster/internal/consts"
	"poster/internal/proto"
)

const (
	// jsonlName — имя общего файла ответов в режиме config.FormatJSONL.
	jsonlName = "responses.jsonl"

	// jsonlChunkSize — порог передачи блока единственному писателю: строки общего файла
	// копятся в блоке этого размера и уходят одним обращением к диску.
	jsonlChunkSize = 64 * consts.KB

	// pbExt — расширение файла ответа в режиме config.FormatPB.
	pbExt = ".pb"

	// initialReadCap — стартовая ёмкость читательского буфера воркера: типовое тело
	// запроса помещается в неё без перераспределения на первом же файле.
	initialReadCap = 32 * consts.KB
)

// jsonlSink — общий файл ответов: одна строка JSON на ответ, пишут все воркеры.
//
// Пишет единственная горутина, запущенная start: воркеры собирают строки в блоки
// и отдают владение блоком писателю через канал. Мьютекса нет — разделённых буферов тоже
// нет, а списки записи не удерживают воркеров.
//
// Порядок строк в файле — порядок готовности блоков, он же порядок готовности файлов.
type jsonlSink struct {
	dir string // каталог ответов: в него же пишутся .json и .pb — см. save

	chunks chan *bytes.Buffer // блоки, отданные писателю
	free   chan *bytes.Buffer // освободившиеся блоки
	done   chan struct{}      // писатель закрывает его после закрытия файла
	err    error              // первая ошибка писателя; значима после закрытия done
	closed bool               // ставит только close(); после start каналы не меняются
}

// buffers — рабочий набор одного воркера: переиспользуется между файлами прогона.
//
// Все возвращаемые из пакетов срезы указывают на память этих буферов и действительны
// до следующего обращения того же воркера.
//
// Исключение — chunk: после передачи писателю (см. append, flush) блок воркеру больше
// не принадлежит, следующий берётся из пула стока.
type buffers struct {
	read   []byte        // тело запроса с диска
	body   bytes.Buffer  // тело ответа от сервера
	indent bytes.Buffer  // тело, отформатированное по -indent
	encode []byte        // pb-конверт
	chunk  *bytes.Buffer // незакрытый блок общего .jsonl
}

// save пишет тело ответа fileName во все включённые режимы.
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
		jsonl.append(buf, fileName, statusCode, body)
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

// start запускает единственного писателя общего файла; вызывать один раз до воркеров
// только когда режим config.FormatJSONL включён.
//
// Глубина очереди блоков — queueDepth на воркера: воркер, не дождавшийся писателя,
// просто продолжает дописывать свой блок.
func (s *jsonlSink) start(workers uint64) {
	s.chunks = make(chan *bytes.Buffer, workers*queueDepth)
	s.free = make(chan *bytes.Buffer, 2*workers+1)
	s.done = make(chan struct{})

	go s.write()
}

// write принимает блоки и пишет их в файл, создавая его при первом непустом блоке —
// прогон без ответов оставляет каталог чистым.
//
// После первого сбоя блоки только принимаются и возвращаются в пул: воркеры не должны
// зависать на канале из-за севшего диска. Сбой сообщается вызывающему через close.
func (s *jsonlSink) write() {
	defer close(s.done)

	var file *os.File

	for chunk := range s.chunks {
		if file == nil && s.err == nil && chunk.Len() > 0 {
			opened, err := os.OpenFile(
				filepath.Join(s.dir, jsonlName),
				os.O_CREATE|os.O_TRUNC|os.O_WRONLY,
				0o644,
			)
			if err != nil {
				s.err = fmt.Errorf("открытие %s: %w", jsonlName, err)
			}
			file = opened
		}

		if file != nil {
			if _, writeErr := file.Write(chunk.Bytes()); writeErr != nil {
				if s.err == nil {
					s.err = fmt.Errorf("запись %s: %w", jsonlName, writeErr)
				}
				if closeErr := file.Close(); closeErr != nil && s.err == nil {
					s.err = fmt.Errorf("закрытие %s: %w", jsonlName, closeErr)
				}

				file = nil
			}
		}

		// Блок возвращается только после того, как его байты переданы в файл.
		s.recycle(chunk)
	}

	if file == nil {
		return
	}

	if closeErr := file.Close(); closeErr != nil && s.err == nil {
		s.err = fmt.Errorf("закрытие %s: %w", jsonlName, closeErr)
	}
}

// append дописывает один ответ строкой в текущий блок воркера, отдавая полный блок
// писателю. Файл при этом создаёт писатель, а не воркер.
//
// -indent здесь не применяется: форматированное тело перестало бы быть одной строкой,
// поэтому оно уплотняется json.Compact.
//
// Ошибки нет: сбой записи принадлежит писателю и возвращается им же из close.
func (s *jsonlSink) append(buf *buffers, fileName string, statusCode int, body []byte) {
	if buf.chunk == nil {
		buf.chunk = s.take(jsonlChunkSize)
	}

	appendJSONLine(buf.chunk, fileName, statusCode, body)

	if buf.chunk.Len() >= jsonlChunkSize {
		s.flush(buf)
	}
}

// flush отдаёт писателю недописанный блок воркера. Вызывается при выходе воркера — до
// того как закрыт канал блоков; повторный вызов безопасен.
func (s *jsonlSink) flush(buf *buffers) {
	if s.chunks == nil || buf.chunk == nil || buf.chunk.Len() == 0 {
		return
	}

	s.chunks <- buf.chunk
	buf.chunk = nil
}

// take берёт блок ёмкостью не меньше want: сначала из пула, иначе — новый.
func (s *jsonlSink) take(want int) *bytes.Buffer {
	want = max(want, jsonlChunkSize)

	select {
	case chunk := <-s.free:
		if cap(chunk.Bytes()) >= want {
			return chunk
		}
	default:
	}

	return bytes.NewBuffer(make([]byte, 0, want))
}

// recycle возвращает блок в пул. Переполненный пул — не повод тормозить писателя:
// лишний блок просто не переживает прогон.
func (s *jsonlSink) recycle(chunk *bytes.Buffer) {
	chunk.Reset()

	select {
	case s.free <- chunk:
	default:
	}
}

// close закрывает очередь блоков, ждёт писателя и возвращает первую ошибку записи.
// Возвращает nil, если файл не создавался. Повторный вызов безопасен.
func (s *jsonlSink) close() error {
	if s.chunks == nil || s.closed {
		return nil
	}

	s.closed = true

	close(s.chunks)

	<-s.done

	return s.err
}

// appendJSONLine дописывает в dst одну строку вида {"name":...,"status":...,"body":...} —
// тот же набор полей, что и у pb-конверта. dst — накопитель: предыдущее содержимое
// сохраняется, обнуляет его владелец блока (см. recycle).
func appendJSONLine(dst *bytes.Buffer, fileName string, statusCode int, body []byte) {
	dst.WriteString(`{"name":`)
	writeJSONString(dst, fileName)
	dst.WriteString(`,"status":`)
	dst.WriteString(strconv.FormatInt(int64(statusCode), 10))
	dst.WriteString(`,"body":`)

	// Тело уплотняется прямо в dst: если это не JSON, json.Compact откатывает dst к
	// длине перед вызовом и возвращает ошибку — тогда тело пишется JSON-строкой, и
	// начатая строка не теряет уже записанные поля.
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
