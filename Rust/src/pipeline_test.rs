use super::*;

fn temp_dir(tag: &str) -> PathBuf {
    let stamp = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|elapsed| elapsed.as_nanos())
        .unwrap_or_default();
    let base = std::env::temp_dir().join(format!("poster-rs-{tag}-{}-{stamp}", std::process::id()));
    std::fs::create_dir_all(&base).expect("временная директория создаётся");
    base
}

fn config(url: &str, req: &str, workers: usize) -> Config {
    Config {
        url: url.to_string(),
        req: req.to_string(),
        indent: false,
        timeout_secs: 5,
        workers,
    }
}

#[test]
fn lists_only_non_empty_json_extension_sorted() {
    let dir = temp_dir("list");
    for name in ["10.json", "2.json", "notes.txt", "config.JSON", ".json"] {
        std::fs::write(dir.join(name), b"{}").expect("фикстура записана");
    }

    let found = list_requests(dir.to_str().expect("путь в UTF-8")).expect("чтение удалось");
    let names: Vec<String> = found.iter().map(|path| file_name(path)).collect();
    assert_eq!(names, vec!["10.json".to_string(), "2.json".to_string()]);
}

#[test]
fn listing_missing_directory_is_error() {
    let err = list_requests("/poster-rs-no-such-dir-918273").expect_err("директории нет");
    assert!(err.contains("чтение директории"));
}

#[test]
fn responses_dir_is_sibling_of_requests_dir() {
    assert_eq!(responses_dir("requests"), Path::new("responses"));
    // Родитель у `./requests` — это `.`, поэтому префикс сохраняется как в Go.
    assert_eq!(responses_dir("./requests"), Path::new("./responses"));
    assert_eq!(
        responses_dir("/tmp/fixtures/requests"),
        Path::new("/tmp/fixtures/responses")
    );
}

#[test]
fn status_range_matches_go_check() {
    assert!(is_success_status(200));
    assert!(is_success_status(204));
    assert!(is_success_status(299));
    assert!(!is_success_status(100));
    assert!(!is_success_status(301));
    assert!(!is_success_status(404));
    assert!(!is_success_status(500));
}

#[test]
fn failure_labels_are_distinct_for_report() {
    let kinds = [
        Failure::Read("x".into()),
        Failure::InvalidJson,
        Failure::Send("x".into()),
        Failure::Http(503),
        Failure::Save("x".into()),
        Failure::Cancel,
    ];
    let labels: Vec<&str> = kinds.iter().map(Failure::label).collect();
    let unique: std::collections::HashSet<&str> = labels.iter().copied().collect();
    assert_eq!(labels.len(), unique.len(), "ярлыки не должны повторяться");
    assert_eq!(Failure::Http(503).to_string(), "отправка: HTTP status: 503");
}

