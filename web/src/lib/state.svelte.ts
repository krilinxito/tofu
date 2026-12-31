import { watchActivity } from './alerts'
import { dueEnds, isPending, loadPending, savePending, type PendingEnd } from './away'
import { ApiError, Daemon, redeem, type Paired } from './api'
import { applyEvent, EventStream, type Watch } from './events'
import { openVault, Relock, RELOCK_MS, type Locked } from './lock'
import {
  clearPinVault,
  disablePinVault,
  hasPinVault,
  saveToPinVault,
  setupPinVault,
  unlockPinVault,
  type UnlockedPinVault,
} from './pinVault'
import { deviceLabel, KEY as PAIRED_KEY, loadPaired, parseFragment, savePaired, upsert, type Invite } from './pairing'
import type { Mood } from './mood'
import { inApp, native, onPhone, phone, vault, type Opened, type Update } from './native'
import { Push } from './push.svelte'
import { webPush } from './webPush.svelte'
import { Notices, oldNews } from './notices'
import { pickUpdate } from './update'
import { nextInboxTarget } from './inboxSidebar'
import { RemoteRelaySupervisor } from './relay'
import { remember } from './tabs'
import { fromHash, toHash, type Route } from './route'
import { hasReader, sortSessions, type DeviceSession } from './sessions'
import type { DeviceInfo, Member, Project, Session } from './types'

export interface Dev {
  url: string
  name: string
  api: Daemon
  online: boolean | null // null = not checked yet
  error: string
  info: DeviceInfo | null
  sessions: DeviceSession[]
  projects: Project[] | null
  live: boolean // changes arrive over /events, so there's no need to poll
  seenAt: number // when it last answered, unix ms (0 = never)
}

export type { Route }

/** How an agent is shown (DESIGN §9.6). */
export type View = 'reader' | 'terminal'

export type Theme = 'system' | 'light' | 'dark'

const POLL_MS = 3000 // only for devices whose event stream is down
const UPDATE_MS = 6 * 3600_000 // how often the apps ask for a newer version
const RELOCK_CHECK_MS = RELOCK_MS + 1000

function makeDev(p: Paired): Dev {
  return { url: p.url, name: p.name, api: new Daemon(p), online: null, error: '', info: null, sessions: [], projects: null, live: false, seenAt: 0 }
}

class App {
  devices = $state<Dev[]>([])
  #route = $state<Route>({ name: 'home' })
  get route(): Route {
    return this.#route
  }
  /** Navigating pushes a history entry, so the phone's back button works. */
  set route(r: Route) {
    this.#route = r
    const h = toHash(r)
    if (h !== location.hash) history.pushState(null, '', h || location.pathname + location.search)
  }
  sheet = $state<null | 'new'>(null)
  /** Global Quick Switcher modal (Ctrl+K). */
  switcher = $state(false)
  /** Where the New session sheet starts: a device and project, or a cloned session config. */
  newIn = $state<{
    device: string
    project: string
    mode?: 'solo' | 'orchestra'
    agents?: { kind: string; model?: string; effort?: string }[]
    team?: { members: Member[]; claude_auto?: boolean; plan_first?: boolean; blueprint?: string; max_review_loops?: number }
  } | null>(null)
  newSession(at: { device: string; project: string } | null = null) {
    this.newIn = at
    this.sheet = 'new'
  }
  /** Opens New session pre-filled with a session's project and agent/team setup. */
  cloneSession(device: string, s: Session) {
    if (s.team) {
      this.newIn = {
        device,
        project: s.project,
        mode: 'orchestra',
        team: {
          members: s.team.members.map(({ brief: _b, ...m }) => ({ ...m })),
          claude_auto: !!s.team.claude_auto,
          plan_first: !!s.team.plan_first,
          blueprint: s.team.blueprint ?? '',
          max_review_loops: s.team.max_review_loops,
        },
      }
    } else {
      const seen = new Set<string>()
      const agents: { kind: string; model?: string; effort?: string }[] = []
      for (const a of s.agents) {
        if (seen.has(a.kind)) continue
        seen.add(a.kind)
        agents.push({ kind: a.kind, model: a.model, effort: a.effort })
      }
      this.newIn = { device, project: s.project, mode: 'solo', agents }
    }
    this.sheet = 'new'
  }
  theme = $state<Theme>((localStorage.getItem('tofu.theme') as Theme) || 'system')
  /** Bumped on visibility/online changes so terminals reconnect. */
  wake = $state(0)
  /** The page is in the background. */
  hidden = $state(document.hidden)
  /** Phone-sized layout (DESIGN §13.2). */
  narrow = $state(matchMedia('(max-width: 760px)').matches)

