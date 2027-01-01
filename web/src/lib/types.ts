// Shapes returned by the daemon API (daemon/internal/api, DESIGN §11).

export type AgentState =
  | 'starting'
  | 'idle'
  | 'working'
  | 'needs_input'
  | 'error'
  | 'auth_required'
  | 'over_limit'
  | 'ended'

export type SessionState = AgentState | 'empty'

export interface DeviceInfo {
  name: string
  os: string
  version: string
  tags: string[] | null
  mux: string
  agents: string[]
  url: string // tailnet https address, '' if unknown
}

/** Another of the user's computers on their tailnet. */
export interface Peer {
  name: string
  url: string
  os: string
  online: boolean
  tofu: boolean // a daemon answers there
}

export interface Project {
  id: string
  name: string
  root: string
  source: 'builtin' | 'config' | 'api' | string
  vcs: string
  remote: string
  created_at: number
  archived?: boolean // put away in the lists (DESIGN §10.0)
}

/** Runs inside an agent's own process; read-only in Tofu (DESIGN §9.5). */
export interface Subagent {
  id: string
  type: string
  description: string
  state: 'working' | 'ended' | string
  started_at: number
  ended_at?: number
  usage?: Use
  context?: Context
}

/** How full a context window was at the last model call (DESIGN §18). */
export interface Context {
  used: number
  size: number
  guessed?: boolean // the size wasn't reported: the agent's usual one
}

export interface Tokens {
  input: number
  output: number
  cache_read: number
  cache_write: number
}

/** What an agent or subagent used: tokens, and its estimated share of the
 *  subscription windows in percentage points (DESIGN §18). */
export interface Use {
  tokens: Tokens
  share_5h: number
  share_week: number
}

/** In percent of the 5-hour and weekly windows; 0 = none. */
export interface Budget {
  warn_pct: number
  stop_pct: number
  sub_warn_pct: number
  week_warn_pct?: number
  week_stop_pct?: number
  account_stop_pct?: number // of the whole account's 5 hours, not the agent's share
  session_stop_pct?: number // what its session's agents may use of 5 hours together (ADR 0048)
  account_week_stop_pct?: number // of the whole account's week
  stop_tokens?: number // the agent's own totals, for providers without quota (ADR 0051)
  stop_usd?: number
  custom?: boolean // the agent's own, not the defaults
}

export interface BudgetPatch {
  task?: string
  warn_pct?: number
  stop_pct?: number
  sub_warn_pct?: number
  week_warn_pct?: number
  week_stop_pct?: number
  account_stop_pct?: number
  stop_tokens?: number
  stop_usd?: number
  default?: boolean
  // The session's, sent to it (LimitsPatch).
  session_stop_pct?: number
  account_week_stop_pct?: number
  model?: string
  effort?: string
  mode?: string
}

/** Limits of a whole session (ADR 0048); 0 turns one off. */
export interface LimitsPatch {
  session_stop_pct?: number
  account_week_stop_pct?: number
  default?: boolean
}

export interface AddAgentOpts {
  kind: string
  model?: string
  effort?: string
  mode?: string // agy & claude permission mode (ADR 0031)
  task?: string
  worktree?: string
  warn_pct?: number
  stop_pct?: number
  sub_warn_pct?: number
  week_warn_pct?: number
  week_stop_pct?: number
}

export interface Worktree {
  name: string
  path: string
  branch: string
}

/** The newest reading of one subscription window. */
export interface QuotaWindow {
  Pool: string // claude | agy-gemini | agy-3p
  Window: '5h' | 'week' | string
  Used: number
  Resets: number // unix s, 0 = unknown
  Minutes?: number // how long it lasts, when not 5 hours or a week (daemon 0.39)
  at: number
  read_at?: number // when the provider last said it, 0 = never (daemon 0.36)
  unknown?: boolean // renewed since then: Used is only a guess
  tofu?: number // how much of Used Tofu's agents used, estimated
}

/** How much of an agent's subscription is used, by anyone. */
export interface Account {
  pool: string
  used_5h: number
  used_week: number
  session_5h?: number // what the agent's session used of the 5 hours
  short_minutes?: number // how long its "5 hours" last, when not that (daemon 0.39)
}

export interface RunningTask {
  session: string
  project: string
  title: string
  agent: Agent
}

