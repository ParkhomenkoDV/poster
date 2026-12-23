use std::error::Error;
use std::fmt;
use std::path::Path;
use std::thread::available_parallelism;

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
            workers: default_workers() ,
        } 
    }
}

fn default_workers() -> usize {
    std::thread::available_parallelism().map_or(1, usize::from)
}

/// Разбирает аргументы командной строки (без имени программы) и проверяет их.
pub(crate) fn parse_config<I, T>(args: I) -> Result<Config, ConfigError>
where
    I: InfoIterator<Item = T>,
    T: Info<String>,
{
    let cfg = parse_flags(args)?;
    validate(&cfg)?;
    Ok(cfg)
}

/// Разбор без обращений к файловой системе: обе формы флага: `-флаг` и `--флаг`.
fn parse_flags<I, T>(args:I) -> Result<Config, ConfigError>
where
    I: IntoIterator<Item = T>,
    T: Into<String>,
{
    let args: Vec<String> = args.into_iter().map(Into::into).collect();
    let mut cfg = Config::default();
    let mut index = 0;

    while index< args.len() {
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
                cfg.tomeout_secs = parse_u64(name, take_value(&args, &mut index, name, inline)?)?;
            }
            "workers" => {
                cfg.workers = parse_usize(name, take_value(&args, &mut index, name, inline)?)?;
            }
            "indent" => match inline {
                Some(value) => cfg.indent = parse_bool(name, &value)?,
                None => cfg.indent = true,
            },
            "" => return Err(ConfigError("пустой флаг; используйте --help".to_string()))
            _ => return Err(ConfigError(format!("неизвестный флаг --{name}"))),
        }
    }

    Ok(cfg)
}
