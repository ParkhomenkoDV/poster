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
#[path = "session_test.rs"]
mod tests;