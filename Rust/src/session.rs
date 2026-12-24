use std::fs::OpenOptions;
use std::io::Write;
use std::path::Path;

use reqwest::Url;
use serde::de::IgnoredAny;
use tokio::io::AsyncReadExt;

/// Разбор адреса сервера выполняется один раз на прогон, а не на файл.
pub(crate) fn parse_url(raw: &str) -> Result<Url, String> {
    Url::parse(raw).map_err(|err| format!("некорректный --url {raw:?}: {err}"))
}

/// Читает файл запроса в переиспользуемый буфер воркера, возвращает (размер файла, содержимое).
///
/// Ёмкость буфера после `clear` сохраняется, поэтому в прогоне цикле воркера аллокаций нет.
pub(crate) async fn read_request<'a>(
    path: &Path,
    request_buf: &'a mut Vec<u8>,
) -> Result<(u64, &'a [u8]), String> {
    let mut file = tokio::fs::File::open(path)
        .await
        .map_err(|err| format!("oppening file: {err}"))?;

    request_buf.clear();
    file.read_to_end(request_buf)
        .await
        .map_err(|err| format!("reading file: {err}"))?;

    Ok((request_buf.len() as u64, request_buf.as_slice()))
}

/// Проверка структуры JSON без построения дерева значений.
pub(crate) fn is_valid_json(data: &[u8]) -> bool {
    serde_json::from_slice::<IgnoredAny>(data).is_ok()
}

/// Отправляет JSON как есть и возвращает код ответа и размер прочитанного тела.
///
/// Успешность статуса решает вызывающий код: ему же нужно записать `statusCode` в отчёт.
pub(crate) async fn send(
    client: &reqwest::Client,
    url: &Url,
    body: &[u8],
    response_buf: &mut Vec<u8>,
) -> Result<(u16, usize), String> {
    let request = client
        .post(url.clone())
        .header(reqwest::header::CONTENT_TYPE, "application/json")
        .header(reqwest::header::ACCEPT, "application/json")
        .body(body.to_vec());

    let mut response = match request.send().await {
        Ok(response) => response,
        Err(err) => return Err(format!("{err}")),
    };

    let status = response.status().as_u16();
    response_buf.clear();
    loop {
        match response.chunk().await {
            Ok(Some(chunk)) => response_buf.extend_from_slice(&chunk),
            Ok(None) => break,
            Err(err) => return Err(format!("reading response: {err}")),
        }
    }

    Ok((status, response_buf.len()))
}

/// Сохраняет ответ в `responses/<имя файла запроса>`.
///
/// Форматирование не считается ошибкой: если ответ не является JSON, он записывается как есть.
pub(crate) async fn save_response(
    dir: &Path,
    file_name: &str,
    response: &[u8],
    indent: bool,
) -> Result<(), String> {
    let path = dir.join(file_name);
    let payload = if indent {
        indent_json(response)
    } else {
        response.to_vec()
    };

    write_all(&path, &payload)
        .await
        .map_err(|err| format!("saving response {}: {err}", path.display()))
}

fn indent_json(response: &[u8]) -> Vec<u8> {
    match serde_json::from_slice::<serde_json::Value>(response) {
        Ok(value) => serde_json::to_vec_pretty(&value).unwrap_or_else(|_| response.to_vec()),
        Err(_) => response.to_vec(),
    }
}

