package manager

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"poster/internal/proto"
	"strings"
)

// Write сохраняет ответ в файл.
func (m *Manager) Write(fileName string, statusCode int, body []byte, encodeBuf *[]byte) error {
	if m.Indent {
		var formatted bytes.Buffer
		if err := json.Indent(&formatted, body, "", "  "); err == nil {
			body = formatted.Bytes()
		}
		// Если форматирование не удалось (возможно, response не JSON), сохраняем как есть
	}

	if m.JSON {
		filePath := filepath.Join(m.Res, fileName)
		return os.WriteFile(filePath, body, 0644)
	}
	if m.PB {
		envelope := proto.Response{Status: int32(statusCode), Name: fileName, Body: body}
		buf := (*encodeBuf)[:0]
		if size := proto.Size(&envelope); uint(cap(buf)) < size {
			buf = make([]byte, 0, size)
		}
		buf = proto.MarshalAppend(buf, &envelope)
		*encodeBuf = buf
		body = buf
		fileName = strings.TrimSuffix(fileName, ".json") + ".pb"
		filePath := filepath.Join(m.Res, fileName)
		return os.WriteFile(filePath, body, 0644)
	}

	return nil
}
