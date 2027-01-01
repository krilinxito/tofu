import type {
  AddAgentOpts,
  Agent,
  Answer,
  AuditReport,
  BudgetPatch,
  Card,
  CardChange,
  CatchUp,
  ChangesReport,
  CheckInfo,
  CheckSuiteReport,
  Checkpoint,
  CheckpointPreview,
  CheckpointRestoreResult,
  CLIStatus,
  CreateSessionOpts,
  DeviceInfo,
  DeviceSettings,
  MCPAgentStatus,
  DirListing,
  Entry,
  ExtExport,
  ExtInstall,
  ExtItem,
  ExtList,
  ExtType,
  FactoryConfig,
  LimitsPatch,
  Blueprint,
  Cron,
  CronRun,
  DeviceResources,
  DiffResult,
  GitInitResult,
  Handoff,
  ImportProjectResult,
  Memory,
  MergeResult,
  WorkHistory,
  Model,
  Peer,
  PreviewSession,
  PreviewTargets,
  Project,
  Prompt,
  Recipe,
  RelayOpts,
  RelayResult,
  RelayUpdate,
  Roadmap,
  RoleFile,
  SecretChange,
  SecretFile,
  Session,
  SettingsPatch,
  Spec,
  StartCard,
  Team,
  TeamMessage,
  TeamNote,
  TranscriptPage,
  UsageReport,
  Worktree,
} from './types'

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

/** A device paired with a computer (ADR 0019). */
export interface PairedDevice {
  id: string
  name: string
  created: number // unix seconds
  last_used: number
  current: boolean // the device asking
}

async function failure(res: Response): Promise<ApiError> {
  let code = 'http_' + res.status
  let msg = res.statusText
  try {
    const j = await res.json()
    code = j?.error?.code ?? code
    msg = j?.error?.message ?? msg
  } catch {
    /* not JSON */
  }
  return new ApiError(res.status, code, msg)
}

/** Exchanges a one-time pairing code for this device's own token
 * (ADR 0019). The code is the credential: no token is sent. */
