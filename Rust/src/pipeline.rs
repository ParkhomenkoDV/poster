use std::fmt;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::{Duration, Instant};

use reqwest::Url;
use tokio::sync::{mpsc, Mutex};
use tokio::task::JoinSet;
use tokio_util::sync::CancellationToken;

use crate::config::Config;
use crate::report::Report;
use crate::session;

pub(crate) const RESPONSES_DIR: &str = "responses";

/// Начальный размер переиспользуемых буферов воркера — как в версии на Go (32 КиБ).
const INITIAL_BUF: usize = 32 * 1024;

/// Что именно пошло не так на одном файле.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) enum Failure {
    Read(String),
    InvalidJson,
    Send(String),
    Http(u16),
    Save(String),
    Cancel,
}

impl Failure {
    fn label(&self) -> &'static str {
        match self {
            Self::Read(_) => "чтение",
            Self::InvalidJson => "невалидный JSON",
            Self::Send(_) => "отправка",
            Self::Http(_) => "HTTP-статус",
            Self::Save(_) => "сохранение",
            Self::Cancel => "отмена",
        }
    }
}

impl fmt::Display for Failure {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Read(reason) => f.write_str(reason),
            Self::InvalidJson => f.write_str("invalid JSON"),
            Self::Send(reason) => f.write_str(reason),
            Self::Http(status) => write!(f, "отправка: HTTP status: {status}"),
            Self::Save(reason) => f.write_str(reason),
            Self::Cancel => f.write_str("operation cancelled"),
        }
    }
}

/// Итог обработки одного файла; набор полей повторяет структуру `result` из версии на Go.
#[derive(Debug)]
pub(crate) struct Outcome {
    pub(crate) file_name: String,
    pub(crate) file_size: u64,
    pub(crate) request_size: usize,
    pub(crate) response_size: usize,
    pub(crate) duration_ms: u64,
    pub(crate) status_code: Option<u16>,
    pub(crate) error: Option<Failure>,
}

impl Outcome {
    fn empty(file_name: String) -> Self {
        Self {
            file_name,
            file_size: 0,
            request_size: 0,
            response_size: 0,
            duration_ms: 0,
            status_code: None,
            error: None,
        }
    }

    fn fail(mut self, failure: Failure, started_at: Instant) -> Self {
        self.error = Some(failure);
        self.duration_ms = millis(started_at);
        self
    }

    fn cancelled(path: &Path) -> Self {
        let mut outcome = Self::empty(file_name(path));
        outcome.error = Some(Failure::Cancel);
        outcome
    }

    pub(crate) fn is_success(&self) -> bool {
        self.error.is_none()
    }

    pub(crate) fn failure_label(&self) -> Option<&'static str> {
        self.error.as_ref().map(Failure::label)
    }
}

/// Постоянные параметры прогона, общие для всех воркеров.
struct Run {
    url: Url,
    responses_dir: PathBuf,
    indent: bool,
}

/// Каталог ответов лежит рядом с каталогом запросов: для `requests` это `./responses`.
pub(crate) fn responses_dir(req: &str) -> PathBuf {
    Path::new(req)
        .parent()
        .unwrap_or(Path::new("."))
        .join(RESPONSES_DIR)
}

/// Файлы запросов в том же порядке, что и `filepath.Glob("<req>/*.json")` в версии на Go.
pub(crate) fn list_requests(req: &str) -> Result<Vec<PathBuf>, String> {
    let entries = std::fs::read_dir(req).map_err(|err| format!("чтение директории {req}: {err}"))?;

    let mut found: Vec<PathBuf> = Vec::new();
    for entry in entries {
        let entry = entry.map_err(|err| format!("чтение директории {req}: {err}"))?;
        let path = entry.path();
        if is_json_request(&path) {
            found.push(path);
        }
    }
    found.sort();
    Ok(found)
}

fn is_json_request(path: &Path) -> bool {
    match path.file_name().and_then(|name| name.to_str()) {
        // Расширение обязано быть непустым: файл с именем `.json` запросом не считается.
        Some(name) => name.len() > ".json".len() && name.ends_with(".json"),
        None => false,
    }
}

fn file_name(path: &Path) -> String {
    path.file_name()
        .map(|name| name.to_string_lossy().into_owned())
        .unwrap_or_else(|| path.display().to_string())
}

fn millis(started_at: Instant) -> u64 {
    let elapsed = started_at.elapsed().as_secs_f64() * 1_000.0;
    if elapsed <= 0.0 {
        0
    } else {
        elapsed.round() as u64
    }
}

fn is_success_status(status: u16) -> bool {
    (200..300).contains(&status)
}

fn prepare(cfg: &Config) -> Result<(Url, reqwest::Client), String> {
    let url = session::parse_url(&cfg.url)?;
    let client = reqwest::Client::builder()
        .pool_max_idle_per_host(cfg.workers)
        .pool_idle_timeout(Duration::from_secs(90))
        .connect_timeout(Duration::from_secs(10))
        .timeout(Duration::from_secs(cfg.timeout_secs))
        .build()
        .map_err(|err| format!("создание HTTP-клиента: {err}"))?;
    Ok((url, client))
}