export interface PastTask extends Use {
  agent: string
  session: string
  project: string
  kind: string
  task: string
  started_at: number
  ended_at: number
  subagents: number
  stopped?: boolean
}

export interface UsageReport {
  windows: QuotaWindow[]
  running: RunningTask[]
  past: PastTask[]
  budget: Budget
}

export interface Agent {
  id: string
  session: string
  kind: string
  state: AgentState
  attention: boolean // finished a turn the user hasn't looked at
  subagents?: Subagent[]
  mux_session: string
  mux_window: string
  mux_pane: string
  cwd: string
  created_at: number
  updated_at: number
  ended_at?: number
  resumable?: boolean // ended, and its conversation can be continued
  task?: string // what the user gave it when adding it
  worktree?: string
  branch?: string
  stopped?: boolean // reached its budget: Tofu sends it nothing until it is raised
  alert?: 'warn' | 'sub' | string // a budget warning the user hasn't seen
  usage: Use
  cost_usd?: number // what it cost, as OpenCode reports it
  budget: Budget
  account?: Account // unknown until the agent's provider reports it
  context?: Context
  model?: string // asked for at start; '' = the agent's default
  effort?: string
  mode?: string // permission mode launched with (bypass | auto | accept-edits | plan)
  role?: string // its part in the session's team
  runtime?: 'pty' | 'acp' // psmux/tmux terminal or multiplexed ACP (ADR 0037)
  running?: { model?: string; effort?: string } // what it reports using
  approvals?: number // its handoffs waiting for the user
  waiting?: string[] // roles whose answers it waits for in `tofu team wait`
  waiting_cmd?: string // command/tool running while not spending model tokens
  quiet_since?: number // working, but nothing has moved since then: it may be stuck
  background?: string[] // what it left running when its turn ended; it goes on when that is done
  turn_tokens?: Tokens // tokens spent in the current turn while working
  available_commands?: { name: string; description?: string }[] // live ACP commands/skills
}

/** A model an agent can start with (GET /models/{kind}). */
export interface Model {
  id: string
  name: string
  // One effort of another model: agy lists "Gemini 4 Neon (High)" and its
  // other efforts as models of their own.
  base?: string
  effort?: string
}

/** A session in orchestra mode (DESIGN §9.7). */
export interface Team {
  members: Member[]
  claude_auto?: boolean // handoffs reach Claude agents without asking
  plan_first?: boolean // the orchestrator settles the architecture with the user first
  blueprint?: string // the saved blueprint it came from
  temporary?: boolean // skill-activated temporary team (ADR 0029)
  paused?: boolean // soft-paused by the user for calm worker intervention
  max_review_loops?: number // 0 = unlimited, 1..10, undefined = default 3 (ADR 0039)
}

/** A solo agent's pending request to activate a saved blueprint as a temporary
 *  team on its session (ADR 0029). */
export interface TeamRequest {
  id: string
  session: string
  agent: string
  blueprint: string
  reason?: string
  team: Team
  state: 'pending' | 'approved' | 'refused' | 'canceled' | string
  at: number
  done_at?: number
}

export interface Member {
  role: string // 'orchestrator' or the user's own
  kind: string
  model?: string
  effort?: string
  mode?: string
  max?: number
  note?: string
  reports_to?: string // its lead; '' = the orchestrator (ADR 0025)
  context?: string // the user's instructions for this role
  subagents?: boolean // it may start subagents of its own
  worktree?: boolean // each new agent gets its own git worktree and branch (ADR 0028)
  owns?: string // folders or paths this role owns (e.g. "models/, assets/")
  fresh?: boolean // clear idle agent (/clear) before each new task
  skills?: string[] // linked skill names (e.g. ["anti-slop"])
  native_agent?: boolean // sync project-local native agent file & pass --agent
  warn_pct?: number // optional 5h-window warning budget % for agents of this role
  stop_pct?: number // optional 5h-window stop cap % for agents of this role
  week_warn_pct?: number // optional weekly warning budget % for agents of this role
  week_stop_pct?: number // optional weekly stop cap % for agents of this role
  brief?: string // what a new agent of the role is told before its first task
  device?: string // target device name or tag (ADR 0027); '' = local
  fallback?: FallbackTarget[] // per-role fallback chain override (ADR 0035)
  x?: number // where it sits in the graph
  y?: number
}

