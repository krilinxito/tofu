# Builds and installs a consistently signed Tofu Android APK over USB via adb.
# Prevents signature mismatch / "app not installed" corruption errors.
param(
  [switch]$CleanUninstall
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$apk = Join-Path $root 'app\src-tauri\gen\android\app\build\outputs\apk\universal\release\app-universal-release.apk'
$keystore = Join-Path $env:USERPROFILE '.android\tofu-release.jks'

if (-not (Test-Path $keystore)) {
  Write-Error "Missing release keystore at $keystore. Keep one consistent keystore so updates never corrupt existing installs."
}

$adb = Get-Command adb -ErrorAction SilentlyContinue
if (-not $adb) {
  Write-Error "adb not found in PATH. Install Android platform-tools or use Tofu's vanilla PWA (Chrome -> Add to Home Screen) instead."
}

Write-Host "Building signed APK via scripts/build-apk.sh..." -ForegroundColor Cyan
bash "$root/scripts/build-apk.sh"
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

if (-not (Test-Path $apk)) {
  Write-Error "Built APK not found at $apk"
}

Write-Host "Checking connected USB device..." -ForegroundColor Cyan
adb devices

if ($CleanUninstall) {
  Write-Host "Removing previous install cleanly..." -ForegroundColor Yellow
  adb uninstall com.krilinxito.tofu 2>$null
}

Write-Host "Installing signed APK..." -ForegroundColor Cyan
adb install -r $apk
if ($LASTEXITCODE -ne 0) {
  Write-Host "Install failed (likely mismatched previous signature). Re-run with -CleanUninstall or switch to the vanilla PWA." -ForegroundColor Yellow
  exit $LASTEXITCODE
}
Write-Host "Done! Tofu installed cleanly." -ForegroundColor Green
