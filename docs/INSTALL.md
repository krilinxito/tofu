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

5. **Pair them.** In Tofu on each computer: Settings → Pair another device → Copy link, and paste it in the other one's Settings → Devices. To see both
   lists everywhere, do it in both directions.

Build the installer with `scripts/build-app.sh`; it lands in `app/src-tauri/target/release/bundle/nsis/`.