/** A saved team architecture: roles, who reports to whom, instructions.
 *  No goal and no project (ADR 0025). */
export interface Blueprint {
  id: string
  name: string
  team: Team
  source: 'device' | 'project'
  created_at?: number
  updated_at?: number
}

/** A task the orchestrator handed another agent of its team. */
export interface Handoff {
  id: string
  session: string
  from: string
  by?: string // the role that handed it out
  to?: string
  role: string
  kind: string
  text: string
  state: 'approval' | 'remote' | 'starting' | 'sent' | 'working' | 'done' | 'needs_input' | 'ended' | 'refused' | 'canceled' | string
  reason?: 'question' | 'budget' | 'auth' | 'review_cap' | 'crash' | string
  at: number
  done_at?: number
  fresh?: boolean
  worktree?: string
  branch?: string
  files?: string[]
  tokens?: number
  wt_commits?: number
  wt_dirty?: number
  wt_stat?: string
  gate_alerts?: string[]
  conversation?: string // the one it was done in
  continue?: boolean // asked to go on in the same context
  verified?: 'passed' | 'failed' | '' // unset = finished, but nobody checked the work
  verified_by?: string
  verify_note?: string
  merged_at?: number
  device?: string // remote target device name/tag (ADR 0027)
  remote_session?: string
  remote_agent?: string
  remote_reply?: string
}

/** A task as the history keeps it: with what the agent answered. */
export interface DoneTask extends Handoff {
  reply?: string
  reply_cut?: boolean
}

/** One an agent had; clearing its context starts another. */
export interface PastConversation {
  id: string
  started_at: number
  title?: string
}

/** What was done in a session, or by one of its agents (ADR 0054). */
export interface WorkHistory {
  tasks: DoneTask[]
  conversations: PastConversation[] // newest first; empty without an agent
}

/** A worktree on its way into the main checkout. */
export interface MergeJob {
  worktree: string
  state: 'waiting' | 'updating' | 'checking' | 'merging' | string
  at: number
}

export interface RelayUpdate {
  state: string
  remote_session?: string
  remote_agent?: string
  reply?: string
}

export type CronRunMode = 'wake_gate' | 'script' | 'agent'
export type CronWakeOn = 'nonzero' | 'output' | 'always'

/** User-scheduled cron job (ADR 0027, ADR 0038). */
export interface Cron {
  id: string
  name: string
  project: string
  schedule: string
  enabled: boolean
  run_mode?: CronRunMode
  script_cmd?: string
  wake_on?: CronWakeOn
  notify_always?: boolean
  kind?: string
  model?: string
  effort?: string
  mode?: string
  team?: Team
  prompt?: string
  worktree?: boolean
  stop_pct?: number
  last_run_at?: number
  last_session_id?: string
  last_status?: string
  last_error?: string
  created_at?: number
  updated_at?: number
}

export interface CronRun {
  id: string
  cron_id: string
  session_id?: string
  status: 'started' | 'error' | 'skipped_clean' | 'script_ok' | 'script_failed' | string
  error?: string
  exit_code?: number
  duration_ms?: number
  output_tail?: string
  started_at: number
}

/** Reusable flow template (ADR 0027). */
export interface Recipe {
  id: string
  name: string
  description?: string
  kind?: string
  model?: string
  effort?: string
  mode?: string
  team?: Team
  prompt?: string
  worktree?: boolean
  stop_pct?: number
  created_at?: number
  updated_at?: number
}

export interface GPUInfo {
  name: string
  util_pct: number
  mem_used_mb: number
  mem_total_mb: number
}

export interface DeviceResources {
  cpu_pct: number
  ram_used_mb: number
  ram_total_mb: number
  gpus?: GPUInfo[]
  macs?: string[]
  updated_at: number
}

export interface DiffFile {
  path: string
  status: string
  added: number
  deleted: number
}

export interface DiffResult {
  branch: string
  base: string
  diff: string
  truncated?: boolean
  files: DiffFile[]
}

export interface MergeResult {
  branch: string
  into: string
  summary: string
}

export interface GitInitResult {
  branch: string
  committed_files: number
  skipped_large?: string[]
  created_ignore?: boolean
}

export interface ImportProjectResult {
  project: Project
  files: number
  restored_git: boolean
}