export async function redeem(url: string, code: string, name: string): Promise<{ token: string; name: string }> {
  const res = await fetch(`${url}/api/v1/pair/redeem`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ code, name }),
    cache: 'no-store',
  })
  if (!res.ok) throw await failure(res)
  return (await res.json()) as { token: string; name: string }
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

  async raw(method: string, path: string, body?: unknown, signal?: AbortSignal, ifMatch?: string): Promise<Response> {
    const headers: Record<string, string> = { Authorization: `Bearer ${this.dev.token}` }
    const bytes = body instanceof Blob
    if (body !== undefined) headers['Content-Type'] = bytes ? 'application/octet-stream' : 'application/json'
    if (ifMatch) headers['If-Match'] = ifMatch
    const res = await fetch(this.apiURL(path), {
      method,
      headers,
      body: body === undefined || bytes ? (body as Blob | undefined) : JSON.stringify(body),
      signal,
    })
    if (!res.ok) throw await failure(res)
    return res
  }

  async json<T>(method: string, path: string, body?: unknown, signal?: AbortSignal, ifMatch?: string): Promise<T> {
    const res = await this.raw(method, path, body, signal, ifMatch)
    return res.status === 204 ? (undefined as T) : ((await res.json()) as T)
  }

  device(signal?: AbortSignal) {
    return this.json<DeviceInfo>('GET', '/device', undefined, signal)
  }
  settings() {
    return this.json<DeviceSettings>('GET', '/settings')
  }
  changeSettings(p: SettingsPatch) {
    return this.json<DeviceSettings>('PATCH', '/settings', p)
  }
  async mcpStatus() {
    return (await this.json<{ agents: MCPAgentStatus[] }>('GET', '/mcp/status')).agents
  }
  async reconnectMCP() {
    return (await this.json<{ agents: MCPAgentStatus[] }>('POST', '/mcp/reconnect')).agents
  }
  async cliStatus(refresh = false) {
    return (await this.json<{ agents: CLIStatus[] }>('GET', refresh ? '/cli/status?refresh=1' : '/cli/status')).agents
  }
  async connectCLI(agents?: string[]) {
    return (await this.json<{ agents: CLIStatus[] }>('POST', '/cli/connect', agents?.length ? { agents } : {})).agents
  }
  testNotify() {
    return this.json<void>('POST', '/notify/test')
  }
  /** A one-time code that pairs another device (ADR 0019). */
  newPairCode() {
    return this.json<{ code: string; expires: number }>('POST', '/pair/codes')
  }
  async pairedDevices() {
    return (await this.json<{ devices: PairedDevice[] }>('GET', '/devices')).devices
  }
  renameDevice(id: string, name: string) {
    return this.json<void>('PATCH', `/devices/${encodeURIComponent(id)}`, { name })
  }
  /** Ends a device's access; 'self' is this one. */
  revokeDevice(id: string) {
    return this.json<void>('DELETE', `/devices/${encodeURIComponent(id)}`)
  }
  /** Phones that get notifications by push (ADR 0014). */
  async phones() {
    return (await this.json<{ phones: { id: string; name: string }[] }>('GET', '/phones')).phones
  }
  addPhone(p: { endpoint: string; key: string; auth: string; device: string; name: string; test: boolean }) {
    return this.json<{ id: string; error?: string }>('POST', '/phones', p)
  }
  removePhone(id: string) {
    return this.json<void>('DELETE', `/phones/${encodeURIComponent(id)}`)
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
  /** Initializes a local git repo (no remote) with safe defaults and >5MB excludes. */
  initProjectGit(project: string) {
    return this.json<{ project: Project; result: GitInitResult }>('POST', `/projects/${encodeURIComponent(project)}/git-init`)
  }
  /** Creates a folder inside the device's home and registers it. */
  createProject(parent: string, name: string, git: boolean) {
    return this.json<Project>('POST', '/projects', { parent, name, git })
  }
  dirs(path = '') {
    return this.json<DirListing>('GET', `/fs/dirs?${new URLSearchParams({ path })}`)
  }
  archiveProject(id: string, archived: boolean) {
    return this.json<Project>('PATCH', `/projects/${enc(id)}`, { archived })
  }
  removeProject(id: string) {
    return this.json<void>('DELETE', `/projects/${enc(id)}`)
  }
  async tree(project: string, path = '', all = false) {
    const q = new URLSearchParams({ path })
    if (all) q.set('all', '1')
    return (await this.json<{ entries: Entry[] }>('GET', `/projects/${enc(project)}/tree?${q}`)).entries
  }
  /** Searches project file paths (non-ignored, non-secret) for @mention autocomplete. */
  async searchFiles(project: string, query = '', signal?: AbortSignal) {
    const q = query ? `?${new URLSearchParams({ q: query })}` : ''
    return (await this.json<{ paths: string[] }>('GET', `/projects/${enc(project)}/files${q}`, undefined, signal)).paths
  }
  changes(project: string) {
    return this.json<ChangesReport>('GET', `/projects/${enc(project)}/changes`)
  }
  resetChanges(project: string) {
    return this.json<ChangesReport>('POST', `/projects/${enc(project)}/changes/reset`)
  }
  file(project: string, path: string) {
    return this.raw('GET', filePath(project, 'file', path))
  }
  /** Replaces a file's text if it still is the version `etag` names. */
  async writeFile(project: string, path: string, etag: string, text: string) {
    const body = new Blob([text])
    return (await this.json<{ etag: string }>('PUT', filePath(project, 'file', path), body, undefined, etag)).etag
  }
  /** The user's other computers on Tailscale. */
  async peers() {
    return (await this.json<{ peers: Peer[] }>('GET', '/peers')).peers
  }
  /** An address for this one file that works without the token for a while:
   *  for players and downloads, which can't send it (ADR 0010). */
  async fileLink(project: string, path: string) {
    return this.dev.url + (await this.json<{ path: string }>('POST', filePath(project, 'file/link', path))).path
  }
  /** A secret file with its values left out. */
  secrets(project: string, path: string) {
    return this.json<SecretFile>('GET', filePath(project, 'secrets', path))
  }
  changeSecret(project: string, path: string, etag: string, c: SecretChange) {
    return this.json<SecretFile>('PATCH', filePath(project, 'secrets', path), c, undefined, etag)
  }
  async revealSecret(project: string, path: string, etag: string, line: number) {
    return (await this.json<{ value: string }>('POST', filePath(project, 'secrets/reveal', path), { line }, undefined, etag)).value
  }
  createSession(o: CreateSessionOpts) {
    return this.json<{ session: Session }>('POST', '/sessions', o)
  }
  /** What an agent kind can start with (agy's list comes from `agy models`). */
  async models(kind: string) {
    return (await this.json<{ models: Model[] }>('GET', `/models/${enc(kind)}`)).models
  }
  /** This device's saved team blueprints (ADR 0025). */
  async blueprints() {
    return (await this.json<{ blueprints: Blueprint[] }>('GET', '/blueprints')).blueprints
  }
  /** Saves a new blueprint (no id) or replaces one. */
  saveBlueprint(b: Pick<Blueprint, 'name' | 'team'>, id?: string) {
    return id ? this.json<Blueprint>('PUT', `/blueprints/${enc(id)}`, b) : this.json<Blueprint>('POST', '/blueprints', b)
  }
  deleteBlueprint(id: string) {
    return this.json<void>('DELETE', `/blueprints/${enc(id)}`)
  }
  /** The blueprints in a project's .tofu/blueprints. */
  async projectBlueprints(project: string) {
    return (await this.json<{ blueprints: Blueprint[] }>('GET', `/projects/${enc(project)}/blueprints`)).blueprints
  }
  /** Writes a blueprint into the project, to share it through git. */
  exportBlueprint(project: string, b: Pick<Blueprint, 'name' | 'team'>, replace = false) {
    return this.json<Blueprint>('POST', `/projects/${enc(project)}/blueprints`, { ...b, replace })
  }
  /** Lets a handoff to a Claude agent through (maybe edited), or refuses it. */
  approveHandoff(session: string, id: string, approve: boolean, text?: string) {
    return this.json<Handoff>('POST', `/sessions/${enc(session)}/handoffs/${enc(id)}`, { approve, text: text || undefined })
  }
  /** Pins a note on a team session's shared board (ADR 0028). */
  addSessionNote(session: string, text: string) {
    return this.json<TeamNote>('POST', `/sessions/${enc(session)}/notes`, { text })
  }
  /** Removes a note from a team session's shared board (ADR 0028). */
  deleteSessionNote(session: string, id: string) {
    return this.json<void>('DELETE', `/sessions/${enc(session)}/notes/${enc(id)}`)
  }
  /** Lists or searches persistent project memories backed by SQLite FTS5 (ADR 0031). */
  async memories(project: string, opts?: { q?: string; topic?: string; limit?: number }) {
    const p = new URLSearchParams()
    if (opts?.q) p.set('q', opts.q)
    if (opts?.topic) p.set('topic', opts.topic)
    if (opts?.limit) p.set('limit', String(opts.limit))
    const qs = p.toString()
    return (await this.json<{ memories: Memory[] }>('GET', `/projects/${enc(project)}/memories${qs ? `?${qs}` : ''}`)).memories
  }
  addMemory(project: string, body: { topic?: string; key?: string; title: string; body: string }) {
    return this.json<Memory>('POST', `/projects/${enc(project)}/memories`, body)
  }
  deleteMemory(project: string, id: string) {
    return this.json<void>('DELETE', `/projects/${enc(project)}/memories/${enc(id)}`)
  }
  /** Lightweight Spec-Driven contracts stored in .tofu/specs/<slug>.md (ADR 0033). */
  async specs(project: string) {
    return (await this.json<{ specs: Spec[] }>('GET', `/projects/${enc(project)}/specs`)).specs
  }
  spec(project: string, slug: string) {
    return this.json<Spec>('GET', `/projects/${enc(project)}/specs/${enc(slug)}`)
  }
  saveSpec(project: string, slug: string, body: string) {
    return this.json<Spec>('PUT', `/projects/${enc(project)}/specs/${enc(slug)}`, { body })
  }
  deleteSpec(project: string, slug: string) {
    return this.json<void>('DELETE', `/projects/${enc(project)}/specs/${enc(slug)}`)
  }
  /** Deterministic project verification scripts in .tofu/checks/ (ADR 0038). */
  async checks(project: string) {
    return (await this.json<{ checks: CheckInfo[] }>('GET', `/projects/${enc(project)}/checks`)).checks
  }
  check(project: string, name: string) {
    return this.json<CheckInfo>('GET', `/projects/${enc(project)}/checks/${enc(name)}`)
  }
  saveCheck(project: string, name: string, body: string) {
    return this.json<CheckInfo>('PUT', `/projects/${enc(project)}/checks/${enc(name)}`, { body })
  }
  deleteCheck(project: string, name: string) {
    return this.json<void>('DELETE', `/projects/${enc(project)}/checks/${enc(name)}`)
  }
  runChecks(project: string, name?: string) {
    return this.json<CheckSuiteReport>('POST', `/projects/${enc(project)}/checks/run`, name ? { name } : {})
  }
  async roles(project: string) {
    return (await this.json<{ roles: RoleFile[] }>('GET', `/projects/${enc(project)}/roles`)).roles
  }
  saveRole(project: string, slug: string, role: Omit<RoleFile, 'slug'>) {
    return this.json<RoleFile>('PUT', `/projects/${enc(project)}/roles/${enc(slug)}`, role)
  }
  deleteRole(project: string, slug: string) {
    return this.json<void>('DELETE', `/projects/${enc(project)}/roles/${enc(slug)}`)
  }
  /** Lists async mailbox messages for a session (ADR 0031). */
  async sessionMessages(session: string, opts?: { to?: string; unread?: boolean }) {
    const p = new URLSearchParams()
    if (opts?.to) p.set('to', opts.to)
    if (opts?.unread) p.set('unread', '1')
    const qs = p.toString()
    return (await this.json<{ messages: TeamMessage[] }>('GET', `/sessions/${enc(session)}/messages${qs ? `?${qs}` : ''}`)).messages
  }
  sendSessionMessage(session: string, to: string, body: string) {
    return this.json<TeamMessage>('POST', `/sessions/${enc(session)}/messages`, { to, body })
  }
  /** Returns the daemon's VAPID public key for standard browser PWA Web Push (ADR 0031). */
  vapidKey() {
    return this.json<{ public_key: string }>('GET', '/push/vapid')
  }
  /** Updates a cross-device remote handoff (ADR 0027). */
  relayHandoff(session: string, id: string, update: RelayUpdate) {
    return this.json<Handoff>('POST', `/sessions/${enc(session)}/handoffs/${enc(id)}/relay`, update)
  }
  /** Device CPU/RAM/GPU metrics and MAC addresses. */
  resources(signal?: AbortSignal) {
    return this.json<DeviceResources>('GET', '/device/resources', undefined, signal)
  }
  /** Broadcasts a Wake-on-LAN magic packet on this device's LAN. */
  sendWOL(mac: string) {
    return this.json<void>('POST', '/wol', { mac })
  }
  /** Crons and Recipes (ADR 0027). */
  async crons(project = '') {
    const q = project ? `?${new URLSearchParams({ project })}` : ''
    return (await this.json<{ crons: Cron[] }>('GET', `/crons${q}`)).crons
  }
  async saveCron(c: Omit<Cron, 'id'>, id?: string) {
    const res = id
      ? await this.json<{ cron: Cron }>('PUT', `/crons/${enc(id)}`, c)
      : await this.json<{ cron: Cron }>('POST', '/crons', c)
    return res.cron
  }
  deleteCron(id: string) {
    return this.json<void>('DELETE', `/crons/${enc(id)}`)
  }
  async runCron(id: string) {
    return (await this.json<{ run: CronRun }>('POST', `/crons/${enc(id)}/run`)).run
  }
  async cronRuns(id: string, limit = 20) {
    return (await this.json<{ runs: CronRun[] }>('GET', `/crons/${enc(id)}/runs?limit=${limit}`)).runs
  }
  async recipes() {
    return (await this.json<{ recipes: Recipe[] }>('GET', '/recipes')).recipes
  }
  async saveRecipe(r: Omit<Recipe, 'id'>, id?: string) {
    const res = id
      ? await this.json<{ recipe: Recipe }>('PUT', `/recipes/${enc(id)}`, r)
      : await this.json<{ recipe: Recipe }>('POST', '/recipes', r)
    return res.recipe
  }
  deleteRecipe(id: string) {
    return this.json<void>('DELETE', `/recipes/${enc(id)}`)
  }
  /** Exports a project archive (.tar.gz) excluding secrets. */
  async exportProjectBundle(project: string) {
    const res = await this.raw('GET', `/projects/${enc(project)}/bundle`)
    const blob = await res.blob()
    return {
      blob,
      files: Number(res.headers.get('X-Tofu-Files') ?? 0),
      skippedSecrets: Number(res.headers.get('X-Tofu-Skipped-Secrets') ?? 0),
      hasGitBundle: res.headers.get('X-Tofu-Has-Git-Bundle') === 'true',
    }
  }
  /** Imports a project archive into `folder` inside this device's home. */
  importProjectBundle(folder: string, name: string, blob: Blob) {
    const q = new URLSearchParams({ folder, name })
    return this.json<ImportProjectResult>('POST', `/projects/import?${q}`, blob)
  }
  /** Unified git diff for a project or a specific worktree. */
  projectDiff(project: string, worktree = '', path = '') {
    const q = new URLSearchParams()
    if (worktree) q.set('worktree', worktree)
    if (path) q.set('path', path)
    const qs = q.toString()
    return this.json<DiffResult>('GET', `/projects/${enc(project)}/diff${qs ? `?${qs}` : ''}`)
  }
  /** Merges a tofu/<name> worktree into the main branch. */
  mergeWorktree(project: string, name: string, remove = false, skipChecks = false) {
    return this.json<MergeResult>('POST', `/projects/${enc(project)}/worktrees/${enc(name)}/merge`, { remove, ...(skipChecks ? { skip_checks: true } : {}) })
  }
  /** Updates a running orchestra session's org chart. */
  updateTeam(session: string, team: Team, renames?: Record<string, string>, applyLive = false) {
    return this.json<Session>('PATCH', `/sessions/${enc(session)}/team`, {
      team,
      renames,
      apply_live: applyLive || undefined,
    })
  }
  /** Starts a live worker directly for one role in an active orchestra session. */
  spawnTeamRole(session: string, role: string) {
    return this.json<Agent>('POST', `/sessions/${enc(session)}/team/roles/${enc(role)}/start`)
  }
  /** Toggles soft pause on an orchestra session so the user can intervene calmly. */
  pauseTeam(session: string, paused: boolean) {
    return this.json<Session>('POST', `/sessions/${enc(session)}/team/pause`, { paused })
  }
  /** Approves or declines a solo agent's request to activate a temporary blueprint team (ADR 0029). */
  approveTeamStart(session: string, approve: boolean, alwaysAuto = false) {
    return this.json<Session>('POST', `/sessions/${enc(session)}/team/approve`, { approve, always_auto: alwaysAuto || undefined })
  }
  /** Disbands a temporary team on a session, returning it to solo mode (ADR 0029). */
  disbandTeam(session: string) {
    return this.json<Session>('POST', `/sessions/${enc(session)}/team/disband`)
  }
  renameSession(id: string, title: string) {
    return this.json<Session>('PATCH', `/sessions/${enc(id)}`, { title })
  }
  /** Switches a live session between Co-Pilot and Factory mode in place (ADR 0031). */
  setSessionFactory(id: string, factory: FactoryConfig) {
    return this.json<Session>('PATCH', `/sessions/${enc(id)}`, { factory })
  }
  /** Changes what a session's agents may use together (ADR 0048). */
  setSessionLimits(id: string, limits: LimitsPatch) {
    return this.json<Session>('PATCH', `/sessions/${enc(id)}`, { limits })
  }
  /** Updates DB-synced Inbox triage state (pin, snooze, settle) across devices (ADR 0039). */
  triageSession(id: string, patch: { pinned?: boolean; snoozed_until?: number; settled?: boolean }) {
    return this.json<Session>('PATCH', `/sessions/${enc(id)}`, patch)
  }
  /** Computes an instant, deterministic 0-token catch-up summary for a session (ADR 0039). */
  catchUp(id: string, signal?: AbortSignal) {
    return this.json<CatchUp>('GET', `/sessions/${enc(id)}/catchup`, undefined, signal)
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
  addAgent(session: string, o: AddAgentOpts) {
    return this.json<Agent>('POST', `/sessions/${enc(session)}/agents`, o)
  }
  /** Changes an agent's task or budget while it runs. */
  changeAgent(session: string, agent: string, p: BudgetPatch) {
    return this.json<Agent>('PATCH', agentPath(session, agent), p)
  }
  usage(project = '') {
    return this.json<UsageReport>('GET', '/usage' + (project ? `?project=${enc(project)}` : ''))
  }
  /** Like usage(), after reading what can be read without an agent. */
  refreshUsage() {
    return this.json<UsageReport>('POST', '/usage/refresh')
  }
  /** Deterministic 0-token efficiency & loop-hotspot audit over the selected window (ADR 0039). */
  usageAudit(days = 30, project = '') {
    const q = new URLSearchParams({ days: String(days) })
    if (project) q.set('project', project)
    return this.json<AuditReport>('GET', `/usage/audit?${q}`)
  }
  async worktrees(project: string) {
    return (await this.json<{ worktrees: Worktree[] }>('GET', `/projects/${enc(project)}/worktrees`)).worktrees
  }
  removeWorktree(project: string, name: string, force = false) {
    return this.json<void>('DELETE', `/projects/${enc(project)}/worktrees/${enc(name)}${force ? '?force=1' : ''}`)
  }
  async cards(project: string, signal?: AbortSignal) {
    return (await this.json<{ cards: Card[] }>('GET', `/projects/${enc(project)}/cards`, undefined, signal)).cards
  }
  addCard(project: string, c: CardChange) {
    return this.json<Card>('POST', `/projects/${enc(project)}/cards`, c)
  }
  /** Fails with 409 when the card changed since etag. */
  changeCard(project: string, id: string, etag: string, c: CardChange) {
    return this.json<Card>('PUT', `/projects/${enc(project)}/cards/${enc(id)}`, c, undefined, etag)
  }
  removeCard(project: string, id: string, etag: string) {
    return this.json<void>('DELETE', `/projects/${enc(project)}/cards/${enc(id)}`, undefined, undefined, etag)
  }
  /** A session whose agent works on the card; the card moves to doing. */
  startCard(project: string, id: string, o: StartCard) {
    return this.json<{ session: Session; card: Card }>('POST', `/projects/${enc(project)}/cards/${enc(id)}/start`, o)
  }
  roadmap(project: string, signal?: AbortSignal) {
    return this.json<Roadmap>('GET', `/projects/${enc(project)}/roadmap`, undefined, signal)
  }
  saveRoadmap(project: string, etag: string, text: string) {
    return this.json<Roadmap>('PUT', `/projects/${enc(project)}/roadmap`, { text }, undefined, etag)
  }
  extensions(signal?: AbortSignal) {
    return this.json<ExtList>('GET', '/extensions', undefined, signal)
  }
  exportExtension(i: { agent: string; type: ExtType; name: string }) {
    return this.json<ExtExport>('GET', `/extensions/${enc(i.agent)}/${i.type}/${enc(i.name)}`)
  }
  installExtension(agent: string, type: ExtType, name: string, body: ExtInstall) {
    return this.json<ExtItem>('PUT', `/extensions/${enc(agent)}/${type}/${enc(name)}`, body)
  }
  keepLocal(i: ExtItem, local: boolean) {
    return this.json<void>('PUT', `/extensions/${enc(i.agent)}/${i.type}/${enc(i.name)}/local`, { local })
  }
  killAgent(session: string, agent: string) {
    return this.json<Agent>('DELETE', agentPath(session, agent))
  }
  /** Continues an ended agent's conversation. */
  resumeAgent(session: string, agent: string) {
    return this.json<Agent>('POST', agentPath(session, agent) + '/resume')
  }
  /** Replaces an agent (capped, errored, ended, or idle) with a backup provider/model (ADR 0035). */
  relayAgent(session: string, agent: string, opts: RelayOpts = {}) {
    return this.json<RelayResult>('POST', agentPath(session, agent) + '/relay', opts)
  }
  /** A page of a conversation; with `after` and `wait` (s), a long poll. */
  transcript(session: string, agent: string, q: TranscriptQuery, signal?: AbortSignal) {
    const p = new URLSearchParams()
    for (const [k, v] of Object.entries(q)) if (v !== undefined && v !== '') p.set(k, String(v))
    return this.json<TranscriptPage>('GET', `${agentPath(session, agent)}/transcript?${p}`, undefined, signal)
  }
  /** What was done in a session, or by one of its agents. */
  history(session: string, agent = '') {
    return this.json<WorkHistory>('GET', agent ? `${agentPath(session, agent)}/history` : `/sessions/${enc(session)}/history`)
  }
  /** Saved workspace git checkpoints for an agent, newest first (ADR 0055). */
  async checkpoints(session: string, agent: string) {
    return (await this.json<{ checkpoints: Checkpoint[] }>('GET', `${agentPath(session, agent)}/checkpoints`)).checkpoints
  }
  /** Captures a manual workspace git checkpoint for an agent (ADR 0055). */
  createCheckpoint(session: string, agent: string, label = '') {
    return this.json<Checkpoint>('POST', `${agentPath(session, agent)}/checkpoints`, label ? { label } : {})
  }
  /** Shows what files would change if this checkpoint were restored right now. */
  previewCheckpoint(session: string, agent: string, id: string) {
    return this.json<CheckpointPreview>('GET', `${agentPath(session, agent)}/checkpoints/${enc(id)}/diff`)
  }
  /** Restores files to a saved checkpoint (saving a backup first), optionally clearing context. */
  restoreCheckpoint(session: string, agent: string, id: string, clear = false) {
    return this.json<CheckpointRestoreResult>('POST', `${agentPath(session, agent)}/checkpoints/${enc(id)}/restore`, clear ? { clear: true } : {})
  }
  /** Runs the project's checks where a finished task was done. */
  verifyTask(session: string, id: string) {
    return this.json<Handoff>('POST', `/sessions/${enc(session)}/handoffs/${enc(id)}/verify`)
  }
  /** The n-th image of an item of a conversation. */
  async image(session: string, agent: string, q: { sub?: string; conversation: string; item: string; n: number }) {
    const p = new URLSearchParams({ conversation: q.conversation, item: q.item, n: String(q.n) })
    if (q.sub) p.set('sub', q.sub)
    return (await this.raw('GET', `${agentPath(session, agent)}/transcript/image?${p}`)).blob()
  }
  /** Types a message into the agent and presses Enter. */
  send(session: string, agent: string, text: string) {
    return this.json<void>('POST', agentPath(session, agent) + '/input', { text, submit: true })
  }
  /** Saves a pasted or attached image into the agent's project (.tofu/attachments/). */
  uploadImage(session: string, agent: string, file: Blob) {
    return this.json<{ path: string; mention: string }>('POST', agentPath(session, agent) + '/images', file)
  }
  /** Saves a pasted or attached document or image into the agent's project (.tofu/attachments/). */
  uploadAttachment(session: string, agent: string, file: File) {
    const q = file.name ? `?name=${enc(file.name)}` : ''
    return this.json<{ path: string; mention: string }>('POST', `${agentPath(session, agent)}/attachments${q}`, file)
  }
  /** Saves an attached image, audio, or document into a project before a session starts. */
  uploadProjectAttachment(project: string, file: File) {
    const q = file.name ? `?name=${enc(file.name)}` : ''
    return this.json<{ path: string; mention: string }>('POST', `/projects/${enc(project)}/attachments${q}`, file)
  }
  keys(session: string, agent: string, ...keys: string[]) {
    return this.json<void>('POST', agentPath(session, agent) + '/keys', { keys })
  }
  /** The question the agent shows right now, if any. */
  async prompt(session: string, agent: string) {
    return (await this.json<{ prompt: Prompt | null }>('GET', agentPath(session, agent) + '/prompt')).prompt
  }
  /** Answers it; returns the question that follows, if any. */
  async answer(session: string, agent: string, a: Answer) {
    return (await this.json<{ prompt: Prompt | null }>('POST', agentPath(session, agent) + '/prompt', a)).prompt
  }
  ptyPath(session: string, agent: string) {
    return agentPath(session, agent) + '/pty'
  }
  /** Discovers active local dev servers and static HTML entries for Design Canvas (ADR 0032). */
  previewTargets(project?: string) {
    const q = project ? `?${new URLSearchParams({ project })}` : ''
    return this.json<PreviewTargets>('GET', `/preview/targets${q}`)
  }
  /** Creates a short-lived local preview proxy session for Design Canvas (ADR 0032). */
  async createPreviewSession(
    opts: { mode: 'port'; port: number; path?: string } | { mode: 'project'; project: string; entry: string },
  ): Promise<PreviewSession & { fullUrl: string }> {
    const res = await this.json<PreviewSession>('POST', '/preview/sessions', opts)
    return { ...res, fullUrl: this.dev.url + res.url }
  }
}

export interface TranscriptQuery {
  sub?: string
  past?: string // an earlier conversation of the agent, by id
  conversation?: string
  before?: number
  after?: number
  limit?: number
  wait?: number
}

const enc = encodeURIComponent
const filePath = (project: string, what: string, path: string) => `/projects/${enc(project)}/${what}?${new URLSearchParams({ path })}`
const agentPath = (session: string, agent: string) => `/sessions/${enc(session)}/agents/${enc(agent)}`
