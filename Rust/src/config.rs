use std::error::Error;
use std::fmt;
use std::path::Path;

pub(crate) const DEFAULT_URL: &str = "http://localhost:8080/execute";
pub(crate) const DEFAULT_REQ: &str = "requests";
pub(crate) const DEFAULT_TIMEOUT_SECS: u64 = 10;

/// Настройки прогона, задаются аргументами командной строки.
#[derive(Clone, Debug)]
pub(crate) struct Config {
    pub(crate) url: String,
    pub(crate) req: String,
    pub(crate) indent: bool,
    pub(crate) timeout_secs: u64,
    pub(crate) workers: usize,
}

impl Default for Config {
    fn default() -> Self {
        Self {
            url: DEFAULT_URL.to_string(),
            req: DEFAULT_REQ.to_string(),
            indent: false,
            timeout_secs: DEFAULT_TIMEOUT_SECS,
            workers: default_workers(),
        }
    }
}

fn default_workers() -> usize {
    std::thread::available_parallelism().map_or(1, usize::from)
}

/// Разбирает аргументы командной строки (без имени программы) и проверяет их.
pub(crate) fn parse_config<I, T>(args: I) -> Result<Config, ConfigError>
where
    I: IntoIterator<Item = T>,
    T: Into<String>,
{
    let cfg = parse_flags(args)?;
    validate(&cfg)?;
    Ok(cfg)
}

/// Разбор без обращений к файловой системе: обе формы флага: `-флаг` и `--флаг`.
fn parse_flags<I, T>(args: I) -> Result<Config, ConfigError>
where
    I: IntoIterator<Item = T>,
    T: Into<String>,
{
    let args: Vec<String> = args.into_iter().map(Into::into).collect();
    let mut cfg = Config::default();
    let mut index = 0;

    while index < args.len() {
        let arg = &args[index];
        index += 1;
        let Some(body) = arg.strip_prefix("--").or_else(|| arg.strip_prefix('-')) else {
            return Err(ConfigError(format!("неизвестный аргумент {arg:?}")));
        };
        let (name, inline) = match body.split_once('=') {
            Some((name, value)) => (name, Some(value.to_string())),
            None => (body, None),
        };
        match name {
            "url" => cfg.url = take_value(&args, &mut index, name, inline)?,
            "req" => cfg.req = take_value(&args, &mut index, name, inline)?,
            "timeout" => {
                cfg.timeout_secs = parse_u64(name, take_value(&args, &mut index, name, inline)?)?;
            }
            "workers" => {
                cfg.workers = parse_usize(name, take_value(&args, &mut index, name, inline)?)?;
            }
            "indent" => match inline {
                Some(value) => cfg.indent = parse_bool(name, &value)?,
                None => cfg.indent = true,
            },
            "" => return Err(ConfigError("пустой флаг; используйте --help".to_string())),
            _ => return Err(ConfigError(format!("неизвестный флаг --{name}"))),
        }
    }

    Ok(cfg)
}

fn take_value(
    args: &[String],
    index: &mut usize,
    name: &str,
    inline: Option<String>,
) -> Result<String, ConfigError> {
    if let Some(value) = inline {
        return Ok(value);
    }
    let Some(value) = args.get(*index) else {
        return Err(ConfigError(format!("--{name}: требуется значение")));
    };
    if value.starts_with('-') {
        return Err(ConfigError(format!("--{name}: требуется значение")));
    }
    *index += 1;
    Ok(value.clone())
}

fn parse_u64(name: &str, raw: String) -> Result<u64, ConfigError> {
    raw.parse::<u64>()
        .map_err(|_| ConfigError(format!("--{name}: ожидалось целое число, получено {raw:?}")))
}

fn parse_usize(name: &str, raw: String) -> Result<usize, ConfigError> {
    raw.parse::<usize>()
        .map_err(|_| ConfigError(format!("--{name}: ожидалось целое число, получено {raw:?}")))
}

fn parse_bool(name: &str, raw: &str) -> Result<bool, ConfigError> {
    match raw.to_ascii_lowercase().as_str() {
        "1" | "true" | "yes" | "on" => Ok(true),
        "0" | "false" | "no" | "off" => Ok(false),
        _ => Err(ConfigError(format!(
            "--{name}: ожидалось true или false, получено {raw:?}"
        ))),
    }
}

fn validate(cfg: &Config) -> Result<(), ConfigError> {
    if cfg.req.is_empty() {
        return Err(ConfigError(format!(
            "пустая директория запросов: {:?}",
            cfg.req
        )));
    }
    if !Path::new(&cfg.req).is_dir() {
        return Err(ConfigError(format!("директория не найдена: {}", cfg.req)));
    }
    if cfg.timeout_secs == 0 {
        return Err(ConfigError("timeout=0 должен быть > 0".to_string()));
    }
    if cfg.workers == 0 {
        return Err(ConfigError("workers=0 должен быть >= 1".to_string()));
    }
    Ok(())
}

#[derive(Debug)]
pub(crate) struct ConfigError(String);

impl fmt::Display for ConfigError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl Error for ConfigError {}

pub(crate) const USAGE: &str = "\
poster - массовая отправка JSON-запросов из файлов

Использование:
    poster [ФЛАГИ]

Флаги:
--url <URL> адрес сервера (по умолчанию http://localhost:8080/execute)
--req <DIR> директория с JSON-файлами запроcов (по умолчанию requests)
--timeout <N> таймаут HTTP-запроса в секундах (по умолчанию 10)
--workers <N> количество параллельных воркеров (по умолчанию число ядер процессора)
--indent форматировать сохраненные ответы с отступами
--help, -h справка

Флаги допускают записи --флаг значение и --флаг=значение.
Ответы сохраняются в соседнюю с запросами директорию responses/.";

#[cfg(test)]
mod tests {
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
}