export interface FactoryConfig {
  enabled: boolean
  verify_cmd?: string
  max_attempts?: number
  quiet_night?: boolean
  claude_cap_pct?: number
  agy_cap_pct?: number
  branch?: string
}

export interface Memory {
  id: string
  project: string
  topic: string
  key?: string
  revisions?: number
  title: string
  body: string
  author: string
  created_at: number
  updated_at: number
}

export interface Spec {
  slug: string
  title: string
  status: 'draft' | 'approved' | 'done' | string
  updated?: string
  body: string
}

export interface CheckInfo {
  name: string
  ext: string
  timeout_sec: number
  body?: string
}

export interface CheckResult {
  name: string
  passed: boolean
  exit_code: number
  duration_ms: number
  tail?: string
}

export interface CheckSuiteReport {
  passed: boolean
  duration_ms: number
  checks: CheckResult[]
}

export interface RoleFile {
  slug: string
  kind?: string
  model?: string
  effort?: string
  mode?: string
  owns?: string
  skills?: string[]
  worktree?: boolean
  fresh?: boolean
  native_agent?: boolean
  fallback?: FallbackTarget[]
  note?: string
  body: string
}

export interface TeamMessage {
  id: string
  session: string
  from: string
  to: string
  body: string
  read_at?: number
  at: number
}

export interface CreateSessionOpts {
  project: string
  title?: string
  agent?: string
  model?: string
  effort?: string
  mode?: string
  worktree?: string
  task?: string
  team?: Team
  factory?: FactoryConfig
  limits?: LimitsPatch
}

/** One entry of a conversation (daemon/internal/agent/transcript.go). */
export interface Item {
  id: string
  kind: 'user' | 'text' | 'thinking' | 'tool' | 'result' | 'note' | string
  at?: number // unix ms
  text?: string
  cut?: boolean // the text was shortened
  images?: number // fetched one by one (Daemon.image)
  files?: number // attachments that can't be shown
  ref?: string // joins a call and its result
  error?: boolean
  tool?: Tool
}

export interface Tool {
  name: string
  kind: 'run' | 'read' | 'edit' | 'write' | 'search' | 'web' | 'agent' | 'ask' | 'plan' | 'steps' | 'internal' | 'other' | string
  title?: string
  detail?: string
  edits?: { old: string; new: string }[]
  questions?: { text: string; options: string[] | null }[]
}

/** Where a conversation stands: its goal (Claude's /goal) and the agent's
 *  own list of steps. */
export interface Progress {
  goal?: { text: string; state: 'active' | 'met' | 'failed' | string; reason?: string }
  steps?: { title: string; state: 'pending' | 'in_progress' | 'completed' | string }[]
}

export interface TranscriptPage {
  items: Item[]
  start: number
  end: number
  conversation: string // '' = the agent hasn't started one
  reset: boolean // start over: the agent is in another conversation
  progress?: Progress // as of now; not in older pages
}

/** A question an agent shows in its terminal, read from its screen. */
export interface Prompt {
  id: string
  title?: string
  body?: string
  multi: boolean
  options: PromptOption[]
  submit?: string // label for "done choosing"
}

export interface PromptOption {
  label: string
  detail?: string
  check?: boolean
  checked?: boolean
  input?: boolean
}

export interface Answer {
  id: string
  option?: number
  text?: string
  submit?: boolean
  cancel?: boolean
}

export interface TeamNote {
  id: string
  session: string
  by: string
  text: string
  at: number
}

export interface Session {
  id: string
  project: string
  title: string
  created_at: number
  updated_at: number
  ended_at?: number
  pinned?: boolean
  snoozed_until?: number
  settled?: boolean
  state: SessionState
  agents: Agent[]
  team?: Team
  handoffs?: Handoff[]
  notes?: TeamNote[]
  team_request?: TeamRequest
  factory?: FactoryConfig
  merges?: MergeJob[] // the project's merge queue, the current one first
}

export interface CatchUpStep {
  title: string
  state: 'pending' | 'in_progress' | 'completed' | string
}

export interface CatchUpCheckItem {
  name: string
  passed?: boolean
  exit_code?: number
  duration_ms?: number
}

export interface CatchUpChecks {
  configured: number
  has_run: boolean
  passed: boolean
  passed_count: number
  failed_count: number
  at?: number
  checks: CatchUpCheckItem[]
}

