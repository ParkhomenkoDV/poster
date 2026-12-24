/// Замеры сборки сводки прогона.
///
/// Подключается как модуль из `benches/poster_bench.rs`, поэтому видит `pub(crate)`-функции порта.

use std::time::Duration;

use criterion::{BenchmarkId, Criterion, Throughput};

use crate::pipeline::{Failure, Outcome};
use crate::report::Report;

/// Сводка строится один раз на прогон, но на тысячах файлов она вся в `format!`.
pub fn bench(c: &mut Criterion) {
    let mut group = c.benchmark_group("report_summary");
    for total in [200usize, 2000] {
        for (tag, failed) in [("all-ok", 0usize), ("mixed", total / 10)] {
            group.throughput(Throughput::Elements(total as u64));
            group.bench_function(BenchmarkId::new(tag, total), |b| {
                b.iter(|| Report::summary(&report_of(total, failed)).len());
            });
        }
    }
    group.finish();
}

fn report_of(total: usize, failed: usize) -> Report {
    let outcomes = (0..total)
        .map(|index| {
            let mut outcome = Outcome {
                file_name: format!("r{index:05}.json"),
                file_size: 4096,
                request_size: 4096,
                response_size: 35,
                duration_ms: 4,
                status_code: Some(200),
                error: None,
            };
            if index < failed {
                outcome.status_code = Some(500);
                outcome.error = Some(Failure::Http(500));
            }
            outcome
        })
        .collect();
    Report {
        outcomes,
        elapsed: Duration::from_millis(837),
        notes: Vec::new(),
    }
}