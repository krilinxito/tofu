import type { Agent, DeviceInfo, DirListing, Entry, Project, Session } from './types'

/** A daemon this browser is paired with (DESIGN §13.3). */
export interface Paired {
  url: string // origin, e.g. https://pc.tail1234.ts.net or http://127.0.0.1:47800
  token: string
  name: string
}

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
  ) {
    super(message)
  }
}

/** Typed client for one daemon. Every request carries the bearer token. */
export class Daemon {
  constructor(public readonly dev: Paired) {}

  apiURL(path: string): string {
    return `${this.dev.url}/api/v1${path}`
  }

  /** WebSocket URL; the token travels as a subprotocol (ADR 0003). */
  wsURL(path: string): string {
    return this.apiURL(path).replace(/^http/, 'ws')
  }

  wsProtocols(): string[] {
    return ['tofu', `tofu.token.${this.dev.token}`]
  }

  async raw(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<Response> {
    const headers: Record<string, string> = { Authorization: `Bearer ${this.dev.token}` }
    if (body !== undefined) headers['Content-Type'] = 'application/json'
    const res = await fetch(this.apiURL(path), {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      signal,
    })
    if (!res.ok) {
      let code = 'http_' + res.status
      let msg = res.statusText
      try {
        const j = await res.json()
        code = j?.error?.code ?? code
        msg = j?.error?.message ?? msg
      } catch {
        /* not JSON */
      }
      throw new ApiError(res.status, code, msg)
    }
    return res
  }

  async json<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
    const res = await this.raw(method, path, body, signal)
    return res.status === 204 ? (undefined as T) : ((await res.json()) as T)
  }

  device(signal?: AbortSignal) {
    return this.json<DeviceInfo>('GET', '/device', undefined, signal)
  }
  async sessions(signal?: AbortSignal) {
    return (await this.json<{ sessions: Session[] }>('GET', '/sessions?all=1', undefined, signal)).sessions
  }
  async projects() {
    return (await this.json<{ projects: Project[] }>('GET', '/projects')).projects
  }
  addProject(root: string, slug?: string) {
    return this.json<Project>('POST', '/projects', { root, slug: slug || undefined })
  }
  /** Creates a folder inside the device's home and registers it. */
  createProject(parent: string, name: string, git: boolean) {
    return this.json<Project>('POST', '/projects', { parent, name, git })
  }
  dirs(path = '') {
    return this.json<DirListing>('GET', `/fs/dirs?${new URLSearchParams({ path })}`)
  }
  removeProject(id: string) {
    return this.json<void>('DELETE', `/projects/${enc(id)}`)
  }
  async tree(project: string, path = '', all = false) {
    const q = new URLSearchParams({ path })
    if (all) q.set('all', '1')
    return (await this.json<{ entries: Entry[] }>('GET', `/projects/${enc(project)}/tree?${q}`)).entries
  }
  file(project: string, path: string) {
    return this.raw('GET', `/projects/${enc(project)}/file?${new URLSearchParams({ path })}`)
  }
  createSession(project: string, title: string, agent?: string) {
    return this.json<{ session: Session; warning?: string }>('POST', '/sessions', { project, title, agent })
  }
  renameSession(id: string, title: string) {
    return this.json<Session>('PATCH', `/sessions/${enc(id)}`, { title })
  }
  endSession(id: string) {
    return this.json<Session>('POST', `/sessions/${enc(id)}/end`)
  }
  /** Tells the daemon the user is looking at this session. */
  seen(id: string) {
    return this.json<Session>('POST', `/sessions/${enc(id)}/seen`)
  }
  deleteSession(id: string) {
    return this.json<void>('DELETE', `/sessions/${enc(id)}`)
  }
  addAgent(session: string, kind: string) {
    return this.json<Agent>('POST', `/sessions/${enc(session)}/agents`, { kind })
  }
  killAgent(session: string, agent: string) {
    return this.json<Agent>('DELETE', `/sessions/${enc(session)}/agents/${enc(agent)}`)
  }
  ptyPath(session: string, agent: string) {
    return `/sessions/${enc(session)}/agents/${enc(agent)}/pty`
  }
}

const enc = encodeURIComponent
