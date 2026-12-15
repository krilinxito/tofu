// Windows notifications. One per session: a new one replaces the last, and it
// goes away when nothing in that session is waiting any more.
#[cfg(windows)]
pub use win::*;

#[cfg(not(windows))]
pub use other::*;

#[cfg(windows)]
mod win {
    use crate::desktop::show_window;
    use tauri::{AppHandle, Emitter};
    use windows::core::{Result, HSTRING};
    use windows::Data::Xml::Dom::XmlDocument;
    use windows::Foundation::TypedEventHandler;
    use windows::UI::Notifications::{ToastNotification, ToastNotificationManager};

    const GROUP: &str = "sessions";
    const LAYOUT: &str = "<toast><visual><binding template=\"ToastGeneric\"><text/><text/></binding></visual></toast>";

    fn app_id(app: &AppHandle) -> HSTRING {
        HSTRING::from(&app.config().identifier)
    }

    /// Nothing from before is still true.
    pub fn setup(app: &AppHandle) {
        let _ = ToastNotificationManager::History().and_then(|h| h.ClearWithId(&app_id(app)));
    }

    pub fn show(
        app: &AppHandle,
        session: &str,
        title: &str,
        body: &str,
    ) -> std::result::Result<(), String> {
        try_show(app, session, title, body).map_err(|e| e.message())
    }

    fn try_show(app: &AppHandle, session: &str, title: &str, body: &str) -> Result<()> {
        let xml = XmlDocument::new()?;
        xml.LoadXml(&HSTRING::from(LAYOUT))?;
        let lines = xml.GetElementsByTagName(&HSTRING::from("text"))?;
        for (i, s) in [title, body].into_iter().enumerate() {
            // As text, so that nothing in a title is taken for markup.
            lines.Item(i as u32)?.SetInnerText(&HSTRING::from(s))?;
        }
        let toast = ToastNotification::CreateToastNotification(&xml)?;
        toast.SetTag(&HSTRING::from(session))?;
        toast.SetGroup(&HSTRING::from(GROUP))?;
        let (handle, id) = (app.clone(), session.to_string());
        toast.Activated(&TypedEventHandler::new(move |_, _| {
            show_window(&handle);
            let _ = handle.emit("open-session", &id);
            Ok(())
        }))?;
        ToastNotificationManager::CreateToastNotifierWithId(&app_id(app))?.Show(&toast)
    }

    pub fn clear(app: &AppHandle, session: &str) {
        let (tag, group) = (HSTRING::from(session), HSTRING::from(GROUP));
        let _ = ToastNotificationManager::History()
            .and_then(|h| h.RemoveGroupedTagWithId(&tag, &group, &app_id(app)));
    }
}

/// Linux and macOS: not yet.
#[cfg(not(windows))]
mod other {
    use tauri::AppHandle;

    pub fn setup(_: &AppHandle) {}

    pub fn show(_: &AppHandle, _: &str, _: &str, _: &str) -> Result<(), String> {
        Err("notifications only work on Windows for now".into())
    }

    pub fn clear(_: &AppHandle, _: &str) {}
}
