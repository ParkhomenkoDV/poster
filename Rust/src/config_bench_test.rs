/// Замер разбора аргументов командной строки.
///
/// Подключается как модуль из `benches/poster_bench.rs`, поэтому видит `pub(crate)`-функции порта.
use std::path::{Path, PathBuf};

use criterion::{black_box, Criterion};

use crate::config::parse_config;

/// Полный набор флагов, какие обычно передают в реальном прогоне.
pub fn bench(c: &mut Criterion) {
    let fixture = TempDir::new("config");
    let args: Vec<String> = vec![
        "--url".to_string(),
        "http://localhost:8080/execute".to_string(),
        "--req".to_string(),
        fixture.path().display().to_string(),
        "--timeout".to_string(),
        "5".to_string(),
        "--workers".to_string(),
        "8".to_string(),
        "--indent".to_string(),
    ];

    let mut group = c.benchmark_group("parse_config");
    group.bench_function("full", |b| {
        b.iter(|| parse_config(black_box(&args)).expect("аргументы разобраны"));
    });
    group.finish();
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
