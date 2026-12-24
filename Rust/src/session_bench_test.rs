//! Замеры чтения файла запроса, проверки JSON, отправки и сохранения ответа.
//!
//! Подключается как модуль из `benches/poster_bench.rs`, поэтому видит `pub(crate)`-функции порта.
//! Первые три группы повторяют бенчмарки версии на Go (`poster_bench_test.go`); группа
//! `read_request/std-fs` — контрольная: то же чтение через `std::fs` без tokio отделяет стоимость
//! файловой системы стенда от обвязки порта.

use std::io::{Read, Write};
use std::net::{SocketAddr, TcpListener, TcpStream};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Arc;
use std::thread;
use std::time::Duration;

use criterion::{black_box, BatchSize, BenchmarkId, Criterion, Throughput};
use tokio::task::JoinSet;

use crate::session::{is_valid_json, parse_url, read_request, save_response, send};

/// Начальная ёмкость воркерных буферов — та же константа, что и в `pipeline`.
const INITIAL_BUF: usize = 32 * 1024;

const SIZES: [(&str, usize); 4] = [
    ("1KB", 1 << 10),
    ("100KB", 100 << 10),
    ("1MB", 1 << 20),
    ("10MB", 10 << 20),
];

const CAPACITIES: [(&str, usize); 6] = [
    ("512", 512),
    ("1KiB", 1 << 10),
    ("4KiB", 4 << 10),
    ("16KiB", 16 << 10),
    ("64KiB", 64 << 10),
    ("1MiB", 1 << 20),
];

/// Ответ сервера в замерах отправки — как фиксированный ответ `httptest`-сервера в версии на Go.
const STUB_BODY: &[u8] = br#"{"status":"ok","message":"benchmark"}"#;

/// Тот же объект, что собирает `Benchmark_saveResponse`: ключи упорядочены, как их раскладывает Go.
const RESPONSE_FIXTURE: &[u8] = br#"{"data":{"id":12345,"items":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15],"meta":{"env":"prod","version":"1.0"},"name":"benchmark-test"},"status":"ok"}"#;

/// Чтение файлов запроса переиспользуемым буфером воркера — как `BenchmarkReadFile` в версии на Go.
pub fn bench_read(c: &mut Criterion) {
    let fixture = TempDir::new("read");
    let mut files: Vec<(&str, usize, PathBuf)> = Vec::new();
    for (tag, size) in SIZES {
        let path = fixture.path().join(format!("{tag}.txt"));
        std::fs::write(&path, pattern_bytes(size)).expect("файл запроса записан");
        files.push((tag, size, path));
    }

    let rt = current_thread_runtime();
    let mut group = c.benchmark_group("read_request");

    for (tag, size, path) in &files {
        group.throughput(Throughput::Bytes(*size as u64));
        // Буфер воркера создаётся вне замеряемой области и держит ёмкость, как в реальном прогоне.
        group.bench_with_input(BenchmarkId::new("reused", tag), path, |b, path| {
            b.iter_batched_ref(
                || Vec::with_capacity(INITIAL_BUF),
                |buf| {
                    let (size, data) = rt
                        .block_on(read_request(path, buf))
                        .expect("чтение удалось");
                    (size, data.len())
                },
                BatchSize::SmallInput,
            );
        });
        group.bench_with_input(BenchmarkId::new("fresh", tag), path, |b, path| {
            b.iter(|| {
                let mut buf = Vec::new();
                let (size, data) = rt
                    .block_on(read_request(path, &mut buf))
                    .expect("чтение удалось");
                (size, data.len())
            });
        });
        // Контроль без tokio: показывает, какая доля времени принадлежит файловым операциям, а не обвязке.
        group.bench_with_input(BenchmarkId::new("std-fs", tag), path, |b, path| {
            b.iter_batched_ref(
                || Vec::with_capacity(INITIAL_BUF),
                |buf| read_std_fs(path, buf).expect("чтение удалось"),
                BatchSize::SmallInput,
            );
        });
    }

    // Предел роста буфера задаётся начальной ёмкостью: на файле в 1 МиБ видна цена realloc-цепочки.
    const ONE_MIB: usize = 1 << 20;
    let path = fixture.path().join("1MB.txt");
    group.throughput(Throughput::Bytes(ONE_MIB as u64));
    for (tag, capacity) in CAPACITIES {
        group.bench_with_input(BenchmarkId::new("cap", tag), &capacity, |b, capacity| {
            let capacity = *capacity;
            b.iter_batched_ref(
                || Vec::with_capacity(capacity),
                |buf| {
                    let (size, data) = rt
                        .block_on(read_request(&path, buf))
                        .expect("чтение удалось");
                    (size, data.len())
                },
                BatchSize::SmallInput,
            );
        });
    }

    // Итерация — один барьер из `workers` одновременных чтений: столько файлов воркеры читают на старте прогона.
    group.throughput(Throughput::Bytes(ONE_MIB as u64 * 8));
    for workers in [1usize, 4, 8] {
        let rt = multi_thread_runtime(workers);
        group.bench_with_input(BenchmarkId::new("parallel", workers), &path, |b, path| {
            b.iter(|| black_box(rt.block_on(read_barriers(path.clone(), workers))));
        });
    }

    group.finish();
}