/** Deterministic zero-token summary of a session (GET /sessions/{s}/catchup, ADR 0039). */
export interface CatchUp {
  session: string
  project: string
  title: string
  generated_at: number
  updated_at: number
  goal?: string
  last_request?: string
  last_reply?: string
  files?: string[]
  git_branch?: string
  git_commits?: number
  git_dirty?: number
  git_stat?: string
  plan_done?: number
  plan_total?: number
  plan_steps?: CatchUpStep[]
  open_handoffs?: number
  pending_approvals?: number
  checks?: CatchUpChecks
}

export interface ModelBurn {
  kind: string
  model: string
  effort?: string
  agents: number
  total_tokens: number
  output_tokens: number
  token_share_pct: number
  share_5h: number
  avg_output_tokens: number
}

export interface OverProvisionedHit {
  agent: string
  session: string
  project: string
  title: string
  kind: string
  model: string
  effort?: string
  output_tokens: number
  total_tokens: number
  files_touched: number
  share_5h: number
  est_savings_5h: number
  suggested_target: string
}

export interface LoopHotspot {
  session: string
  project: string
  title: string
  handoffs: number
  bounces: number
  gate_failures: number
  refused: number
  review_caps: number
  tokens: number
  hot_role?: string
  sample_alerts?: string[]
}

/** Deterministic zero-token efficiency & loop-hotspot audit (GET /usage/audit, ADR 0039). */
export interface AuditReport {
  days: number
  project?: string
  total_sessions: number
  total_agents: number
  total_tokens: number
  total_share_5h: number
  estimated_savings_5h: number
  estimated_savings_pct: number
  model_breakdown: ModelBurn[]
  over_provisioned: OverProvisionedHit[]
  loop_hotspots: LoopHotspot[]
  recommendations: string[]
}

/** One page of the folder picker (ADR 0006): folder names only. */
export interface DirListing {
  home: string
  path: string // relative to home, '/'-separated
  abs: string
  parent: string
  top: boolean
  dirs: { name: string; path: string; abs: string; git: boolean }[]
}

export interface Entry {
  name: string
  path: string
  type: 'dir' | 'file'
  size: number
  mtime: number
  secret?: boolean
}

export type FileChangeStatus = 'added' | 'modified' | 'deleted' | 'renamed'

export interface FileChange {
  path: string
  status: FileChangeStatus
  kind?: 'file' | 'dir'
  size?: number
  mtime?: number
  from?: string
}

export interface ChangesReport {
  source: 'git' | 'snapshot'
  since?: number
  changes: FileChange[]
  capped?: boolean
}

export interface NotifySettings {
  on: boolean
  url: string // the ntfy server
  topic: string // works like a password
  details: boolean
  idle_after_minutes: number
}

export type FallbackMode = 'off' | 'factory' | 'both'

export interface FallbackTarget {
  kind: string
  model?: string
  effort?: string
  mode?: string
}

export interface FallbackRule {
  from_kind: string
  from_model?: string
  chain: FallbackTarget[]
}

export interface FallbackSettings {
  mode: FallbackMode
  on_quota: boolean
  on_error: boolean
  max_hops: number
  rules: FallbackRule[]
}

export interface RelayOpts {
  kind?: string
  model?: string
  effort?: string
  mode?: string
  reason?: string
}

export interface RelayResult {
  agent: Agent
  replaced: string
  reason: string
}

export type AgentRuntime = 'acp' | 'pty'

export interface RuntimeSettings {
  agy: AgentRuntime
  opencode: AgentRuntime
  codex: AgentRuntime
}

/** What the user can change on a device (daemon/internal/settings). */
export interface DeviceSettings {
  notify: NotifySettings
  power: { keep_awake: boolean; release_after_minutes: number }
  budget: Budget
  teams?: { auto_start: boolean; auto_remote_dispatch?: boolean }
  fallback?: FallbackSettings
  runtime?: RuntimeSettings
  auto_trust_projects?: boolean
  sessions_retention_days?: number
  attachments_retention_days?: number
  status: { awake: boolean; awake_error?: string; notify_error?: string }
}

export interface MCPAgentStatus {
  agent: string
  installed: boolean
  connected: boolean
  changed?: boolean
  error?: string
}

export interface CLIStatus {
  agent: string
  installed: boolean
  binary_path?: string
  version?: string
  hooks_supported?: boolean
  hooks_connected: boolean
  mcp_connected: boolean
  outdated_warning?: string
  update_hint?: string
  error?: string
}

