// What only the desktop app can do (app/src-tauri, ADR 0011). In a browser
// `inApp` is false and nothing here is used.
import { invoke, isTauri } from '@tauri-apps/api/core'
import { listen } from '@tauri-apps/api/event'
import type { Notice } from './notices'

export const inApp = isTauri()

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
  /** The user clicked a session's notification. */
  onOpen: (open: (session: string) => void) => listen<string>('open-session', (e) => open(e.payload)),
}
