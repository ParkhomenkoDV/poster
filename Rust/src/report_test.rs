use super::*;
use crate::pipeline::Failure;
use std::time::Duration;

fn outcome(name: &str, error: Option<Failure>) -> Outcome {
    Outcome {
        file_name: name.to_string(),
        file_size: 10,
        request_size: 10,
        response_size: if error.is_none() { 5 } else { 0 },
        duration_ms: 1,
        status_code: Some(200),
        error,
    }
}

fn report(outcomes: Vec<Outcome>, notes: Vec<String>) -> Report {
    Report {
        outcomes,
        elapsed: Duration::from_millis(2_500),
        notes,
    }
}

#[test]
fn summary_counts_success_and_failures() {
    let report = report(
        vec![
            outcome("1.json", None),
            outcome("2.json", Some(Failure::InvalidJson)),
            outcome("3.json", Some(Failure::Http(503))),
        ],
        Vec::new(),
    );
    let summary = report.summary();

    assert!(
        summary.contains("Успешно 1 | Ошибок 2 | Всего 3"),
        "{summary}"
    );
    assert!(summary.contains("2.500s"), "{summary}");
    assert!(summary.contains("1.20 файлов/сек"), "{summary}");
    assert_eq!(report.exit_code(), 0);
}

#[test]
fn breakdown_orders_by_frequency_then_label() {
    let report = report(
        vec![
            outcome("1.json", Some(Failure::Read("a".into()))),
            outcome("2.json", Some(Failure::Read("б".into()))),
            outcome("3.json", Some(Failure::Http(500))),
        ],
        Vec::new(),
    );
    let summary = report.summary();
    let line = summary
        .lines()
        .find(|line| line.starts_with("📋"))
        .expect("строка разбивки есть");

    assert_eq!(line, "📋 Ошибки по типу: чтение 2 | HTTP-статус 1");
}

#[test]
fn failed_files_are_sorted_and_collapsed() {
    let mut outcomes: Vec<Outcome> = (0..25)
        .map(|index| {
            outcome(
                &format!("{index:02}.json"),
                Some(Failure::Save("нет места".into())),
            )
        })
        .rev()
        .collect();
    outcomes.push(outcome("ok.json", None));
    let summary = report(outcomes, Vec::new()).summary();

    let first = summary
        .find("❌ 00.json")
        .expect("список начинается с минимального имени");
    let last = summary.find("❌ 19.json").expect("показано ровно 20 имён");
    assert!(first < last);
    assert!(
        !summary.contains("❌ 20.json"),
        "дальше идёт свёрнутый счётчик"
    );
    assert!(summary.contains("… и ещё 5"));
}

#[test]
fn notes_are_unique_and_force_nonzero_exit() {
    let note = "прогон прерван сигналом завершения".to_string();
    let report = report(vec![outcome("1.json", None)], vec![note.clone(), note]);
    let summary = report.summary();

    assert_eq!(summary.matches("📌").count(), 1, "{summary}");
    assert_eq!(report.exit_code(), 1);
}

#[test]
fn empty_run_does_not_divide_by_zero() {
    let report = Report {
        outcomes: Vec::new(),
        elapsed: Duration::ZERO,
        notes: Vec::new(),
    };
    let summary = report.summary();

    assert!(summary.contains("Всего 0"), "{summary}");
    assert!(summary.contains("0.00 файлов/сек"), "{summary}");
    assert!(summary.contains("0ms"), "{summary}");
}
