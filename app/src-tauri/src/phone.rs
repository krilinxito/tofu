// What only the Android app does (ADR 0014): pairing by QR code, and
// notifications by push. The Kotlin side is in gen/android (TofuPlugin.kt,
// Push.kt); the page calls it as the "tofu" plugin.

use tauri::plugin::{Builder, TauriPlugin};
use tauri::Wry;

pub fn plugin() -> TauriPlugin<Wry> {
    Builder::new("tofu")
        .setup(|_app, _api| {
            #[cfg(target_os = "android")]
            _api.register_android_plugin("dev.krilinxito.tofu", "TofuPlugin")?;
            Ok(())
        })
        .build()
}