/// Запись идёт в блокирующий пул: для однократного вывода в файл асинхронная работа
/// с диском дала бы только лишнюю перепарковку задачи.
async fn write_all(path: &Path, payload: &[u8]) -> Result<(), String> {
    let path = path.to_path_buf();
    let payload = payload.to_vec();
    let written = tokio::task::spawn_blocking(move || {
        let mut file = OpenOptions::new()
            .write(true)
            .create(true)
            .truncate(true)
            .open(&path)?;
        file.write_all(&payload)
    })
    .await;

    match written {
        Ok(Ok(())) => Ok(()),
        Ok(Err(err)) => Err(err.to_string()),
        // Отвал блокирующего пула — не ошибка файловой системы, её видно только из join-результата.
        Err(_) => Err("запись прервана остановкой блокирующего пула".to_string()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::path::PathBuf;

    fn temp_dir(tag: &str) -> PathBuf {
        let stamp = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .map(|elapsed| elapsed.as_nanos())
            .unwrap_or_default();
        let base =
            std::env::temp_dir().join(format!("poster-rs-{tag}-{}-{stamp}", std::process::id()));
        std::fs::create_dir_all(&base).expect("временная директория создаётся");
        base
    }

    fn client() -> reqwest::Client {
        reqwest::Client::builder()
            .timeout(std::time::Duration::from_secs(5))
            .build()
            .expect("клиент собирается")
    }

    #[tokio::test]
    async fn read_request_returns_content_and_size() {
        let dir = temp_dir("read");
        let path = dir.join("1.json");
        std::fs::write(&path, br#"{"test":true}"#).expect("фикстура записана");

        let mut buf = Vec::new();
        let (size, data) = read_request(&path, &mut buf).await.expect("чтение удалось");
        assert_eq!(size, 13);
        assert_eq!(data, br#"{"test":true}"#);
    }

    #[tokio::test]
    async fn read_request_of_empty_file_keeps_capacity() {
        let dir = temp_dir("read-empty");
        let path = dir.join("empty.json");
        std::fs::write(&path, b"").expect("фикстура записана");

        let mut buf = vec![0u8; 32];
        let (size, data) = read_request(&path, &mut buf).await.expect("чтение удалось");
        assert_eq!(size, 0);
        assert!(data.is_empty());
        assert!(
            buf.capacity() >= 32,
            "переиспользование не теряет выделение"
        );
    }

    #[tokio::test]
    async fn read_request_reports_missing_file() {
        let mut buf = Vec::new();
        let err = read_request(Path::new("/nonexistent-poster-file.json"), &mut buf)
            .await
            .expect_err("отсутствующий файл — ошибка");
        assert!(err.contains("oppening file"));
    }

    #[test]
    fn json_validation_matches_go() {
        assert!(is_valid_json(br#"{"a":1}"#));
        assert!(is_valid_json(b"[1,2,3]"));
        assert!(is_valid_json(b"null"));
        assert!(is_valid_json(b"1e3"));
        assert!(!is_valid_json(br#"{"a":}"#));
        assert!(!is_valid_json(b"not json"));
        assert!(!is_valid_json(b""));
    }

    #[test]
    fn indent_json_preserves_key_order_and_falls_back() {
        let indented = indent_json(br#"{"b":1,"a":[1,2]}"#);
        let text = String::from_utf8(indented).expect("UTF-8");
        let key_b = text.find("\"b\"").expect("ключ b на месте");
        let key_a = text.find("\"a\"").expect("ключ a на месте");
        assert!(key_b < key_a, "порядок ключей должен сохраняться: {text}");
        assert!(text.contains('\n'), "ответ отформатирован");

        assert_eq!(indent_json(b"not json"), b"not json".to_vec());
    }

    #[tokio::test]
    async fn save_response_writes_verbatim_pretty_and_fallback() {
        let dir = temp_dir("save");
        let raw = br#"{"key":"value"}"#;

        save_response(&dir, "raw.json", raw, false)
            .await
            .expect("запись без форматирования удалась");
        assert_eq!(std::fs::read(dir.join("raw.json")).unwrap(), raw);

        save_response(&dir, "pretty.json", raw, true)
            .await
            .expect("запись с форматированием удалась");
        let pretty = std::fs::read_to_string(dir.join("pretty.json")).expect("файл прочитан");
        assert!(pretty.contains("\"key\": \"value\""));

        save_response(&dir, "fallback.json", b"not json", true)
            .await
            .expect("не-JSON сохраняется как есть");
        assert_eq!(
            std::fs::read(dir.join("fallback.json")).unwrap(),
            b"not json".to_vec()
        );
    }

    #[tokio::test]
    async fn save_response_reports_missing_directory() {
        let err = save_response(
            &std::env::temp_dir().join("poster-rs-no-such-dir-918273"),
            "x.json",
            b"{}",
            false,
        )
        .await
        .expect_err("отсутствующая директория — ошибка");
        assert!(err.contains("saving response"));
    }

    #[tokio::test]
    async fn bad_status_is_returned_as_success_with_body_read() {
        let server = tiny_server(404, "not found").await;
        let mut buf = Vec::new();
        let (status, size) = send(&client(), &server.url, b"{}", &mut buf)
            .await
            .expect("транспорт отработал, статус решает вызывающий");
        assert_eq!(status, 404);
        assert_eq!(size, "not found".len());
        assert_eq!(buf, b"not found".to_vec());
        server.stop();
    }

    #[tokio::test]
    async fn success_returns_status_and_body_length() {
        let server = tiny_server(200, "{\"ok\":true}").await;
        let mut buf = Vec::new();
        let (status, size) = send(&client(), &server.url, b"{\"a\":1}", &mut buf)
            .await
            .expect("запрос удался");
        assert_eq!(status, 200);
        assert_eq!(size, "{\"ok\":true}".len());
        assert_eq!(buf, b"{\"ok\":true}".to_vec());
        server.stop();
    }

    #[tokio::test]
    async fn transport_error_on_closed_port() {
        let url = parse_url("http://127.0.0.1:1/execute").expect("адрес разобран");
        let mut buf = Vec::new();
        let err = send(&client(), &url, b"{}", &mut buf)
            .await
            .expect_err("отказ соединения — ошибка");
        assert!(!err.is_empty());
    }

    #[test]
    fn url_is_parsed_once_into_typed_value() {
        assert!(parse_url("not a url").is_err());
        assert!(parse_url("http://localhost:8080/execute").is_ok());
    }

    struct TestServer {
        url: Url,
        listener: std::net::TcpListener,
    }

    impl TestServer {
        fn stop(self) {
            drop(self.listener);
        }
    }

    /// Сервер на одно соединение: отвечает фиксированный статус и тело, порт освобождается в `stop`.
    async fn tiny_server(status: u16, body: &'static str) -> TestServer {
        let listener = std::net::TcpListener::bind("127.0.0.1:0").expect("порт свободен");
        let addr = listener.local_addr().expect("адрес известен");
        let url = parse_url(&format!("http://{addr}/execute")).expect("адрес разобран");
        let worker = listener.try_clone().expect("дескриптор дублируется");

        tokio::task::spawn_blocking(move || {
            if let Ok((mut stream, _)) = worker.accept() {
                use std::io::Read;
                let mut probe = [0u8; 4096];
                let _ = stream.read(&mut probe);
                let reply = format!(
                    "HTTP/1.1 {status} X\r\nContent-Type: application/json\r\n\
                         Content-Length: {}\r\nConnection: close\r\n\r\n{body}",
                    body.len()
                );
                let _ = stream.write_all(reply.as_bytes());
                let _ = stream.flush();
            }
        });

        TestServer { url, listener }
    }
}
