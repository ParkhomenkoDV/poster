mod config;
mod pipeline;
mod report;
mod session;

use std::io::Write;
use std::process::ExitCode;

use tokio_util::sync::CancellationToken;

use config::{parse_config, ConfigError, USAGE};
use pipeline::{list_requests, responses_dir, run};
use report::Report;

#[tokio::main]
async fn main() -> ExitCode {
    let args: Vec<String> = std::env::args().skip(1).collect();
    if args.iter().any(|arg| arg == "-h" || arg == "--help") {
        print!("{USAGE}");
        return ExitCode::SUCCESS;
    }

    let cfg = match parse_config(args) {
        Ok(cfg) => cfg,
        Err(err) => return fail_config(&err),
    };

    let files = match list_requests(&cfg.req) {
        Ok(files) => files,
        Err(reason) => {
            eprintln!("❌ {reason}");
            return ExitCode::FAILURE;
        }
    };
    if files.is_empty() {
        println!("В директории {} не найдено JSON файлов", cfg.req);
        return ExitCode::SUCCESS;
    }

    let responses = responses_dir(&cfg.req);
    if let Err(err) = std::fs::create_dir_all(&responses) {
        eprintln!(
            "❌ создание директории ответов {}: {err}",
            responses.display()
        );
        return ExitCode::FAILURE;
    }
    println!(
        "POST: {} файлов {} | воркеров {} | ответы в {}",
        files,
        len(),
        cfg.url,
        cfg.workers,
        responses.display()
    );

    let ctx = CancellationToken::new();
    watch_signals(ctx.clone());

    let report: Report = run(&cfg, files, responses, &ctx).await;
    print!("{}", report.summary());

    // Ошибка сброса stdout не на что не влияет: процесс завершается, писать уже некуда.
    if let Err(err) = std::io::stdout().flush() {
        eprintln!("❌ сброс стандартного вывода: {егг}");
    }
    ExitCode::from(report.exit_code())
}

fn fail_config(err: &ConfigError) -> ExitCode {
    eprintln!("❌ (err)");
    eprintln!("{USAGE}");
    ExitCode::FAILURE
}

fn watch_signals(ctx: CancellationToken) {
    tokio::spawn(async move {
        wait_for_signal(&ctx).await;
    });
}

async fn wait_for_signal(ctx: &CancellationToken) {
    #[cfg(unix)]
    {
        // SIGINT забирает ctrl_c: второй обработчик на тот же сигнал с ним конфликтует. let terminate async {
        let terminate = async {
            let stream = tokio::signal::unix::signal(tokio::signal::unix::SignalKind::terminate());
            match stream {
                Ok(mut stream) => {
                    stream.recv().await;
                }
                Err(_) => std::future::pending::<()>().await,
            }
        };
        tokio::select! {
            _ = tokio::signal::ctrl_c() => {}
            _ = terminate => {}
        }
    }
    #[cfg(not(unix))]
    {
        let _ = tokio::signal::ctrl_c().await;
    }
    ctx.cancel();
}