#[tokio::test]
async fn run_sends_every_file_and_saves_answers() {
    let req_dir = temp_dir("run-req");
    let resp_dir = temp_dir("run-resp");
    let mut files: Vec<PathBuf> = Vec::new();
    for index in 1..=3 {
        let path = req_dir.join(format!("{index}.json"));
        std::fs::write(&path, format!(r#"{{"id":{index}}}"#)).expect("фикстура записана");
        files.push(path);
    }

    let body = "{\"saved\":true}";
    let (url, server) = fixed_server(3, body).await;
    let cfg = config(url.as_str(), req_dir.to_str().expect("путь в UTF-8"), 2);

    let report = run(&cfg, files, resp_dir.clone(), &CancellationToken::new()).await;
    assert!(
        report.notes.is_empty(),
        "посторонние заметки: {:?}",
        report.notes
    );
    assert_eq!(report.outcomes.len(), 3);
    assert!(report.outcomes.iter().all(Outcome::is_success));
    for index in 1..=3 {
        let saved =
            std::fs::read_to_string(resp_dir.join(format!("{index}.json"))).expect("файл ответа");
        assert_eq!(saved, body);
    }
    assert!(report
        .outcomes
        .iter()
        .all(|outcome| outcome.response_size == body.len()));
    assert!(report
        .outcomes
        .iter()
        .all(|outcome| outcome.status_code == Some(200)));
    drop(server);
}

#[tokio::test]
async fn run_reports_invalid_json_without_sending() {
    let req_dir = temp_dir("run-bad");
    let resp_dir = temp_dir("run-bad-resp");
    let path = req_dir.join("broken.json");
    std::fs::write(&path, b"{\"a\":").expect("фикстура записана");

    // Порт, на котором никто не слушает: ушёл бы запрос — ошибка была бы другой.
    let cfg = config(
        "http://127.0.0.1:1/execute",
        req_dir.to_str().expect("путь в UTF-8"),
        1,
    );
    let report = run(&cfg, vec![path], resp_dir, &CancellationToken::new()).await;

    assert_eq!(report.outcomes.len(), 1);
    let outcome = &report.outcomes[0];
    assert_eq!(outcome.error, Some(Failure::InvalidJson));
    assert_eq!(outcome.request_size, 5);
    assert_eq!(outcome.status_code, None);
}

#[tokio::test]
async fn run_reports_error_status_without_saving() {
    let req_dir = temp_dir("run-status");
    let resp_dir = temp_dir("run-status-resp");
    let path = req_dir.join("1.json");
    std::fs::write(&path, b"{\"id\":1}").expect("фикстура записана");

    let (url, server) = fixed_server_status(1, 503, "unavailable").await;
    let cfg = config(url.as_str(), req_dir.to_str().expect("путь в UTF-8"), 1);
    let report = run(
        &cfg,
        vec![path],
        resp_dir.clone(),
        &CancellationToken::new(),
    )
    .await;

    let outcome = &report.outcomes[0];
    assert_eq!(outcome.error, Some(Failure::Http(503)));
    assert_eq!(outcome.status_code, Some(503));
    assert_eq!(outcome.response_size, 0);
    assert!(
        !resp_dir.join("1.json").exists(),
        "ответ 5xx не сохраняется"
    );
    drop(server);
}

#[tokio::test]
async fn cancelled_context_marks_every_file_as_cancelled() {
    let req_dir = temp_dir("run-cancel");
    let resp_dir = temp_dir("run-cancel-resp");
    let mut files: Vec<PathBuf> = Vec::new();
    for index in 1..=4 {
        let path = req_dir.join(format!("{index}.json"));
        std::fs::write(&path, format!(r#"{{"id":{index}}}"#)).expect("фикстура записана");
        files.push(path);
    }

    let ctx = CancellationToken::new();
    ctx.cancel();
    let cfg = config(
        "http://127.0.0.1:1/execute",
        req_dir.to_str().expect("путь в UTF-8"),
        2,
    );
    let report = run(&cfg, files, resp_dir, &ctx).await;

    assert_eq!(report.outcomes.len(), 4);
    assert!(report
        .outcomes
        .iter()
        .all(|outcome| outcome.error == Some(Failure::Cancel)));
    assert!(report
        .notes
        .iter()
        .any(|note| note.contains("прерван сигналом")));
}

#[tokio::test]
async fn bad_startup_config_becomes_note_not_panic() {
    let req_dir = temp_dir("run-badurl");
    let resp_dir = temp_dir("run-badurl-resp");
    let path = req_dir.join("1.json");
    std::fs::write(&path, b"{}").expect("фикстура записана");

    let cfg = config("не url", req_dir.to_str().expect("путь в UTF-8"), 1);
    let report = run(&cfg, vec![path], resp_dir, &CancellationToken::new()).await;

    assert!(report.outcomes.is_empty());
    assert_eq!(report.notes.len(), 1);
    assert!(report.notes[0].contains("--url"));
}

/// Сервер на фиксированное число соединений с ответом 200.
async fn fixed_server(connections: usize, body: &'static str) -> (Url, std::net::TcpListener) {
    fixed_server_status(connections, 200, body).await
}

/// Сервер на фиксированное число соединений; каждое получает один и тот же статус и тело.
async fn fixed_server_status(
    connections: usize,
    status: u16,
    body: &'static str,
) -> (Url, std::net::TcpListener) {
    use std::io::Read;
    use std::io::Write;

    let listener = std::net::TcpListener::bind("127.0.0.1:0").expect("порт свободен");
    let addr = listener.local_addr().expect("адрес известен");
    let url = Url::parse(&format!("http://{addr}/execute")).expect("адрес разобран");
    let worker = listener.try_clone().expect("дескриптор дублируется");

    tokio::task::spawn_blocking(move || {
        for _ in 0..connections {
            let Ok((mut stream, _)) = worker.accept() else {
                break;
            };
            let mut probe = [0u8; 4096];
            let _ = stream.read(&mut probe);
            let reply = format!(
                "HTTP/1.1 {status} Response\r\nContent-Type: application/json\r\n\
                Content-Length: {}\r\nConnection: close\r\n\r\n{}",
                body.len(),
                body
            );
            let _ = stream.write_all(reply.as_bytes());
            let _ = stream.flush();
        }
    });

    (url, listener)
}