  /** What the user chose per agent; the chat unless they ask for the terminal. */
  views = $state<Record<string, View>>({})
  view(a: { id: string; kind: string; runtime?: string }): View {
    if (a.runtime === 'acp') return 'reader' // ACP agents have no PTY terminal
    if (!hasReader(a)) return 'terminal' // shell, PTY opencode/codex run directly in terminal
    return this.views[a.id] ?? 'reader'
  }

  sessions = $derived(sortSessions(this.devices.flatMap((d) => d.sessions)))

  /** A short confirmation with the cat's face (Toast.svelte). */
  toast = $state<{ text: string; mood: Mood; id: number } | null>(null)

  /** The desktop app's own daemon, '' in a browser or until it answers. */
  localURL = $state('')
  /** Why this device's daemon can't be used, '' if it can. */
  localError = $state('')
  /** Windows notifications, in the desktop app. */
  notices = $state(inApp && localStorage.getItem('tofu.notices') !== 'off')

  /** What the app knows about its updates (ADR 0015, ADR 0020); null until it asks. */
  update = $state<Update | null>(null)

  /** Notifications by push, in the Android app. */
  push = onPhone ? new Push(() => this.devices.map((d) => d.api)) : null

  /** Browser / PWA PIN encryption vault is active on this device (ADR 0034). */
  pinEnabled = $state(!onPhone && !inApp && hasPinVault())
  /** App is locked (Android biometric vault or Browser/PWA PIN vault): no devices, nothing shown. null = open. */
  locked = $state<Locked | null>(
    onPhone ? { reason: 'locked', message: '' } : !inApp && hasPinVault() ? { reason: 'pin', message: '' } : null,
  )
  /** The fingerprint or PIN prompt is up. */
  unlocking = $state(false)
  #relock = new Relock()
  #relockTimer = 0
  /** Unlocked in-memory AES key for browser/PWA PIN vault saves; wiped on lock(). */
  #pinVault: Pick<UnlockedPinVault, 'key' | 'salt' | 'iter'> | null = null
  /** A pairing link opened while PIN-locked: redeemed right after unlocking. */
  #pendingInvite: Invite | null = null
  /** A notification tapped while locked: opened after unlocking. */
  #pendingOpen: Opened | null = null
  #saving: Promise<unknown> = Promise.resolve()
  #vaultEpoch = 0

  #timer = 0
  #noticeTimer = 0
  #toastTimer = 0
  #busy = new Set<string>()
  #streams = new Map<string, EventStream>()
  #onfile = new Map<string, (path: string) => void>()
  #relay = new RemoteRelaySupervisor()
  #autoRemote = new Map<string, boolean>()
  #autoRemoteLoaded = new Set<string>()