async fn read_barriers(path: PathBuf, workers: usize) -> u64 {
    let mut tasks = JoinSet::new();
    for _ in 0..workers {
        let path = path.clone();
        tasks.spawn(async move {
            let mut buf = Vec::with_capacity(INITIAL_BUF);
            let (size, data) = read_request(&path, &mut buf).await.expect("чтение удалось");
            size + data.len() as u64
        });
    }

    let mut total = 0;
    while let Some(joined) = tasks.join_next().await {
        total += joined.expect("воркер отработал");
    }
    total
}

fn read_std_fs(path: &Path, buf: &mut Vec<u8>) -> std::io::Result<usize> {
    let mut file = std::fs::File::open(path)?;
    buf.clear();
    file.read_to_end(buf)?;
    Ok(buf.len())
}

/// Проверка структуры JSON — самая дешёвая из операций над телом запроса.
pub fn bench_json(c: &mut Criterion) {
    let payloads = [
        ("small", json_object(16)),
        ("medium", json_object(1024)),
        ("large", json_object(10 * 1024)),
        // Разбор падает на первом же символе — этот случай показывает нижнюю границу проверки.
        (
            "invalid",
            format!("not json {}", "a".repeat(1024)).into_bytes(),
        ),
    ];

    let mut group = c.benchmark_group("is_valid_json");
    for (tag, payload) in &payloads {
        group.throughput(Throughput::Bytes(payload.len() as u64));
        group.bench_function(BenchmarkId::from_parameter(tag), |b| {
            b.iter(|| black_box(is_valid_json(black_box(payload))));
        });
    }
    group.finish();
}

/// Отправка тела разного размера на локальную заглушку; пул соединений прогрет прогревом criterion.
pub fn bench_send(c: &mut Criterion) {
    let server = StubServer::start(200, STUB_BODY);
    let url = server.url();
    let client = reqwest::Client::builder()
        .pool_max_idle_per_host(8)
        .pool_idle_timeout(Duration::from_secs(90))
        .timeout(Duration::from_secs(5))
        .build()
        .expect("клиент собирается");

    let payloads = [
        ("small", br#"{"id":1,"name":"test"}"#.to_vec()),
        ("medium", json_object(1024)),
        ("large", json_object(10 * 1024)),
    ];

    let rt = current_thread_runtime();
    let mut group = c.benchmark_group("send");
    group.warm_up_time(Duration::from_millis(500));
    for (tag, payload) in &payloads {
        group.throughput(Throughput::Bytes(payload.len() as u64));
        group.bench_function(BenchmarkId::from_parameter(tag), |b| {
            b.iter_batched_ref(
                || Vec::with_capacity(INITIAL_BUF),
                |buf| {
                    let (status, size) = rt
                        .block_on(send(&client, &url, payload, buf))
                        .expect("транспорт отработал");
                    (status, size)
                },
                BatchSize::SmallInput,
            );
        });
    }
    group.finish();
}

/// Запись ответа с форматированием и без — как `Benchmark_saveResponse` в версии на Go.
pub fn bench_save(c: &mut Criterion) {
    let fixture = TempDir::new("save");
    let rt = current_thread_runtime();

    let mut group = c.benchmark_group("save_response");
    group.throughput(Throughput::Bytes(RESPONSE_FIXTURE.len() as u64));
    for (tag, indent) in [("indent", true), ("no-indent", false)] {
        group.bench_function(tag, |b| {
            b.iter(|| {
                rt.block_on(save_response(
                    fixture.path(),
                    "response.json",
                    RESPONSE_FIXTURE,
                    indent,
                ))
                .expect("запись удалась")
            });
        });
    }
    group.finish();
}

fn current_thread_runtime() -> tokio::runtime::Runtime {
    tokio::runtime::Builder::new_current_thread()
        .enable_all()
        .build()
        .expect("рантайм поднят")
}

fn multi_thread_runtime(workers: usize) -> tokio::runtime::Runtime {
    tokio::runtime::Builder::new_multi_thread()
        .worker_threads(workers)
        .enable_all()
        .build()
        .expect("многопоточный рантайм поднят")
}

fn pattern_bytes(size: usize) -> Vec<u8> {
    (0..size).map(|index| (index % 256) as u8).collect()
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
