package manager

import "time"

// result содержит результат обработки файла.
type result struct {
	Err          error         `doc:"Ошибка"`
	FileName     string        `doc:"Имя файла"`
	FileSize     uint64        `doc:"Размер файла"`
	RequestSize  int           `doc:"Размер JSON запроса"`
	ResponseSize int           `doc:"Размер JSON ответа"`
	Duration     time.Duration `doc:"Время обработки"`
	StatusCode   int           `doc:"HTTP статус код"`
}
