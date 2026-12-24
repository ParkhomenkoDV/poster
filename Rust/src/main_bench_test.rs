/// Точка входа микрозамеров Rust-порта: `cargo bench` или `make bench`.

// Модули бинарного крейта подключаются целиком, поэтому часть их API здесь остаётся невостребованной.
#[allow(dead_code)]
use std::time::Duration;

use criterion::{criterion_group, criterion_main, Criterion};

mod config;
mod pipeline;
mod report;
mod session;

#[path = "config_bench_test.rs"]
mod config_bench;
#[path = "pipeline_bench_test.rs"]
mod pipeline_bench;
#[path = "report_bench_test.rs"]
mod report_bench;
#[path = "session_bench_test.rs"]
mod session_bench;

criterion_group! {
    name = benches;
    config = Criterion::default()
        .sample_size(20)
        .warm_up_time(Duration::from_millis(300))
        .measurement_time(Duration::from_secs(2));
    targets = config_bench::bench, session_bench::bench_read, session_bench::bench_json,
        session_bench::bench_send, session_bench::bench_save, pipeline_bench::bench_list,
        pipeline_bench::bench_run, report_bench::bench
}

criterion_main!(benches);
