use tauri_build::{Attributes, DefaultPermissionRule, InlinedPlugin};

fn main() {
    // The Android app's own commands (src/phone.rs, TofuPlugin.kt).
    let tofu = InlinedPlugin::new()
        // The last two let the page hear the plugin's events.
        .commands(&[
            "opened",
            "state",
            "enable",
            "disable",
            // The paired devices behind the fingerprint or PIN (ADR 0017).
            "vault_status",
            "vault_save",
            "vault_unlock",
            "vault_confirm",
            "vault_reset",
            // Updates from the GitHub releases (ADR 0020).
            "update_info",
            "open_update",
            "register_listener",
            "remove_listener",
        ])
        .default_permission(DefaultPermissionRule::AllowAllCommands);
    tauri_build::try_build(Attributes::new().plugin("tofu", tofu)).expect("tauri build");
}
