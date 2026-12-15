// The Tofu window on the desktop (DESIGN §13.4, ADR 0011). It shows the web
// client, finds this device's daemon, and adds what a browser can't do: a tray
// icon, Windows notifications and opening at sign-in.
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod notice;

use serde_json::Value;
use std::process::Command;
use tauri::menu::{Menu, MenuItem};
use tauri::tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent};
use tauri::webview::NewWindowResponse;
use tauri::{AppHandle, Manager, Theme, Url, WebviewUrl, WebviewWindowBuilder, WindowEvent};
use tauri_plugin_autostart::{MacosLauncher, ManagerExt};
use tauri_plugin_opener::OpenerExt;

/// Opens in the tray, for when the user signs in.
const HIDDEN: &str = "--hidden";

/// Keeps the page awake while its window is hidden: it decides what to notify.
/// The first flag is Tauri's own default, which this setting replaces.
const BROWSER_ARGS: &str = "--disable-features=msWebOOUI,msPdfOOUI,msSmartScreenProtection \
     --disable-background-timer-throttling --disable-backgrounding-occluded-windows \
     --disable-renderer-backgrounding";

/// Makes sure this device's daemon runs, and says how to reach it.
#[tauri::command(async)]
fn local() -> Result<Value, String> {
    let exe = std::env::current_exe().map_err(|e| e.to_string())?;
    let tofu = exe.with_file_name(if cfg!(windows) { "tofu.exe" } else { "tofu" });
    let mut cmd = Command::new(&tofu);
    cmd.args(["start", "--json"]);
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        cmd.creation_flags(0x0800_0000); // CREATE_NO_WINDOW
    }
    let out = cmd
        .output()
        .map_err(|e| format!("can't run {}: {e}", tofu.display()))?;
    if !out.status.success() {
        let why = String::from_utf8_lossy(&out.stderr);
        return Err(why.trim().trim_start_matches("tofu: ").to_string());
    }
    serde_json::from_slice(&out.stdout).map_err(|e| e.to_string())
}

#[tauri::command]
fn notify(app: AppHandle, session: String, title: String, body: String) -> Result<(), String> {
    notice::show(&app, &session, &title, &body)
}

#[tauri::command]
fn clear_notice(app: AppHandle, session: String) {
    notice::clear(&app, &session);
}

#[tauri::command]
fn set_theme(app: AppHandle, theme: String) {
    app.set_theme(match theme.as_str() {
        "light" => Some(Theme::Light),
        "dark" => Some(Theme::Dark),
        _ => None, // like Windows
    });
}

#[tauri::command]
fn autostart(app: AppHandle) -> Result<bool, String> {
    app.autolaunch().is_enabled().map_err(|e| e.to_string())
}

#[tauri::command]
fn set_autostart(app: AppHandle, on: bool) -> Result<bool, String> {
    let a = app.autolaunch();
    if on { a.enable() } else { a.disable() }.map_err(|e| e.to_string())?;
    autostart(app)
}

pub fn show_window(app: &AppHandle) {
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.unminimize();
        let _ = w.show();
        let _ = w.set_focus();
    }
}

/// The page itself, and downloads of a file the user asked for (ADR 0010).
/// Everything else opens in the browser.
fn stays_inside(url: &Url) -> bool {
    let host = url.host_str().unwrap_or_default();
    let page = match url.scheme() {
        "tauri" => true,
        "http" | "https" => {
            host == "tauri.localhost" || (cfg!(debug_assertions) && host == "localhost")
        }
        _ => false,
    };
    page || is_download(url)
}

fn is_download(url: &Url) -> bool {
    let host = url.host_str().unwrap_or_default();
    let daemon = match url.scheme() {
        "http" => host == "127.0.0.1",
        "https" => host.ends_with(".ts.net"),
        _ => false,
    };
    daemon && url.path().starts_with("/api/v1/open/") && url.query() == Some("download=1")
}

fn open_outside(app: &AppHandle, url: &Url) {
    if matches!(url.scheme(), "http" | "https" | "mailto") {
        let _ = app.opener().open_url(url.as_str(), None::<&str>);
    }
}

fn window(app: &AppHandle, visible: bool) -> tauri::Result<()> {
    let (nav, new) = (app.clone(), app.clone());
    WebviewWindowBuilder::new(app, "main", WebviewUrl::default())
        .title("Tofu")
        .inner_size(1280.0, 820.0)
        .min_inner_size(380.0, 480.0)
        .visible(visible)
        .additional_browser_args(BROWSER_ARGS)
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
        })
        .build()?;
    Ok(())
}

fn tray(app: &AppHandle) -> tauri::Result<()> {
    let open = MenuItem::with_id(app, "open", "Open Tofu", true, None::<&str>)?;
    let quit = MenuItem::with_id(
        app,
        "quit",
        "Quit (agents keep running)",
        true,
        None::<&str>,
    )?;
    TrayIconBuilder::with_id("tofu")
        .icon(app.default_window_icon().expect("bundled icon").clone())
        .tooltip("Tofu")
        .menu(&Menu::with_items(app, &[&open, &quit])?)
        .show_menu_on_left_click(false)
        .on_menu_event(|app, e| match e.id.as_ref() {
            "open" => show_window(app),
            "quit" => app.exit(0),
            _ => {}
        })
        .on_tray_icon_event(|tray, e| {
            if let TrayIconEvent::Click {
                button: MouseButton::Left,
                button_state: MouseButtonState::Up,
                ..
            } = e
            {
                show_window(tray.app_handle());
            }
        })
        .build(app)?;
    Ok(())
}

fn main() {
    use tauri_plugin_window_state::StateFlags;
    tauri::Builder::default()
        // First, so that a second copy ends before doing anything.
        .plugin(tauri_plugin_single_instance::init(|app, _, _| {
            show_window(app)
        }))
        .plugin(tauri_plugin_autostart::init(
            MacosLauncher::LaunchAgent,
            Some(vec![HIDDEN]),
        ))
        .plugin(
            tauri_plugin_opener::Builder::new()
                .open_js_links_on_click(false)
                .build(),
        )
        .plugin(
            tauri_plugin_window_state::Builder::new()
                .with_state_flags(StateFlags::SIZE | StateFlags::POSITION | StateFlags::MAXIMIZED)
                .build(),
        )
        .invoke_handler(tauri::generate_handler![
            local,
            notify,
            clear_notice,
            set_theme,
            autostart,
            set_autostart
        ])
        .setup(|app| {
            notice::setup(app.handle());
            tray(app.handle())?;
            window(app.handle(), !std::env::args().any(|a| a == HIDDEN))?;
            Ok(())
        })
        .on_window_event(|w, e| {
            // Closing leaves it in the tray, so that notifications still come.
            if let WindowEvent::CloseRequested { api, .. } = e {
                api.prevent_close();
                let _ = w.hide();
            }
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
            "https://pc.tail0000.ts.net/api/v1/open/ABC/notes.txt?download=1",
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