/// Прогоняет файлы пулом воркеров и собирает статистику.
///
/// Воркеров ровно `cfg.workers`, каждый обрабатывает файлы последовательно и потому держит не
/// больше одного соединения — как `MaxConnsPerHost` в версии на Go. Сигнал завершения останавливает
/// обработку, а неразобранные задачи попадают в результат как отменённые.
pub(crate) async fn run(
    cfg: &Config,
    files: Vec<PathBuf>,
    responses_dir: PathBuf,
    ctx: &CancellationToken,
) -> Report {
    let started_at = Instant::now();

    let (url, client) = match prepare(cfg) {
        Ok(prepared) => prepared,
        Err(reason) => {
            return Report {
                outcomes: Vec::new(),
                elapsed: started_at.elapsed(),
                notes: vec![reason],
            }
        }
    };

    // Очередь заполняется заранее и имеет размер списка файлов, поэтому отправитель не блокируется
    // и очередь гарантированно закрыта до того, как воркеры начнут из неё читать.
    let total = files.len();
    let (sender, receiver) = mpsc::channel::<PathBuf>(total.max(1));
    for file in files {
        if sender.send(file).await.is_err() {
            break;
        }
    }
    drop(sender);

    let run = Arc::new(Run {
        url,
        responses_dir,
        indent: cfg.indent,
    });
    let queue = Arc::new(Mutex::new(receiver));
    let outcomes = Arc::new(Mutex::new(Vec::<Outcome>::with_capacity(total)));

    let mut tasks = JoinSet::new();
    for _ in 0..cfg.workers {
        tasks.spawn(worker(
            Arc::clone(&queue),
            client.clone(),
            Arc::clone(&run),
            ctx.clone(),
            Arc::clone(&outcomes),
        ));
    }

    let mut notes: Vec<String> = Vec::new();
    while let Some(joined) = tasks.join_next().await {
        if let Err(err) = joined {
            notes.push(format!("воркер завершился аварийно: {err}"));
        }
    }
    if ctx.is_cancelled() {
        notes.push("прогон прерван сигналом завершения".to_string());
    }

    Report {
        outcomes: Arc::try_unwrap(outcomes)
            .expect("после завершения воркеров результат остаётся единственной сильной ссылкой")
            .into_inner(),
        elapsed: started_at.elapsed(),
        notes,
    }
}

async fn worker(
    queue: Arc<Mutex<mpsc::Receiver<PathBuf>>>,
    client: reqwest::Client,
    run: Arc<Run>,
    ctx: CancellationToken,
    outcomes: Arc<Mutex<Vec<Outcome>>>,
) {
    let mut request_buf = Vec::with_capacity(INITIAL_BUF);
    let mut response_buf = Vec::with_capacity(INITIAL_BUF);

    loop {
        // Блокировка снимается до обработки очереди-задач: `recv` на закрытом и пустом
        // приёмнике возвращает `None` немедленно, поэтому ожидающих воркеров не бывает.
        let next = {
            let mut guard = queue.lock().await;
            guard.recv().await
        };
        let Some(path) = next else { break };

        let outcome = if ctx.is_cancelled() {
            Outcome::cancelled(&path)
        } else {
            handle_file(
                &client,
                &run,
                &ctx,
                &path,
                &mut request_buf,
                &mut response_buf,
            )
            .await
        };
        outcomes.lock().await.push(outcome);
    }
}

async fn handle_file(
    client: &reqwest::Client,
    run: &Run,
    ctx: &CancellationToken,
    path: &Path,
    request_buf: &mut Vec<u8>,
    response_buf: &mut Vec<u8>,
) -> Outcome {
    let started_at = Instant::now();
    let mut outcome = Outcome::empty(file_name(path));

    let (file_size, body) = match session::read_request(path, request_buf).await {
        Ok(read) => read,
        Err(reason) => return outcome.fail(Failure::Read(reason), started_at),
    };
    outcome.file_size = file_size;
    outcome.request_size = body.len();

    if !session::is_valid_json(body) {
        return outcome.fail(Failure::InvalidJson, started_at);
    }

    // Отмена контекста прерывает запрос на месте, как это делал `ctx` в версии на Go.
    let request = session::send(client, &run.url, body, response_buf);
    let sent = tokio::select! {
        sent = request => sent,
        _ = ctx.cancelled() => return outcome.fail(Failure::Cancel, started_at),
    };

    let (status, response_size) = match sent {
        Ok(sent) => sent,
        Err(reason) => {
            return outcome.fail(Failure::Send(format!("отправка: {reason}")), started_at);
        }
    };
    outcome.status_code = Some(status);

    // Ответ ошибочного статуса не сохраняется — в версии на Go этот файл уходит в ошибки целиком.
    if !is_success_status(status) {
        return outcome.fail(Failure::Http(status), started_at);
    }
    outcome.response_size = response_size;

    // Результат сохраняется в отдельную переменную: иначе время жизни borrow из `outcome`
    // перекрывало бы ветку, которая этот `outcome` перемещает.
    let saved = session::save_response(
        &run.responses_dir,
        &outcome.file_name,
        response_buf,
        run.indent,
    )
    .await;
    if let Err(reason) = saved {
        return outcome.fail(Failure::Save(format!("сохранение ответа: {reason}")), started_at);
    }

    outcome.duration_ms = millis(started_at);
    outcome
}

#[cfg(test)]
#[path="pipeline_test.rs"]
mod tests;