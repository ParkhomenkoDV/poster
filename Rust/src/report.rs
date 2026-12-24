use std::collections::BTreeMap;
use std::time::Duration;

use crate::pipeline::Outcome;

/// Сколько файлов с ошибками показать в сводке: остальное сворачивается в счётчик.
const FAILED_FILES_LIMIT: usize = 20;

/// Результат прогона: исходы по файлам, длительность и заметки о том, что случилось сверх
/// штатной обработки (сбойная конфигурация, паника воркера, сигнал завершения).
pub(crate) struct Report {
    pub(crate) outcomes: Vec<Outcome>,
    pub(crate) elapsed: Duration,
    pub(crate) notes: Vec<String>,
}

impl Report {
    /// Ненулевой код возврата означает, что прогон не был штатным: файлы с ошибками сами по
    /// себе кода не меняют — их видно в сводке, как и в версии на Go.
    pub(crate) fn exit_code(&self) -> u8 {
        u8::from(!self.notes.is_empty())
    }

    pub(crate) fn summary(&self) -> String {
        let total = self.outcomes.len();
        let ok = self
            .outcomes
            .iter()
            .filter(|outcome| outcome.is_success())
            .count();
        let failed = total - ok;

        let mut lines: Vec<String> = Vec::new();
        lines.push(format!(
            "📊 ИТОГО: Успешно {ok} | Ошибок {failed} | Всего {total}"
        ));
        lines.push(format!("⏱️ Общее время: {}", format_elapsed(self.elapsed)));
        lines.push(format!(
            "⚡ Скорость: {:.2} файлов/сек",
            files_per_second(self.elapsed, total)
        ));

        if failed > 0 {
            lines.push(format!(
                "📋 Ошибки по типу: {}",
                breakdown(self).join(" | ")
            ));
            lines.extend(failed_files(self));
        }
        for note in dedup(&self.notes) {
            lines.push(format!("📌 {note}"));
        }

        let mut text = String::from("\n");
        text.push_str(&lines.join("\n"));
        text.push('\n');
        text
    }
}

fn breakdown(report: &Report) -> Vec<String> {
    let mut counts: BTreeMap<&'static str, usize> = BTreeMap::new();
    for outcome in &report.outcomes {
        if let Some(label) = outcome.failure_label() {
            *counts.entry(label).or_default() += 1;
        }
    }

    let mut pairs: Vec<(&'static str, usize)> = counts.into_iter().collect();
    pairs.sort_by(|left, right| right.1.cmp(&left.1).then_with(|| left.0.cmp(right.0)));
    pairs
        .iter()
        .map(|(label, count)| format!("{label} {count}"))
        .collect()
}

fn failed_files(report: &Report) -> Vec<String> {
    let mut failed: Vec<&Outcome> = report
        .outcomes
        .iter()
        .filter(|outcome| !outcome.is_success())
        .collect();
    // Порядок завершения гонок недетерминирован, а отчёт должен быть сравниваем.
    failed.sort_by(|left, right| left.file_name.cmp(&right.file_name));

    let mut lines: Vec<String> = Vec::with_capacity(failed.len().min(FAILED_FILES_LIMIT) + 1);
    for outcome in failed.iter().take(FAILED_FILES_LIMIT) {
        let reason = outcome
            .error
            .as_ref()
            .map(|failure| failure.to_string())
            .unwrap_or_else(|| "неизвестная ошибка".to_string());
        lines.push(format!("❌ {} - {reason}", outcome.file_name));
    }
    if failed.len() > FAILED_FILES_LIMIT {
        let hidden = failed.len() - FAILED_FILES_LIMIT;
        lines.push(format!("❌ … и ещё {hidden}"));
    }
    lines
}

fn dedup(notes: &[String]) -> Vec<&str> {
    let mut unique: Vec<&str> = Vec::with_capacity(notes.len());
    for note in notes {
        if !unique.contains(&note.as_str()) {
            unique.push(note);
        }
    }
    unique
}

fn files_per_second(elapsed: Duration, total: usize) -> f64 {
    let seconds = elapsed.as_secs_f64();
    if seconds <= 0.0 {
        0.0
    } else {
        total as f64 / seconds
    }
}

fn format_elapsed(elapsed: Duration) -> String {
    let millis = elapsed.as_millis();
    if millis < 1_000 {
        format!("{millis}ms")
    } else {
        format!("{}.{:03}s", millis / 1_000, millis % 1_000)
    }
}

#[cfg(test)]
mod tests {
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
}
