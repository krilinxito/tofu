// What only the apps can do (app/src-tauri): the desktop app (ADR 0011) and
// the Android app (ADR 0014). In a browser both flags are false and nothing
// here is used.
import { addPluginListener, invoke, isTauri } from '@tauri-apps/api/core'
import { listen } from '@tauri-apps/api/event'
import type { Notice } from './notices'

/** The Tofu app on Android. */
export const onPhone = isTauri() && /Android/i.test(navigator.userAgent)
/** The desktop app, with its own daemon. */
export const inApp = isTauri() && !onPhone

/** The app's version and the newest one released ('' when this is it). */
export interface Update {
  current: string
  version: string
  notes?: string
  /** On the phone: where the newer APK is (ADR 0020). */
  url?: string
}

/** This device's daemon, as `tofu start --json` tells it. */
export interface Local {
  url: string
  token: string
  name: string
  version: string
}

export const native = {
  /** Finds this device's daemon, and starts it if it isn't running. */
  local: () => invoke<Local>('local'),
  notify: (n: Notice) => invoke('notify', { ...n }),
  clear: (session: string) => invoke('clear_notice', { session }),
  /** The window's frame follows the theme chosen in Tofu. */
  theme: (theme: 'system' | 'light' | 'dark') => invoke('set_theme', { theme }),
  autostart: () => invoke<boolean>('autostart'),
  setAutostart: (on: boolean) => invoke<boolean>('set_autostart', { on }),
  /** Asks the GitHub releases for a newer app (ADR 0015). */
  checkUpdate: () => invoke<Update>('check_update'),
  /** Installs the newest app and opens it again; agents keep running. */
  installUpdate: () => invoke('install_update'),
  /** The system's folder picker (ADR 0026); null when the user cancels. */
  pickFolder: (start?: string) => invoke<string | null>('pick_folder', { start: start || null }),
  /** The user clicked a session's notification. */
  onOpen: (open: (session: string) => void) => listen<string>('open-session', (e) => open(e.payload)),
}

/** The phone's registration with its push distributor (the ntfy app). */
export interface PushState {
  /** Push distributors installed; 0 = the ntfy app is missing. */
  distributors: number
  distributor: string
  endpoint: string
  key: string
  auth: string
  /** Why registering failed, e.g. NETWORK; '' if it didn't. */
  failed: string
  /** The phone's model, to name it on the computer. */
  name: string
}

/** A session a tapped notification opens. */
export interface Opened {
  device?: string
  session?: string
}

/** What the vault answers (ADR 0017). */
export interface VaultAnswer {
  status: 'ok' | 'cancelled' | 'no_lock' | 'invalidated' | 'failed'
  message?: string
  /** The paired devices as JSON, from unlock. */
  devices?: string
}

/** The paired devices, encrypted with a key that opens only with the
 * fingerprint or the phone's PIN (TofuPlugin.kt, Vault.kt). */
export interface Vault {
  status(): Promise<{ secure: boolean; stored: boolean }>
  /** Encrypts; no prompt. */
  save(data: string): Promise<VaultAnswer>
  /** Prompts and decrypts. Nothing stored: no prompt, `[]`. */
  unlock(): Promise<VaultAnswer>
  /** Prompts only, before showing something sensitive. */
  confirm(): Promise<VaultAnswer>
  /** Forgets the devices and the key. */
  reset(): Promise<VaultAnswer>
}

export const vault: Vault = {
  status: () => invoke('plugin:tofu|vault_status'),
  save: (data) => invoke('plugin:tofu|vault_save', { data }),
  unlock: () => invoke('plugin:tofu|vault_unlock'),
  confirm: () => invoke('plugin:tofu|vault_confirm'),
  reset: () => invoke('plugin:tofu|vault_reset'),
}

export const phone = {
  opened: () => invoke<Opened>('plugin:tofu|opened'),
  state: () => invoke<PushState>('plugin:tofu|state'),
  /** Registers with the distributor; the endpoint comes later, by onPush. */
  enable: () => invoke<PushState>('plugin:tofu|enable'),
  disable: () => invoke<PushState>('plugin:tofu|disable'),
  onPush: (f: (s: PushState) => void) => addPluginListener('tofu', 'push', f),
  onOpen: (f: (o: Opened) => void) => addPluginListener('tofu', 'open', f),
  /** This app's version and GitHub's newest release, as JSON (ADR 0020). */
  updateInfo: () => invoke<{ current: string; release: string }>('plugin:tofu|update_info'),
  /** Opens a release's APK in the browser, which installs it. */
  openUpdate: (url: string) => invoke('plugin:tofu|open_update', { url }),
  /** Reads a QR code with the camera; '' if the user cancelled. */
  async scan(): Promise<string> {
    const qr = await import('@tauri-apps/plugin-barcode-scanner')
    let p = await qr.checkPermissions()
    if (p !== 'granted') p = await qr.requestPermissions()
    if (p !== 'granted') throw new Error('Tofu needs the camera to read the code.')
    const r = await qr.scan({ formats: [qr.Format.QRCode], windowed: false })
    return r?.content ?? ''
  },
}
