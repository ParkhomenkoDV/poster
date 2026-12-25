// Package proto кодирует и декодирует сохранённые ответы в protobuf wire format.
//
// Схема описана в response.proto; код здесь написан вручную, потому что на машине
// нет protoc. Байтовое представление совместимо с эталонным protobuf, поэтому файл,
// записанный poster с -format=pb, читается любым protobuf-декодером по схеме Response:
//
//	protoc --decode=poster.v1.Response response.proto < responses/1.pb
package proto

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// Номера полей сообщения Response из response.proto.
const (
	fieldStatus = 1
	fieldName   = 2
	fieldBody   = 3
)

// Типы проводки protobuf.
const (
	wireVarint  = 0
	wireFixed64 = 1
	wireBytes   = 2
	wireFixed32 = 5
)

var (
	ErrTruncated       = errors.New("proto: данные обрезаны")
	ErrInvalidTag      = errors.New("proto: недопустимый тег поля")
	ErrFieldOverflow   = errors.New("proto: значение поля не помещается в тип")
	ErrUnsupportedWire = errors.New("proto: неподдерживаемый тип проводки")
)

// Response — ответ сервера в виде, сохраняемом на диск.
type Response struct {
	Name   string `doc:"Имя файла запроса"`
	Body   []byte `doc:"Тело ответа"`
	Status int32  `doc:"HTTP статус-код"`
}

// Size возвращает число байт, которое займёт кодирование r.
func Size(r *Response) (n uint) {
	if r.Status != 0 {
		n += 1 + uvarintSize(uint64(int64(r.Status))) // int32 кодируется varint со знаком
	}
	if len(r.Name) > 0 {
		n += 1 + uvarintSize(uint64(len(r.Name))) + uint(len(r.Name))
	}
	if len(r.Body) > 0 {
		n += 1 + uvarintSize(uint64(len(r.Body))) + uint(len(r.Body))
	}
	return n
}

// MarshalAppend дописывает кодирование r в конец dst и возвращает расширенный буфер.
//
// Поля со значением по умолчанию (status == 0, пустые name и body) не записываются,
// как того требует proto3.
func MarshalAppend(dst []byte, r *Response) []byte {
	if r.Status != 0 {
		dst = append(dst, fieldStatus<<3|wireVarint)
		dst = binary.AppendUvarint(dst, uint64(int64(r.Status)))
	}
	if len(r.Name) > 0 {
		dst = appendBytesField(dst, fieldName, len(r.Name))
		dst = append(dst, r.Name...)
	}
	if len(r.Body) > 0 {
		dst = appendBytesField(dst, fieldBody, len(r.Body))
		dst = append(dst, r.Body...)
	}
	return dst
}

// Unmarshal разбирает кодирование Response в r, предварительно обнуляя её.
//
// Name и Body копируются в новые срезы, поэтому data после вызова можно переиспользовать.
func Unmarshal(data []byte, r *Response) error {
	r.Status = 0
	r.Name = ""
	r.Body = nil

	for len(data) > 0 {
		tag, n := binary.Uvarint(data)
		if n == 0 {
			return ErrTruncated
		}
		if n < 0 || tag>>3 > math.MaxUint32 || tag>>3 == 0 {
			return fmt.Errorf("%w: %d", ErrInvalidTag, tag)
		}
		num := uint32(tag >> 3)
		data = data[n:]

		switch tag & 0x7 {
		case wireVarint:
			value, n := binary.Uvarint(data)
			if n == 0 {
				return ErrTruncated
			}
			if n < 0 {
				return fmt.Errorf("%w: varint поля %d", ErrInvalidTag, num)
			}
			data = data[n:]
			if num == fieldStatus {
				signed := int64(value)
				if signed != int64(int32(signed)) {
					return fmt.Errorf("%w: status %d", ErrFieldOverflow, value)
				}
				r.Status = int32(signed)
			}
		case wireBytes:
			length, n := binary.Uvarint(data)
			if n == 0 {
				return ErrTruncated
			}
			if n < 0 || length > uint64(len(data[n:])) {
				return ErrTruncated
			}
			field := data[n : n+int(length)]
			data = data[n+int(length):]
			switch num {
			case fieldName:
				r.Name = string(field)
			case fieldBody:
				r.Body = bytes.Clone(field)
			}
		case wireFixed64:
			if len(data) < 8 {
				return ErrTruncated
			}
			data = data[8:]
		case wireFixed32:
			if len(data) < 4 {
				return ErrTruncated
			}
			data = data[4:]
		default:
			return fmt.Errorf("%w: %d поля %d", ErrUnsupportedWire, tag&0x7, num)
		}
	}

	return nil
}

// appendBytesField дописывает тег и длину поля с фиксированной/строковой проводкой.
func appendBytesField(dst []byte, num, length int) []byte {
	dst = append(dst, byte(num<<3|wireBytes)) // номера полей 2 и 3 дают однобайтовый тег
	return binary.AppendUvarint(dst, uint64(length))
}

// uvarintSize возвращает длину varint-кодирования v в байтах.
func uvarintSize(v uint64) (n uint) {
	n = 1
	for v >= 0x80 {
		v >>= 7
		n++
	}
	return n
}
