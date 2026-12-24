/// Замеры обхода директории запросов и сквозного прогона пулом воркеров.
///
/// Подключается как модуль из `benches/poster_bench.rs`, поэтому видит `pub(crate)`-функции порта.
use std::io::{Read, Write};
use std::net::{SocketAddr, TcpListener, TcpStream};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Arc;
use std::thread;
use std::time::Duration;

use criterion::{BenchmarkId, Criterion, Throughput};
use tokio_util::sync::CancellationToken;

use crate::config::Config;
use crate::pipeline::{list_requests, responses_dir, run};
use crate::session::parse_url;

/// Файлов в end-to-end прогоне: 200x4 КиБ достаточно, чтобы итерация укладывалась в десятки
/// миллисекунд, но стоимость очереди и пула воркеров была видна.
const PIPELINE_FILES: usize = 200;

/// Ответ сервера end-to-end прогона.
const STUB_BODY: &[u8] = br#"{"status":"ok","message":"benchmark"}"#;

/// Обход директории с `*.json` — единственная файловая операция, повторяемая на весь прогон один раз.
pub fn bench_list(c: &mut Criterion) {
    let fixture = TempDir::new("list");
    let mut dirs: Vec<(usize, PathBuf)> = Vec::new();
    for total in [200usize, 2000] {
        let dir = fixture.path().join(total.to_string());
        std::fs::create_dir_all(&dir).expect("директория запросов создана");
        for index in 0..total {
            std::fs::write(dir.join(format!("r{index:05}.json")), b"{}")
                .expect("файл запроса записан");
        }
        dirs.push((total, dir));
    }

    let mut group = c.benchmark_group("list_requests");
    for (total, dir) in &dirs {
        group.throughput(Throughput::Elements(*total as u64));
        group.bench_function(BenchmarkId::from_parameter(total), |b| {
            b.iter(|| {
                list_requests(&dir.to_string_lossy())
                    .expect("директория читается")
                    .len()
            });
        });
    }
    group.finish();
}

/// Полный прогон против локальной заглушки: очередь задач, пул воркеров, отправка и запись ответов.
pub fn bench_run(c: &mut Criterion) {
    let server = StubServer::start(200, STUB_BODY);
    let url = server.url().to_string();
    let fixture = TempDir::new("pipeline");

    let req_dir = fixture.path().join("requests");
    std::fs::create_dir_all(&req_dir).expect("директория запросов создана");
    for index in 0..PIPELINE_FILES {
        std::fs::write(
            req_dir.join(format!("r{index:05}.json")),
            json_object(4 << 10),
        )
        .expect("файл запроса записан");
    }
    let responses = responses_dir(&req_dir.to_string_lossy());
    std::fs::create_dir_all(&responses).expect("директория ответов создана");
    let files = list_requests(&req_dir.to_string_lossy()).expect("файлы запросов найдены");

    let mut group = c.benchmark_group("pipeline_run");
    // Один прогон — это все файлы пулом из `--workers` воркеров; итерация дорога, выборку берём малую.
    group.sample_size(10);
    group.warm_up_time(Duration::from_millis(200));
    group.measurement_time(Duration::from_secs(3));
    group.throughput(Throughput::Elements(PIPELINE_FILES as u64));
    for workers in [1usize, 4, 8] {
        let cfg = Config {
            url: url.clone(),
            req: req_dir.display().to_string(),
            indent: false,
            timeout_secs: 10,
            workers,
        };
        let rt = multi_thread_runtime(workers);
        group.bench_with_input(BenchmarkId::from_parameter(workers), &cfg, |b, cfg| {
            b.iter(|| {
                let ctx = CancellationToken::new();
                let report = rt.block_on(run(cfg, files.clone(), responses.clone(), &ctx));
                (report.outcomes.len(), report.exit_code())
            });
        });
    }
    group.finish();
}

fn multi_thread_runtime(workers: usize) -> tokio::runtime::Runtime {
    tokio::runtime::Builder::new_multi_thread()
        .worker_threads(workers)
        .enable_all()
        .build()
        .expect("многопоточный рантайм поднят")
}

