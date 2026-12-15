// Updates of the desktop app from its GitHub releases (ADR 0015). The
// updater reads latest.json from the newest release, checks the installer's
// signature against the public key in tauri.conf.json, and runs it. The page
// only asks; it never chooses where updates come from.

use serde_json::{json, Value};
use tauri::AppHandle;
use tauri_plugin_updater::UpdaterExt;

/// The version running and the newest one released ("" when this is it).
#[tauri::command]
pub async fn check_update(app: AppHandle) -> Result<Value, String> {
    let current = app.package_info().version.to_string();
    let found = app
        .updater()
        .map_err(|e| e.to_string())?
        .check()
        .await
        .map_err(|e| e.to_string())?;
    Ok(match found {
        Some(u) => {
            json!({ "current": current, "version": u.version, "notes": u.body.unwrap_or_default() })
        }
        None => json!({ "current": current, "version": "" }),
    })
}

/// Downloads and installs the newest version, then opens it. The daemon is
/// replaced with the app; agents keep running in the multiplexer.
#[tauri::command]
pub async fn install_update(app: AppHandle) -> Result<(), String> {
    let found = app
        .updater()
        .map_err(|e| e.to_string())?
        .check()
        .await
        .map_err(|e| e.to_string())?;
    let Some(u) = found else {
        return Err("Tofu is up to date".into());
    };
    u.download_and_install(|_, _| {}, || {})
        .await
        .map_err(|e| e.to_string())?;
    app.restart()
}
