# 0015: The desktop app updates itself from the GitHub releases

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

Every change meant building the installer by hand and running it on each computer. The user wants an option in the app that updates it, with the
repo on GitHub.

## Decision

- **The repo is public** (`github.com/krilinxito/tofu`), so the app downloads releases without a token. Before it was pushed the code was checked for
  secrets and personal data, and the commits' author email was changed to the GitHub noreply address.
- **Tauri's updater** (`tauri-plugin-updater`, desktop only) reads `latest.json` from the newest release
  (`releases/latest/download/latest.json`) and installs the NSIS installer it names, in passive mode, then opens Tofu again.
- **Updates are signed.** The installer's minisign signature is checked against the public key in `tauri.conf.json`. The private key stays on the
  user's computer (`~/.tauri/tofu.key`, never in the repo or on GitHub); without it no one can publish an update the app accepts, even with the repo.
  If it is lost, the next version ships with a new key and is installed by hand once.
- **Releases are made on the user's computer** with `scripts/release.sh`: it builds the signed installer, writes `latest.json`, pushes `main` and
  creates the release `v<version>` with `gh`. No CI, so the key never leaves the computer.
- **The page only asks.** Two Rust commands, `check_update` and `install_update`; the page can't choose where updates come from. It looks 15 s after
  opening and every 6 hours, says so in a toast when there is a new version, and Settings → This app installs it.
- **Agents keep running.** The installer replaces the app and the daemon; agents belong to the multiplexer (rule 3).

## Alternatives

- **Private repo with a token in the app:** anyone with the app could read the token. Rejected.
- **Private code, public releases repo:** one more step per release for little gain in a personal tool. Can be done later by changing the endpoint.
- **GitHub Actions builds:** the signing key would live in GitHub's secrets, and Windows builds there are slow; not needed for one user.

## Not yet

- The Android app is updated by installing the new APK (Tauri's updater is desktop only).

## Update (2026-12-29): updating while agents use Tofu's tools
Coding agents keep `tofu mcp` (ADR 0036) running from the installed `tofu.exe`. The installer stops only the daemon, so with an agent open it
couldn't replace the file: the app was updated and the daemon was not. It now renames a `tofu.exe` in use to `tofu.exe.old<n>` and installs the
new one. Agents keep the old one until they close, and the next update deletes it.