fn json_object(size: usize) -> Vec<u8> {
    format!(r#"{{"id":12345,"data":"{}"}}"#, "a".repeat(size)).into_bytes()
}

struct TempDir(PathBuf);

impl TempDir {
    fn new(tag: &str) -> Self {
        let stamp = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .map(|elapsed| elapsed.as_nanos())
            .unwrap_or_default();
        let base = std::env::temp_dir().join(format!(
            "poster-rs-bench-{tag}-{}-{stamp}",
            std::process::id()
        ));
        std::fs::create_dir_all(&base).expect("временная директория создана");
        Self(base)
    }

    fn path(&self) -> &Path {
        &self.0
    }
}

impl Drop for TempDir {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}

struct StubServer {
    addr: SocketAddr,
    stop: Arc<AtomicBool>,
}

impl StubServer {
    /// Сервер на свободном порту: keep-alive без ограничения на число соединений, тело запроса
    /// вычитывается по `Content-Length`, ответ фиксированный.
    fn start(status: u16, body: &'static [u8]) -> Self {
        let listener = TcpListener::bind("127.0.0.1:0").expect("порт для заглушки свободен");
        let addr = listener.local_addr().expect("адрес заглушки известен");
        listener
            .set_nonblocking(true)
            .expect("accept переведён в неблокирующий режим");

        let stop = Arc::new(AtomicBool::new(false));
        let accept_stop = Arc::clone(&stop);
        thread::spawn(move || {
            while !accept_stop.load(Ordering::Relaxed) {
                match listener.accept() {
                    Ok((stream, _)) => {
                        let conn_stop = Arc::clone(&accept_stop);
                        let _ = stream.set_nonblocking(false);
                        thread::spawn(move || serve_connection(stream, status, body, conn_stop));
                    }
                    Err(err) if err.kind() == std::io::ErrorKind::WouldBlock => {
                        thread::sleep(Duration::from_millis(1));
                    }
                    Err(_) => break,
                }
            }
        });

        Self { addr, stop }
    }

    fn url(&self) -> reqwest::Url {
        parse_url(&format!("http://{}/execute", self.addr)).expect("адрес заглушки разобран")
    }
}

impl Drop for StubServer {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
    }
}

fn serve_connection(mut stream: TcpStream, status: u16, body: &[u8], stop: Arc<AtomicBool>) {
    let mut reply = format!(
        "HTTP/1.1 {status} OK\r\nContent-Type: application/json\r\nContent-Length: {}\r\n\r\n",
        body.len()
    )
    .into_bytes();
    reply.extend_from_slice(body);

    let mut buffer: Vec<u8> = Vec::with_capacity(8 * 1024);
    let mut chunk = [0u8; 8 * 1024];
    loop {
        if stop.load(Ordering::Relaxed) {
            return;
        }

        let head_end = loop {
            if let Some(end) = find_head_end(&buffer) {
                break end;
            }
            match stream.read(&mut chunk) {
                Ok(0) | Err(_) => return,
                Ok(read) => buffer.extend_from_slice(&chunk[..read]),
            }
        };
        let headers = String::from_utf8_lossy(&buffer[..head_end]).to_string();
        let body_start = head_end + "\r\n\r\n".len();
        let needed = body_start + content_length(&headers);

        while buffer.len() < needed {
            match stream.read(&mut chunk) {
                Ok(0) | Err(_) => return,
                Ok(read) => buffer.extend_from_slice(&chunk[..read]),
            }
        }
        buffer.drain(..needed);

        if stream.write_all(&reply).is_err() || stream.flush().is_err() {
            return;
        }
        if is_close(&headers) {
            return;
        }
    }
}

fn find_head_end(buffer: &[u8]) -> Option<usize> {
    buffer
        .windows("\r\n\r\n".len())
        .position(|window| window == b"\r\n\r\n")
}

fn content_length(headers: &str) -> usize {
    headers
        .lines()
        .find_map(|line| match line.split_once(':') {
            Some((name, value)) if name.trim().eq_ignore_ascii_case("content-length") => {
                Some(value.trim())
            }
            _ => None,
        })
        .and_then(|value| value.parse::<usize>().ok())
        .unwrap_or_default()
}

fn is_close(headers: &str) -> bool {
    headers.lines().any(|line| match line.split_once(':') {
        Some((name, value)) => {
            name.trim().eq_ignore_ascii_case("connection")
                && value.trim().eq_ignore_ascii_case("close")
        }
        None => false,
    })
}
