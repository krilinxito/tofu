// What only the desktop app does (DESIGN §13.4, ADR 0011): this device's
// daemon, a tray icon, Windows notifications, opening at sign-in and updates.

use crate::{notice, update};
use serde_json::Value;
use std::process::Command;
use tauri::menu::{Menu, MenuItem};
use tauri::tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent};
use tauri::{AppHandle, Builder, Manager, Theme, Window, WindowEvent, Wry};
use tauri_plugin_autostart::{MacosLauncher, ManagerExt};

/// Opens in the tray, for when the user signs in.
pub const HIDDEN: &str = "--hidden";

/// Keeps the page awake while its window is hidden: it decides what to notify.
/// The first flag is Tauri's own default, which this setting replaces.
pub const BROWSER_ARGS: &str = "--disable-features=msWebOOUI,msPdfOOUI,msSmartScreenProtection \
     --disable-background-timer-throttling --disable-backgrounding-occluded-windows \
     --disable-renderer-backgrounding";

/// Opens the system's folder picker, at start if given (ADR 0026). None when
/// the user cancels. Only the path comes back; the daemon checks it as any
/// project folder.
#[tauri::command]
async fn pick_folder(app: AppHandle, start: Option<String>) -> Option<String> {
    use tauri_plugin_dialog::DialogExt;
    tauri::async_runtime::spawn_blocking(move || {
        let mut d = app.dialog().file().set_title("Choose a project folder");
        if let Some(s) = start.filter(|s| !s.is_empty()) {
            d = d.set_directory(s);
        }
        if let Some(w) = app.get_webview_window("main") {
            d = d.set_parent(&w);
        }
        d.blocking_pick_folder()
            .and_then(|p| p.into_path().ok())
            .map(|p| p.display().to_string())
    })
    .await
    .ok()
    .flatten()
}

/// Makes sure this device's daemon runs, and says how to reach it.
#[tauri::command]
async fn local() -> Result<Value, String> {
    tauri::async_runtime::spawn_blocking(|| {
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
    })
    .await
    .map_err(|e| e.to_string())?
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


/// The desktop's plugins and commands.
pub fn builder(b: Builder<Wry>) -> Builder<Wry> {
    use tauri_plugin_window_state::StateFlags;
    // First, so that a second copy ends before doing anything.
    b.plugin(tauri_plugin_single_instance::init(|app, _, _| {
        show_window(app)
    }))
    .plugin(tauri_plugin_autostart::init(
        MacosLauncher::LaunchAgent,
        Some(vec![HIDDEN]),
    ))
    .plugin(
        tauri_plugin_window_state::Builder::new()
            .with_state_flags(StateFlags::SIZE | StateFlags::POSITION | StateFlags::MAXIMIZED)
            .build(),
    )
    .plugin(tauri_plugin_updater::Builder::new().build())
    .plugin(tauri_plugin_dialog::init())
    .invoke_handler(tauri::generate_handler![
        local,
        pick_folder,
        notify,
        clear_notice,
        set_theme,
        autostart,
        set_autostart,
        update::check_update,
        update::install_update
    ])
}

pub fn setup(app: &AppHandle) -> tauri::Result<()> {
    notice::setup(app);
    tray(app)
}

/// Opened at sign-in, it starts in the tray.
pub fn visible() -> bool {
    !std::env::args().any(|a| a == HIDDEN)
}

/// Closing leaves it in the tray, so that notifications still come.
pub fn on_window_event(w: &Window, e: &WindowEvent) {
    if let WindowEvent::CloseRequested { api, .. } = e {
        api.prevent_close();
        let _ = w.hide();
    }
}
