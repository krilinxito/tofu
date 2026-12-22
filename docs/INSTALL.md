# Installing Tofu on a Windows computer

Once per computer that will run agents. A phone needs none of this: it only opens the pairing link.

1. **Programs Tofu uses:** [Git for Windows](https://git-scm.com/download/win) (agents' panes run in Git Bash), the agents themselves (Claude Code,
   Antigravity CLI), and the multiplexer:

   ```powershell
   winget install marlocarlo.psmux
   ```

2. **Tofu:** run `Tofu_<version>_x64-setup.exe`. It doesn't ask for administrator. It isn't signed, so Windows may say "Windows protected your PC": More
   info → Run anyway. Opening the app starts everything else.

3. **Let the agents report what they're doing** (working, needs you, finished). It adds Tofu's hooks to the agents' settings, after a backup:

   ```powershell
   & "$env:LOCALAPPDATA\Programs\Tofu\tofu.exe" integrate
   ```

   Undo it with `integrate --remove`, before uninstalling Tofu.

4. **Reach it from other devices:** with Tailscale signed in to the same account as the others,

   ```powershell
   tailscale serve --bg 47800
   ```

5. **Pair your phone (vanilla PWA — recommended, no APK or ntfy needed):**
   - On your PC, open **Settings → Pair another device → Show pairing code** (or run `tofu pair`).
   - Scan the QR code with your phone's camera to open Tofu in **Chrome (Android)** or **Safari (iOS 16.4+)** over Tailscale.
   - Tofu automatically displays an **Install** prompt to add it to your Home Screen as a full-screen app, followed by a 1-tap **Enable push notifications** prompt (standard encrypted VAPID Web Push — zero `ntfy` setup).
   - *Android/Xiaomi tip:* disable Android **Private DNS** so Tailscale `*.ts.net` names resolve.
   - *Optional native Android APK:* also attached to GitHub Releases if you prefer biometric vault lock; for local USB installs run `.\scripts\install-phone.ps1`.

6. **Optional local MCP server (`tofu mcp`):** give agents direct tool access to project memory (`tofu mem`), the Task Graph (`tofu tasks`), and the async mailbox (`tofu team msg`):

   ```powershell
   claude mcp add tofu -- "$env:LOCALAPPDATA\Programs\Tofu\tofu.exe" mcp
   ```

How to use it from there: [the user manual](MANUAL.md).

Build the installer with `scripts/build-app.sh`; it lands in `app/src-tauri/target/release/bundle/nsis/`.
