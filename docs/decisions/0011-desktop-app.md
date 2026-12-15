# 0011: The desktop app is the web client plus this device's daemon, in one installer

- **Status:** Accepted (Phase 7; tried on one PC, the laptop test is still to do)
- **Date:** 2026-12-14

## Context

The browser client already joins several devices in one list (ADR 0005). What a browser can't do: start the daemon, pair itself with it, notify while
no tab is open, and live in the tray. The laptop also needs a daemon, and so far that meant building from source.

## Decision

- **One installer** (NSIS, for the current user, no administrator) with the app and `tofu.exe`. It installs in `%LOCALAPPDATA%\Programs\Tofu`:
  Tauri's default, `%LOCALAPPDATA%\Tofu`, is the daemon's data folder, since Windows ignores case.
- **Rust does little:** window, tray, notifications, opening at sign-in. Everything else is in the daemon and the web client, which have tests. The page is
  the bundled web client, so it opens even when no daemon answers and can say why.
- **The app asks the daemon's own program:** `tofu start --json` starts the daemon if nothing listens, and prints its address and token. The app never reads
  Tofu's files, and the CLI gets `tofu start` and `tofu stop`.
- **The daemon outlives the app.** Closing the window hides it in the tray, and Quit ends only the app: the phone still needs the daemon, and agents
  belong to the multiplexer anyway. `POST /stop` (bearer, and only from this device) ends the daemon, so that the installer can replace it.
- **Other computers** are found by the daemon (`GET /peers`), not by the app as the first spec said: the browser gets them too. It lists the same
  user's machines from `tailscale status` and asks each one, without a token, whether Tofu is there. Finding is not pairing: that still takes the link, so
  S2 keeps its meaning.
- **Windows notifications** are decided in the web client from all paired devices' sessions, with rules like the phone's (ADR 0009): a state has to last
  3 s, one per session, taken back when nothing is waiting. They differ where a desktop differs: any finished turn of 30 s or more, names are
  shown, and nothing is said while Tofu is the window in front. On by default, because nothing leaves the computer.
- **The page is confined.** CSP (S9); one capability: hearing events. Links open in the browser; only the page itself and downloads (ADR 0010) may
  navigate the window. The API accepts the app's origin, `http://tauri.localhost`, which no website can have.

## Alternatives

- Showing `http://127.0.0.1:47800` in the window: less to build, but a blank page when the daemon is down.
- The daemon as a Windows service: it would run as another user, without the user's agents, Git Bash or logins.
- Pairing automatically with devices of the same Tailscale user: any program on one of them could then control all the others.

## Consequences

- The installer isn't signed, so Windows SmartScreen warns the first time.
- If the app isn't open, not even in the tray, there are no Windows notifications. "Open when you sign in" is off until the user turns it on.
- Notifications on Linux and macOS are still to do; the rest of the app isn't tried there either.