export interface SettingsPatch {
  notify?: Partial<Pick<NotifySettings, 'on' | 'url' | 'topic' | 'details'>>
  power?: { keep_awake?: boolean }
  budget?: Partial<Omit<Budget, 'custom'>>
  teams?: { auto_start?: boolean; auto_remote_dispatch?: boolean }
  fallback?: Partial<FallbackSettings>
  runtime?: Partial<RuntimeSettings>
  auto_trust_projects?: boolean
  sessions_retention_days?: number
  attachments_retention_days?: number
}

/** A secret file without its values (daemon/internal/files/secrets.go). */
export interface SecretFile {
  etag: string
  editable: boolean
  binary?: boolean
  lines: SecretLine[]
}

export interface SecretLine {
  id: number
  kind: 'value' | 'hidden' | 'text' | string
  key?: string
  text?: string
  off?: boolean // commented out
  empty?: boolean
}

export type SecretChange = { line: number; value: string } | { line: number; remove: true } | { key: string; value: string }

/** A card of a project's board: a file in .tofu/cards (DESIGN §17). */
export type CardStatus = 'todo' | 'doing' | 'review' | 'blocked' | 'done'
export interface Card {
  id: string
  title: string
  status: CardStatus
  milestone?: string
  session?: string
  device?: string
  branch?: string
  created?: string
  depends_on?: string[]
  role?: string
  owner?: string
  verify_cmd?: string
  attempts?: number
  max_attempts?: number
  blocked_reason?: string
  body: string
  etag: string
}
export interface CardChange {
  title?: string
  status?: CardStatus
  milestone?: string
  body?: string
  role?: string
  depends_on?: string[]
  verify_cmd?: string
  max_attempts?: number
  blocked_reason?: string
}
export interface Milestone {
  title: string
  items: { text: string; done: boolean }[]
}
/** .tofu/roadmap.md; etag is "" while there is no file. */
export interface Roadmap {
  text: string
  etag: string
  milestones: Milestone[]
}
export interface StartCard {
  kind: string
  worktree: boolean
  warn_pct?: number
  stop_pct?: number
}

// Extension sharing (DESIGN §19.1, ADR 0013)
export type ExtType = 'skill' | 'mcp' | 'plugin'

export interface ExtItem {
  agent: string
  type: ExtType
  name: string
  description?: string
  transport?: 'stdio' | 'http' | 'sse' | 'ws' | 'sdk' | string
  incompatible?: Record<string, string>
  managed?: string // "synced": the agent syncs it itself
  local: boolean // kept on its device only
  hash: string
}

export interface ExtList {
  agents: string[]
  items: ExtItem[]
}

export interface ExtServer {
  transport: 'stdio' | 'http' | 'sse' | 'ws' | 'sdk'
  command?: string
  args?: string[]
  url?: string
  env?: string[] // names only: values never leave a device
  headers?: string[]
  oauth?: boolean
}

export interface ExtExport {
  type: ExtType
  files?: { path: string; data: string }[] // data is base64
  server?: ExtServer
  plugin?: { id: string; version?: string; marketplace: { name: string; source: string; repo?: string; url?: string } }
}

export interface ExtInstall extends ExtExport {
  values?: Record<string, string>
  replace?: boolean
}

// Visual Design Canvas preview proxy (ADR 0032)
export interface PreviewTargetPort {
  port: number
  label: string
  url: string
}

export interface PreviewTargetFile {
  entry: string
  label: string
}

export interface PreviewTargets {
  ports: PreviewTargetPort[]
  files: PreviewTargetFile[]
}

export interface PreviewSession {
  id: string
  nonce: string
  mode: 'port' | 'project'
  base: string
  url: string
  target: string
}

// Per-turn workspace git checkpoints (ADR 0055)
export interface Checkpoint {
  id: string
  session: string
  agent: string
  conversation?: string
  worktree?: string
  tree_sha: string
  head_sha?: string
  prompt?: string
  kind: 'turn' | 'backup' | 'manual' | string
  created_at: number
}

export interface CheckpointPreview {
  diff: string
  truncated: boolean
  files: DiffFile[]
}

export interface CheckpointRestoreResult {
  backup?: Checkpoint
  restored: string[]
  removed: string[]
  cleared?: boolean
}