  start() {
    // On the phone (or a PIN-locked browser/PWA) the devices stay encrypted until unlocked.
    const pinLocked = !onPhone && !inApp && hasPinVault()
    this.pinEnabled = pinLocked
    if (pinLocked) this.locked = { reason: 'pin', message: '' }
    let paired = onPhone || pinLocked ? [] : loadPaired()
    const f = onPhone ? null : parseFragment(location.hash)
    if (f) {
      // The daemon that served this page: its origin is its API address.
      history.replaceState(null, '', location.pathname + location.search)
      if (pinLocked) {
        this.#pendingInvite = { url: location.origin, code: f.code, token: f.token, name: f.name || location.hostname }
      } else if (f.token) {
        paired = upsert(paired, { url: location.origin, token: f.token, name: f.name })
        savePaired(paired)
        this.notify(`Paired with ${f.name || location.hostname}`, 'wink')
      }
    }
    this.#route = fromHash(location.hash)
    const syncRoute = () => {
      // A pairing link opened where Tofu already is only changes the hash: start over with it.
      if (!onPhone && parseFragment(location.hash)) location.reload()
      else this.#route = fromHash(location.hash)
    }
    window.addEventListener('popstate', syncRoute)
    window.addEventListener('hashchange', syncRoute)
    if (!onPhone && !inApp && 'serviceWorker' in navigator) {
      navigator.serviceWorker.addEventListener('message', (ev) => {
        const msg = ev.data as { type?: string; device?: string; session?: string } | null
        if (!msg || msg.type !== 'tofu.open') return
        const o: Opened = { device: msg.device || '', session: msg.session || '' }
        if (!o.device || !o.session) return
        if (this.locked) this.#pendingOpen = o
        else this.#open(o)
      })
      // The daemon can't take a browser's notifications back (it may not push
      // silently), so what was answered elsewhere is cleared from here.
      window.setInterval(() => !document.hidden && this.#clearOldNews().catch(() => {}), 3000)
    }
    this.devices = paired.map(makeDev)
    this.applyTheme()
    if (inApp) this.#startApp()
    if (onPhone) this.#startPhone()
    if (!this.locked) {
      this.refresh()
      this.devices.forEach((d) => this.#listen(d))
    }
    this.#timer = window.setInterval(() => !document.hidden && !this.locked && this.refresh(true), POLL_MS)
    document.addEventListener('visibilitychange', () => {
      this.hidden = document.hidden
      if (onPhone || this.pinEnabled) this.#phoneVisibility()
      if (!document.hidden && !this.locked) this.wakeUp()
    })
    window.addEventListener('online', () => !this.locked && this.wakeUp())
    watchActivity(window, () => this.#streams.forEach((s) => s.active()))
    const mq = matchMedia('(max-width: 760px)')
    mq.addEventListener('change', () => (this.narrow = mq.matches))
    if (!pinLocked && f?.code) {
      const name = f.name || location.hostname
      this.pair({ url: location.origin, code: f.code, name }).catch((e) =>
        this.notify(`Couldn't pair with ${name}: ${e instanceof Error ? e.message : e}`, 'grumpy'),
      )
    }
  }

  async #clearOldNews() {
    const reg = await navigator.serviceWorker.getRegistration()
    const live = this.devices.filter((d) => d.live).flatMap((d) => d.sessions)
    for (const n of oldNews((await reg?.getNotifications()) ?? [], live)) n.close()
  }

  #startApp() {
    this.connectLocal()
    const notices = new Notices()
    // Looks even when they are off, so that turning them on tells nothing old.
    this.#noticeTimer = window.setInterval(() => {
      const ready = this.devices.filter((d) => d.live)
      const watching = !document.hidden && document.hasFocus()
      const { show, clear } = notices.look(ready.flatMap((d) => d.sessions), ready, Date.now(), watching)
      clear.forEach((id) => native.clear(id).catch(() => {}))
      if (this.notices) show.forEach((n) => native.notify(n).catch(() => {}))
    }, 1000)
    // Soon after opening, and then a few times a day.
    window.setTimeout(() => this.checkUpdate(true), 15_000)
    window.setInterval(() => this.checkUpdate(true), UPDATE_MS)
    native.onOpen((id) => {
      const s = this.devices.flatMap((d) => d.sessions).find((x) => x.id === id)
      if (s) this.route = { name: 'session', device: s.device, id }
    })
  }

  /** Asks for a newer app; quietly, it only speaks when there is one. */
  async checkUpdate(quiet = false) {
    try {
      const was = this.update?.version
      if (onPhone) {
        const r = await phone.updateInfo()
        this.update = pickUpdate(r.release, r.current)
      } else this.update = await native.checkUpdate()
      if (quiet && this.update.version && this.update.version !== was) {
        this.notify(`Tofu ${this.update.version} is ${onPhone ? 'out' : 'ready'}. Update it in Settings`, 'happy')
      }
    } catch (e) {
      if (!quiet) throw e
    }
  }

  #startPhone() {
    const open = (o: Opened) => {
      // Tapped while locked: it opens once the user has unlocked.
      if (this.locked) this.#pendingOpen = o
      else this.#open(o)
    }
    phone.opened().then(open, () => {})
    phone.onOpen(open).catch(() => {})
    // Soon after opening, and then a few times a day (ADR 0020).
    window.setTimeout(() => this.checkUpdate(true), 15_000)
    window.setInterval(() => this.checkUpdate(true), UPDATE_MS)
    this.push?.start().catch(() => {})
    this.unlock()
  }

  #open(o: Opened) {
    if (o.device && o.session && this.dev(o.device)) this.route = { name: 'session', device: o.device, id: o.session }
  }

  /** Asks for the fingerprint or PIN and opens the paired devices. */
  async unlock() {
    if (!onPhone || !this.locked || this.unlocking) return
    this.unlocking = true
    this.#relock.busy = true
    let r: Awaited<ReturnType<typeof openVault>>
    try {
      r = await openVault(vault, localStorage)
    } catch (e) {
      r = { reason: 'failed', message: String(e) }
    } finally {
      this.unlocking = false
      this.#relock.busy = false
      this.#relock.reset()
    }
    if (!Array.isArray(r)) {
      this.locked = r
      return
    }
    this.locked = null
    this.devices = r.map(makeDev)
    this.devices.forEach((d) => this.#listen(d))
    this.refresh()
    this.push?.sync()
    const o = this.#pendingOpen
    this.#pendingOpen = null
    if (o) this.#open(o)
  }

  /** Unlocks the browser/PWA AES-256 PIN vault and connects to paired devices (ADR 0034). */
  async unlockPin(pin: string): Promise<boolean> {
    if (onPhone || inApp || this.locked?.reason !== 'pin' || this.unlocking) return false
    this.unlocking = true
    try {
      const opened = await unlockPinVault(pin, localStorage)
      this.#pinVault = { key: opened.key, salt: opened.salt, iter: opened.iter }
      this.pinEnabled = true
      this.locked = null
      this.#relock.reset()
      this.devices = opened.devices.map(makeDev)
      this.devices.forEach((d) => this.#listen(d))
      this.refresh()
      const inv = this.#pendingInvite
      this.#pendingInvite = null
      if (inv) {
        this.pair(inv).catch((e) =>
          this.notify(`Couldn't pair with ${inv.name || inv.url}: ${e instanceof Error ? e.message : e}`, 'grumpy'),
        )
      }
      const o = this.#pendingOpen
      this.#pendingOpen = null
      if (o) this.#open(o)
      return true
    } catch (e) {
      if (e instanceof Error && e.message === 'wrong_pin') return false
      throw e
    } finally {
      this.unlocking = false
    }
  }

  /** Encrypts paired devices with a new PIN and removes plaintext storage. */
  async enablePin(pin: string) {
    if (onPhone || inApp) return
    await this.#saving
    this.#vaultEpoch++
    const opened = await setupPinVault(pin, this.paired(), localStorage)
    this.#pinVault = { key: opened.key, salt: opened.salt, iter: opened.iter }
    this.pinEnabled = true
    this.#relock.reset()
    this.notify('App PIN enabled — keys encrypted on this device', 'happy')
  }

  /** Verifies current PIN and re-encrypts paired devices under a new PIN. */
  async changePin(currentPin: string, newPin: string) {
    if (onPhone || inApp) return
    await this.#saving
    await unlockPinVault(currentPin, localStorage)
    this.#vaultEpoch++
    const opened = await setupPinVault(newPin, this.paired(), localStorage)
    this.#pinVault = { key: opened.key, salt: opened.salt, iter: opened.iter }
    this.pinEnabled = true
    this.notify('App PIN updated', 'happy')
  }

  /** Verifies current PIN, restores plaintext localStorage, and turns off PIN lock. */
  async removePin(currentPin: string) {
    if (onPhone || inApp) return
    await this.#saving
    this.#vaultEpoch++
    await disablePinVault(currentPin, localStorage)
    this.#pinVault = null
    this.pinEnabled = false
    this.#relock.reset()
    this.notify('App PIN removed', 'loaf')
  }

  /** Wipes the PIN vault and opens Settings so the user can pair again. */
  resetPinVault() {
    this.#vaultEpoch++
    clearPinVault(localStorage)
    localStorage.removeItem(PAIRED_KEY)
    localStorage.removeItem('tofu.pin_throttle')
    this.#pinVault = null
    this.#pendingInvite = null
    this.#pendingOpen = null
    this.pinEnabled = false
    this.locked = null
    this.devices = []
    this.route = { name: 'settings' }
  }

  /** Locks: forgets the tokens, closes every connection and hides everything.
   * Agents keep running; only this device's view of them goes. */
  lock() {
    if ((!onPhone && !(this.pinEnabled && !inApp)) || this.locked) return
    this.#streams.forEach((s) => s.stop())
    this.#streams.clear()
    this.#onfile.clear()
    this.#pinVault = null
    this.devices = []
    this.sheet = null
    this.switcher = false
    this.locked = { reason: onPhone ? 'locked' : 'pin', message: '' }
  }

  /** "Pair again" after the key was lost: an empty, open app. */
  startOver() {
    if (this.locked?.reason !== 'invalidated' && this.locked?.reason !== 'failed') return
    vault.reset().catch(() => {})
    localStorage.removeItem(PAIRED_KEY)
    this.locked = null
    this.devices = []
    this.route = { name: 'settings' }
  }

  #phoneVisibility() {
    clearTimeout(this.#relockTimer)
    const now = Date.now()
    if (document.hidden) {
      this.#relock.hide(now)
      // Timers may sleep in the background; coming back checks too.
      this.#relockTimer = window.setTimeout(() => this.#relock.due(Date.now()) && this.lock(), RELOCK_CHECK_MS)
      return
    }
    // Back after a while: lock and ask. A prompt the user cancelled isn't
    // asked again by itself (the prompt may hide the page); they tap Unlock.
    if (this.#relock.show(now)) {
      this.lock()
      if (onPhone) this.unlock()
    } else if (onPhone && this.locked?.reason === 'no_lock') this.unlock() // maybe they set one now
  }

  /** Saves the paired devices: in the Android vault on phone app, in the
   * AES-256 PIN vault when PIN lock is enabled, or in localStorage elsewhere. */
  #store(list: Paired[]) {
    if (onPhone) {
      if (this.locked) return
      const data = JSON.stringify(list)
      this.#saving = this.#saving
        .then(() => vault.save(data))
        .then(
          (r) => r.status !== 'ok' && this.notify(r.status === 'no_lock' ? 'Turn on a screen lock to keep devices' : `Couldn't save the devices: ${r.message}`, 'grumpy'),
          (e) => this.notify(`Couldn't save the devices: ${e}`, 'grumpy'),
        )
      return
    }
    if (this.pinEnabled && !inApp) {
      if (this.locked || !this.#pinVault) return
      const key = this.#pinVault
      const epoch = this.#vaultEpoch
      const copy = list.slice()
      this.#saving = this.#saving
        .then(() => {
          if (epoch !== this.#vaultEpoch) return
          return saveToPinVault(copy, key, localStorage)
        })
        .catch((e) => this.notify(`Couldn't save encrypted devices: ${e}`, 'grumpy'))
      return
    }
    savePaired(list)
  }

  /** Pairs the desktop app with this device's daemon, starting it if needed. */
  async connectLocal() {
    this.localError = ''
    try {
      const l = await native.local()
      this.localURL = l.url
      const known = this.dev(l.url)
      if (known?.api.dev.token !== l.token) this.#use({ url: l.url, token: l.token, name: l.name }, true)
      this.refresh()
    } catch (e) {
      this.localError = String(e)
    }
  }

  isLocal(url: string) {
    return url === (inApp ? this.localURL : location.origin)
  }

  setNotices(on: boolean) {
    this.notices = on
    localStorage.setItem('tofu.notices', on ? 'on' : 'off')
  }

  wakeUp() {
    this.wake++
    this.refresh()
    // A phone's sockets die silently in the background.
    this.#streams.forEach((s) => s.restart())
  }

  /** Follows a device's changes as they happen (DESIGN §11.2). */
  #listen(d: Dev) {
    this.#streams.get(d.url)?.stop()
    const url = d.url
    // Look the device up each time: `d` may not be the reactive copy.
    this.#streams.set(
      url,
      new EventStream(d.api, {
        event: (e) => {
          const dev = this.dev(url)
          if (!dev) return
          if (e.type === 'file.changed') return this.#onfile.get(url)?.(e.path ?? '')
          dev.sessions = applyEvent(dev.sessions, e, url)
          dev.online = true
          dev.error = ''
          dev.live = true
          dev.seenAt = Date.now()
          if (e.type === 'snapshot') {
            this.#endPending(dev)
            this.#loadAutoRemote(dev)
          }
          this.#tickRelay()
        },
        down: () => {
          const dev = this.dev(url)
          if (dev) dev.live = false
        },
      }),
    )
  }

  /** Reports changes of the files on screen until told otherwise. */
  watchFiles(url: string, w: Watch | null, changed?: (path: string) => void) {
    if (changed) this.#onfile.set(url, changed)
    else this.#onfile.delete(url)
    this.#streams.get(url)?.watch(w)
  }

  dev(url: string | undefined): Dev | undefined {
    return this.devices.find((d) => d.url === url)
  }

  session(device: string, id: string): DeviceSession | undefined {
    // Accepts the full id or the CLI's short form (its last 6 characters).
    const ref = id.toLowerCase()
    return this.dev(device)?.sessions.find((s) => s.id === id || (ref.length >= 6 && s.id.toLowerCase().endsWith(ref)))
  }

  async refresh(onlyStale = false) {
    await Promise.all(this.devices.filter((d) => !onlyStale || !d.live || !d.info).map((d) => this.refreshDev(d)))
  }

  /** Clears "finished" marks on a session the user has on screen. */
  async seen(device: string, id: string) {
    try {
      await this.dev(device)?.api.seen(id)
    } catch {
      /* offline: the mark stays until the next visit */
    }
  }

  async refreshDev(d: Dev) {
    if (this.#busy.has(d.url)) return
    this.#busy.add(d.url)
    const ctl = new AbortController()
    const t = setTimeout(() => ctl.abort(), 8000)
    try {
      if (!d.info) {
        d.info = await d.api.device(ctl.signal)
        if (d.info.name && d.info.name !== d.name) this.rename(d, d.info.name)
      }
      const xs = await d.api.sessions(ctl.signal)
      d.sessions = xs.map((s) => ({ ...s, device: d.url }))
      d.online = true
      d.error = ''
      d.seenAt = Date.now()
      this.#endPending(d)
      this.#loadAutoRemote(d)
      this.#tickRelay()
    } catch (e) {
      d.online = false
      d.error =
        e instanceof ApiError && e.code === 'pair_again'
          ? 'Paired the old way: pair this device again'
          : e instanceof ApiError && e.status === 401
            ? 'Token rejected: pair again'
            : 'Unreachable'
      d.info = e instanceof ApiError ? d.info : null
    } finally {
      clearTimeout(t)
      this.#busy.delete(d.url)
    }
  }

  // --- a computer that doesn't answer (DESIGN §13.3) ---

  /** Sessions to end once their computer answers again, kept on this client. */
  pendingEnds = $state<PendingEnd[]>(loadPending())
  #ending = new Set<string>()

  endWhenBack(device: string, id: string, on = true) {
    const rest = this.pendingEnds.filter((x) => !(x.device === device && x.id === id))
    this.pendingEnds = on ? [...rest, { device, id, at: Date.now() }] : rest
    savePending(this.pendingEnds)
  }
  willEnd(device: string, id: string) {
    return isPending(this.pendingEnds, device, id)
  }
  /** Leaves this client's lists until the computer reports it again. */
  hideHere(device: string, id: string) {
    const d = this.dev(device)
    if (d) d.sessions = d.sessions.filter((s) => s.id !== id)
  }
  /** Tries the computer again now, instead of at the next poll. */
  async retry(device: string) {
    const d = this.dev(device)
    if (!d) return
    this.#streams.get(d.url)?.restart()
    await this.refreshDev(d)
  }
  async #endPending(d: Dev) {
    const { end, drop } = dueEnds(this.pendingEnds, d.url, d.sessions)
    for (const id of drop) this.endWhenBack(d.url, id, false)
    for (const id of end) {
      const key = `${d.url} ${id}`
      if (this.#ending.has(key)) continue
      this.#ending.add(key)
      try {
        await d.api.endSession(id)
        this.endWhenBack(d.url, id, false)
        this.notify(`${d.name} is back: ended the session you asked to end`, 'sleepy')
      } catch {
        /* it went away again: next time */
      } finally {
        this.#ending.delete(key)
      }
    }
  }

  /** Updates the cached client-side auto-remote dispatch setting for a device. */
  setAutoRemoteDispatch(url: string, enabled: boolean) {
    this.#autoRemote.set(url, enabled)
    this.#autoRemoteLoaded.add(url)
    if (enabled) this.#tickRelay()
  }

  #loadAutoRemote(d: Dev) {
    if (this.#autoRemoteLoaded.has(d.url) || d.online === false) return
    this.#autoRemoteLoaded.add(d.url)
    d.api
      .settings()
      .then((s) => {
        this.#autoRemote.set(d.url, !!s.teams?.auto_remote_dispatch)
        if (s.teams?.auto_remote_dispatch) this.#tickRelay()
      })
      .catch(() => {
        this.#autoRemoteLoaded.delete(d.url)
      })
  }

  #tickRelay() {
    if (this.locked || this.devices.length < 2) return
    this.#relay.tick(
      this.devices,
      (url) => !!this.#autoRemote.get(url),
      {
        onDispatched: (src, dst, h) => {
          this.refreshDev(src)
          this.refreshDev(dst)
          this.notify(`Auto-dispatched ${h.role} to ${dst.name}`, 'happy')
        },
        onCompleted: (src, dst, h) => {
          this.refreshDev(src)
          this.notify(`Synced ${h.role} reply from ${dst.name}`, 'happy')
        },
      },
    )
  }

  /** Updates DB-synced Inbox triage state (pinned, snoozed_until, settled) for a session. */
  async triageSession(
    deviceUrl: string,
    sessionId: string,
    patch: { pinned?: boolean; snoozed_until?: number; settled?: boolean },
  ) {
    const d = this.dev(deviceUrl)
    if (!d) return
    const updated = await d.api.triageSession(sessionId, patch)
    d.sessions = d.sessions.map((x) => (x.id === updated.id ? { ...updated, device: d.url } : x))
    return updated
  }

  /** Jumps to the next (dir=1) or previous (dir=-1) actionable inbox item across all devices. */
  jumpInbox(dir: 1 | -1 = 1, excludeCurrent = false, currentAgentId?: string): boolean {
    const current =
      this.route.name === 'session'
        ? { device: this.route.device, session: this.route.id, agent: currentAgentId }
        : undefined
    const target = nextInboxTarget(this.devices, current, dir, excludeCurrent)
    if (!target) return false
    if (target.agent) remember(target.device, target.session, target.agent)
    this.route = { name: 'session', device: target.device, id: target.session }
    return true
  }

  async loadProjects(d: Dev, force = false) {
    if (!force && d.projects) return d.projects
    d.projects = await d.api.projects()
    return d.projects
  }

  #use(p: Paired, first = false) {
    const existing = this.dev(p.url)
    if (existing) {
      existing.api = new Daemon(p)
      existing.info = null
      existing.name = p.name || existing.name
      existing.error = ''
    } else if (first) this.devices.unshift(makeDev(p))
    else this.devices.push(makeDev(p))
    this.#store(upsert(this.paired(), p))
    this.#listen(this.dev(p.url)!)
  }

  /** Pairs with a computer. A link's one-time code is exchanged for a token
   * of this device's own (ADR 0019); throws if the computer refuses it. */
  async pair(i: Invite) {
    let p: Paired
    if (i.code) {
      const r = await redeem(i.url, i.code, deviceLabel(navigator.userAgent, onPhone ? 'phone' : inApp ? 'desktop' : 'browser'))
      p = { url: i.url, token: r.token, name: i.name || r.name }
    } else if (i.token) p = { url: i.url, token: i.token, name: i.name }
    else throw new Error('not a pairing link')
    this.#use(p)
    this.notify(`Paired with ${p.name || p.url}`, 'wink')
    this.refresh()
    this.push?.sync()
  }

  notify(text: string, mood: Mood = 'happy') {
    this.toast = { text, mood, id: Date.now() }
    clearTimeout(this.#toastTimer)
    this.#toastTimer = window.setTimeout(() => (this.toast = null), 2800)
  }

  unpair(url: string) {
    const d = this.dev(url)
    // Then ends this device's token on that computer; with the computer's own
    // token (an old pairing, or the desktop app) there's nothing to end.
    if (d)
      Promise.allSettled([this.push?.forget(d.api), webPush.forgetDevice(d)])
        .then(() => d.api.revokeDevice('self'))
        .catch(() => {})
    this.#store(this.paired().filter((p) => p.url !== url))
    this.#streams.get(url)?.stop()
    this.#streams.delete(url)
    this.devices = this.devices.filter((d) => d.url !== url)
    if (this.route.name === 'session' && this.route.device === url) this.route = { name: 'home' }
  }

  paired(): Paired[] {
    return this.devices.map((d) => d.api.dev)
  }

  private rename(d: Dev, name: string) {
    d.name = name
    d.api.dev.name = name
    this.#store(this.paired().map((p) => (p.url === d.url ? { ...p, name } : p)))
  }

  setTheme(t: Theme) {
    this.theme = t
    localStorage.setItem('tofu.theme', t)
    this.applyTheme()
  }

  applyTheme() {
    const root = document.documentElement
    if (this.theme === 'system') root.removeAttribute('data-theme')
    else root.dataset.theme = this.theme
    if (inApp) native.theme(this.theme).catch(() => {})
  }

  /** Whether the dark palette is in effect right now. */
  isDark(): boolean {
    return this.theme === 'dark' || (this.theme === 'system' && matchMedia('(prefers-color-scheme: dark)').matches)
  }

  stop() {
    clearInterval(this.#timer)
    clearInterval(this.#noticeTimer)
    this.#streams.forEach((s) => s.stop())
  }
}

export const app = new App()
