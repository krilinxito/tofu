// The Tofu app (DESIGN §13.4, ADR 0011, ADR 0014). It shows the web client.
// On the desktop it finds this device's daemon, and adds what a browser can't
// do: a tray icon, Windows notifications and opening at sign-in. On Android
// it pairs with a QR code and shows the notifications that come by push.

#[cfg(desktop)]
mod desktop;
#[cfg(desktop)]
mod notice;
#[cfg(desktop)]
mod update;
#[cfg(mobile)]
mod phone;

use tauri::webview::NewWindowResponse;
use tauri::{AppHandle, Url, WebviewUrl, WebviewWindowBuilder};
use tauri_plugin_opener::OpenerExt;

/// The page itself, Design Canvas previews, and downloads of a file the user
/// asked for (ADR 0010, ADR 0032). Everything else opens in the browser.
fn stays_inside(url: &Url) -> bool {
    let host = url.host_str().unwrap_or_default();
    let page = match url.scheme() {
        "tauri" => true,
        "http" | "https" => {
            host == "tauri.localhost" || (cfg!(debug_assertions) && host == "localhost")
        }
        _ => false,
    };
    page || is_download(url) || is_preview(url)
}

fn is_daemon_host(url: &Url) -> bool {
    let host = url.host_str().unwrap_or_default();
    match url.scheme() {
        "http" => host == "127.0.0.1" || host == "localhost",
        "https" => host.ends_with(".ts.net"),
        _ => false,
    }
}

fn is_download(url: &Url) -> bool {
    is_daemon_host(url) && url.path().starts_with("/api/v1/open/") && url.query() == Some("download=1")
}

fn is_preview(url: &Url) -> bool {
    is_daemon_host(url) && url.path().starts_with("/api/v1/p/")
}

fn open_outside(app: &AppHandle, url: &Url) {
    if matches!(url.scheme(), "http" | "https" | "mailto") {
        let _ = app.opener().open_url(url.as_str(), None::<&str>);
    }
}

fn window(app: &AppHandle) -> tauri::Result<()> {
    let (nav, new) = (app.clone(), app.clone());
    let b = WebviewWindowBuilder::new(app, "main", WebviewUrl::default())
        .on_navigation(move |url| {
            let inside = stays_inside(url);
            if !inside {
                open_outside(&nav, url);
            }
            inside
        })
        .on_new_window(move |url, _| {
            open_outside(&new, &url);
            NewWindowResponse::Deny
        });
    #[cfg(desktop)]
    let b = b
        .title("Tofu")
        .inner_size(1280.0, 820.0)
        .min_inner_size(380.0, 480.0)
        .visible(desktop::visible())
        .additional_browser_args(desktop::BROWSER_ARGS);
    b.build()?;
    Ok(())
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    let b = tauri::Builder::default();
    #[cfg(desktop)]
    let b = desktop::builder(b).on_window_event(desktop::on_window_event);
    #[cfg(mobile)]
    let b = b
        .plugin(phone::plugin())
        .plugin(tauri_plugin_barcode_scanner::init());
    b.plugin(
        tauri_plugin_opener::Builder::new()
            .open_js_links_on_click(false)
            .build(),
    )
    .setup(|app| {
        #[cfg(desktop)]
        desktop::setup(app.handle())?;
        window(app.handle())?;
        Ok(())
    })
    .run(tauri::generate_context!())
    .expect("Tofu couldn't start");
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_the_page_and_downloads_stay_inside() {
        let inside = |u: &str| stays_inside(&Url::parse(u).unwrap());
        for u in [
            "http://tauri.localhost/#/settings",
            "http://127.0.0.1:47800/api/v1/open/ABC/notes.txt?download=1",
            "http://localhost:47800/api/v1/open/ABC/notes.txt?download=1",
            "https://pc.tail0000.ts.net/api/v1/open/ABC/notes.txt?download=1",
            "http://127.0.0.1:47800/api/v1/p/preview123/",
            "https://pc.tail0000.ts.net/api/v1/p/preview123/index.html",
        ] {
            assert!(inside(u), "{u}");
        }
        for u in [
            "https://example.com/",
            "http://tauri.localhost.example.com/",
            "http://127.0.0.1:47800/",
            "http://127.0.0.1:47800/api/v1/open/ABC/page.html",
            "https://evil.example/api/v1/open/ABC/x?download=1",
            "https://evilts.net/api/v1/open/ABC/x?download=1",
            "file:///C:/Windows/system.ini",
            "data:text/html,x",
        ] {
            assert!(!inside(u), "{u}");
        }
    }
}
