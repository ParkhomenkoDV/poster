package manager

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
)

// sendRequest отправляет HTTP запро по адресу url и возвращает тело ответа и HTTP-статус.
func sendRequest(
	ctx context.Context,
	url string,
	client *http.Client,
	jsonData []byte,
	buf *bytes.Buffer,
) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(jsonData))
	if err != nil {
		return nil, 0, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	buf.Reset()
	if _, err := buf.ReadFrom(resp.Body); err != nil {
		return nil, resp.StatusCode, fmt.Errorf("чтение тела ответа: %w", err)
	}

	body := buf.Bytes()

	// Проверяем статус
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return body, resp.StatusCode, fmt.Errorf("HTTP status: %d", resp.StatusCode)
	}

	return body, resp.StatusCode, nil
}
