use super::*;

/// Каталог, который проходит проверку существования директории запросов.
fn existing_req() -> String {
    let stamp = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|elapsed| elapsed.as_nanos())
        .unwrap_or_default();
    let base =
        std::env::temp_dir().join(format!("poster-rs-cfg-{}-{stamp}", std::process::id()));
    std::fs::create_dir_all(&base).expect("временная директория создаётся");
    base.to_string_lossy().into_owned()
}

#[test]
fn defaults_match_go_version() {
    let cfg = parse_flags(Vec::<String>::new()).expect("пустые аргументы валидны");
    assert_eq!(cfg.url, DEFAULT_URL);
    assert_eq!(cfg.req, DEFAULT_REQ);
    assert!(!cfg.indent);
    assert_eq!(cfg.timeout_secs, DEFAULT_TIMEOUT_SECS);
    assert!(cfg.workers >= 1);
}

#[test]
fn accepts_space_and_equals_notation() {
    let cfg = parse_flags([
        "--url",
        "http://example.test/api",
        "--req=requests",
        "--timeout=3",
        "--workers",
        "7",
        "--indent",
    ])
    .expect("аргументы валидны");
    assert_eq!(cfg.url, "http://example.test/api");
    assert_eq!(cfg.req, "requests");
    assert_eq!(cfg.timeout_secs, 3);
    assert_eq!(cfg.workers, 7);
    assert!(cfg.indent);
}

#[test]
fn single_dash_is_accepted_like_go_flags() {
    let cfg = parse_flags(["-timeout", "5"]).expect("одинарный дефис поддерживается");
    assert_eq!(cfg.timeout_secs, 5);
}

#[test]
fn indent_accepts_explicit_boolean() {
    let off = parse_flags(["--indent=false"]).expect("false принимается");
    assert!(!off.indent);
    let on = parse_flags(["--indent=yes"]).expect("yes принимается");
    assert!(on.indent);
}

#[test]
fn flag_does_not_swallow_the_next_flag_as_its_value() {
    let err = parse_flags(["--url", "--workers", "4"]).unwrap_err();
    assert!(
        err.to_string().contains("--url: требуется значение"),
        "{err}"
    );
}

#[test]
fn missing_dir_is_rejected() {
    let err = parse_config(["--req", "/definitely-not-here-918273"]).unwrap_err();
    assert!(err.to_string().contains("definitely-not-here-918273"));
}

#[test]
fn empty_req_is_rejected() {
    let err = parse_config(["--req", ""]).unwrap_err();
    assert!(err.to_string().contains("пустая директория запросов"));
}

#[test]
fn non_positive_numeric_flags_are_rejected() {
    let req = existing_req();
    let timeout = parse_config(["--req", &req, "--timeout", "0"]).unwrap_err();
    assert!(timeout.to_string().contains("timeout"), "{timeout}");
    let workers = parse_config(["--req", &req, "--workers", "0"]).unwrap_err();
    assert!(workers.to_string().contains("workers"), "{workers}");
    let fractional = parse_config(["--req", &req, "--workers", "2.5"]).unwrap_err();
    assert!(fractional.to_string().contains("workers"), "{fractional}");

    let ok = parse_config(["--req", &req]).expect("существующая директория валидна");
    assert_eq!(ok.req, req);
}

#[test]
fn unknown_flag_and_missing_value_are_rejected() {
    let unknown = parse_flags(["--nope"]).unwrap_err();
    assert!(unknown.to_string().contains("--nope"));
    let missing = parse_flags(["--url"]).unwrap_err();
    assert!(missing.to_string().contains("требуется значение"));
}

