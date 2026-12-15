use tauri_build::{Attributes, DefaultPermissionRule, InlinedPlugin};

fn main() {
    // The Android app's own commands (src/phone.rs, TofuPlugin.kt).
    let tofu = InlinedPlugin::new()
        // The last two let the page hear the plugin's events.
        .commands(&["opened", "state", "enable", "disable", "register_listener", "remove_listener"])
        .default_permission(DefaultPermissionRule::AllowAllCommands);
    tauri_build::try_build(Attributes::new().plugin("tofu", tofu)).expect("tauri build");
}
