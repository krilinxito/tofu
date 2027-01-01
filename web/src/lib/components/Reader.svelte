<script lang="ts">
  import Resizer from './Resizer.svelte'
  import { widths } from '../widths.svelte'
  import Loading from './Loading.svelte'
  import { onDestroy, tick, untrack } from 'svelte'
  import { ApiError, type Daemon } from '../api'
  import { formatRestoreSummary, matchTurnCheckpoints } from '../checkpoints'
  import { clearAsk } from '../clear'
  import { commandsFor, copyToClipboard, GROUP_LABELS, matchSlashCommands, skillCommands, type AgentCommand } from '../commands'
  import { blocks, editedFiles, shots, stepTitle } from '../conversation'
  import { dialog } from '../dialog.svelte'
  import {
    ACCEPT_ATTACHMENTS,
    composeWithImages,
    extractAttachments,
    formatFileSize,
    isSupportedAttachment,
    isSupportedAudio,
    isSupportedImage,
    MAX_ATTACHMENT_BYTES,
    stripAttachmentMentions,
  } from '../images'
  import {
    activeMention,
    extractLeadingMention,
    filterAgentMentions,
    formatMentionSpec,
    insertMention,
    type AgentMentionOption,
    type ParsedMention,
  } from '../mentions'
  import { otherInboxCount } from '../inboxSidebar'
  import { splitSystemPrompt } from '../promptFold'
  import { messageQueue, type QueuedMessage } from '../queue'
  import type { Mood } from '../mood'
  import { Conversation, ConversationSlot, drafts } from '../reader.svelte'
  import { backgroundText, inBackground, kindLabel, since, runningCommand, runningText, waitingText, waitsFor } from '../sessions'
  import { app } from '../state.svelte'
  import { ORCHESTRATOR } from '../team'
  import { filesText, roleLabel, talks as teamTalks, talkState, talkTitle, taskOf } from '../teamTalk'
  import type { Agent, Answer, Checkpoint, CheckpointRestoreResult, ExtItem, Handoff, PastConversation, Prompt, Subagent } from '../types'
  import { turnTokensText } from '../usage'
  import AgentIcon from './AgentIcon.svelte'
  import Cat from './Cat.svelte'
  import type { IconName } from '../icons'
  import Icon from './Icon.svelte'
  import Markdown from './Markdown.svelte'
  import Progress from './Progress.svelte'
  import Question from './Question.svelte'
  import RewindDialog from './RewindDialog.svelte'
  import Shots from './Shots.svelte'
  import StepDetail from './StepDetail.svelte'
  import TeamLine from './TeamLine.svelte'
  import Work from './Work.svelte'

  // An agent's conversation as a chat (DESIGN §9.6). Mount it again for
  // another agent or subagent: these props pick what it follows once.
  let {
    api, session, project = '', agent, sub, past, visible = true, away = '', peers = [], agentMentions = [], prefill = null, onterminal, onresume, onclose, onhandoff, onopenfile, onmentionroute, handoffs = [], onagent,
  }: {
    api: Daemon
    session: string
    project?: string
    agent: Agent
    sub?: Subagent
    past?: PastConversation // read only: one it had before its context was cleared
    visible?: boolean
    away?: string // the name of its computer, when that doesn't answer
    peers?: { id: string; label: string; kind: string }[]
    agentMentions?: AgentMentionOption[]
    prefill?: { text: string; nonce: number } | null
    onterminal?: () => void
    onresume?: () => void | Promise<void>
    onclose?: () => void
    onhandoff?: (targetId: string, text: string) => void
    onopenfile?: (path: string) => void
    onmentionroute?: (target: ParsedMention, body: string) => Promise<boolean> | boolean
    handoffs?: Handoff[] // the tasks of its team, to tell who wrote what
    onagent?: (id: string) => void // opens another agent's chat
  } = $props()

  const agentId = $derived(agent.id)
  const agentKind = $derived(agent.kind)
  const subId = $derived(sub?.id)
  const pastId = $derived(past?.id)
  const isSub = $derived(!!sub || !!past) // read only
  const ended = $derived(agent.state === 'ended')
  const talks = $derived(!isSub && !ended) // it can be written to
  const name = $derived(kindLabel[agentKind] ?? agentKind)
  const phase = $derived(past ? 'ended' : sub ? (sub.ended_at || ended ? 'ended' : 'working') : agent.state)
  const isEnded = $derived(phase === 'ended')

  // Key Conversation only on stable identity primitives so SSE `session.updated`
  // replacements of the `agent`/`sub` objects never recreate the feed or unmount Viewer.
  const convSlot = new ConversationSlot()
  const conv = $derived(convSlot.get(api, session, agentId, subId, pastId))
  const list = $derived(blocks(conv.feed.items))
  const teamLines = $derived(isSub ? new Map() as ReturnType<typeof teamTalks> : teamTalks(list, agentId, handoffs))

  // Per-turn workspace git checkpoints (ADR 0055).
  let checkpoints = $state<Checkpoint[]>([])
  let cpSeq = 0
  let rewindTarget = $state<{ cp: Checkpoint; messageText: string } | null>(null)
  let undoNotice = $state<{ summary: string; backup?: Checkpoint } | null>(null)
  let undoing = $state(false)

  async function loadCheckpoints(currentApi: Daemon, currentSession: string, currentAgent: string) {
    const seq = ++cpSeq
    try {
      const list = await currentApi.checkpoints(currentSession, currentAgent)
      if (seq === cpSeq) checkpoints = list
    } catch {
      /* non-git or offline: keep empty */
    }
  }

  $effect(() => {
    const a = api
    const s = session
    const id = agentId
    void conv.feed.conversation
    void list.length
    void phase
    if (sub || !visible || away || app.hidden) return
    untrack(() => loadCheckpoints(a, s, id))
  })

  const turnCheckpoints = $derived(
    sub ? new Map<string, Checkpoint>() : matchTurnCheckpoints(list, checkpoints, pastId || conv.feed.conversation),
  )

  let lastPrefillNonce = 0
  $effect(() => {
    const p = prefill
    if (!p || !p.text || p.nonce === lastPrefillNonce || !talks || agent.stopped) return
    lastPrefillNonce = p.nonce
    untrack(() => editMessage(p.text, false))
  })

  function onRewindDone(res: CheckpointRestoreResult, prefillText: string) {
    rewindTarget = null
    const summary = formatRestoreSummary(res)
    undoNotice = { summary, backup: res.backup }
    loadCheckpoints(api, session, agentId)
    if (prefillText && talks && !agent.stopped) {
      editMessage(prefillText, false)
    }
  }

  async function undoLastRewind() {
    if (!undoNotice?.backup || undoing || agent.state === 'working') return
    undoing = true
    error = ''
    try {
      const res = await api.restoreCheckpoint(session, agentId, undoNotice.backup.id, false)
      undoNotice = { summary: `Undid rewind (${formatRestoreSummary(res).toLowerCase()})`, backup: res.backup }
      loadCheckpoints(api, session, agentId)
    } catch (e) {
      error = message(e)
    } finally {
      undoing = false
    }
  }
  // An answer the user passed on with "Send to" (SessionView.handoffTo).
  function relayedBy(text: string) {
    const m = /^From ([^\n]{1,60}):\n\n([\s\S]+)$/.exec(text)
    return m && peers.some((p) => p.label === m[1]) ? { from: m[1], text: m[2] } : undefined
  }
  let whole = $state<Record<string, boolean>>({}) // long messages shown in full
  const isLong = (text: string) => text.length > 1500 || text.split('\n').length > 18

  $effect(() => {
    const c = conv
    void app.wake
    if (!visible || app.hidden) return
    const follow = !isEnded
    untrack(() => c.start(follow))
    return () => c.stop()
  })

  // --- the column beside the chat, where there's room for one ---

  let width = $state(0)
  let wide = $state(false)
  $effect(() => {
    if (width) wide = width >= 940 // 0 = hidden: keep what it was
  })
  const hasProgress = $derived(!!conv.progress.goal || !!conv.progress.steps?.length)
  let picked = $state('')
  const step = $derived.by(() => {
    if (!picked || !wide) return undefined
    for (const b of list) if (b.type === 'work') for (const s of b.steps) if (s.item.id === picked) return s
  })
  const busyNow = $derived(phase !== 'idle' && phase !== 'ended')

  // --- scrolling: stay at the end unless the user went up ---

  let scroller: HTMLDivElement | undefined = $state()
  let content: HTMLDivElement | undefined = $state()
  let stick = $state(true)
  let lastSize = ''

  function toEnd() {
    if (scroller) scroller.scrollTop = scroller.scrollHeight
    stick = true
  }
  $effect(() => {
    if (!scroller || !content) return
    const ro = new ResizeObserver(() => stick && toEnd())
    ro.observe(scroller)
    ro.observe(content)
    return () => ro.disconnect()
  })
  function onscroll() {
    const s = scroller!
    if (!s.clientHeight) return // hidden
    // The layout changing under it also scrolls; only the user lets go.
    const size = `${s.scrollHeight} ${s.clientHeight}`
    if (size !== lastSize && stick) toEnd()
    else stick = s.scrollHeight - s.scrollTop - s.clientHeight < 60
    lastSize = size
    if (s.scrollTop < 300) older()
  }
  async function older() {
    if (conv.loadingOlder || !conv.more || !scroller) return
    await conv.older()
    if (!scroller) return
    const fromEnd = scroller.scrollHeight - scroller.scrollTop
    await tick()
    if (!stick && scroller) scroller.scrollTop = scroller.scrollHeight - fromEnd
  }
  // A page can be shorter than the screen.
  $effect(() => {
    if (conv.status === 'live' && conv.more && list.length && scroller && scroller.clientHeight && scroller.scrollHeight <= scroller.clientHeight + 300) older()
  })

  // --- the question the agent is asking ---

  let prompt = $state.raw<Prompt | null>(null)
  let misses = $state(0)
  let look = $state(0) // bumped to look for one the state doesn't tell about
  let busy = $state(false)
  const asking = $derived(talks && agent.state === 'needs_input')

  $effect(() => {
    if (!talks || !visible || app.hidden) return
    if (!asking && !look) return
    return untrack(() => watchPrompt(asking))
  })

  function watchPrompt(asked: boolean) {
    let on = true
    let timer = 0
    let tries = 0
    misses = 0
    const check = async () => {
      if (!busy) {
        const p = await api.prompt(session, agent.id).catch(() => undefined)
        if (!on) return
        if (!busy && p !== undefined) {
          if (p?.id !== prompt?.id) prompt = p
          misses = p ? 0 : misses + 1
        }
      }
      tries++
      if (asked || prompt || tries < 6) timer = window.setTimeout(check, prompt ? 1500 : tries < 8 ? 400 : 2000)
      else look = 0
    }
    check()
    return () => {
      on = false
      clearTimeout(timer)
      prompt = null
    }
  }

  async function trustAndEnableAutoTrust(option: number) {
    if (!prompt) return
    const id = prompt.id
    try {
      await api.changeSettings({ auto_trust_projects: true })
    } catch {
      /* still answer this prompt even if settings write fails */
    }
    await answer({ id, option })
  }

  const nextInboxWaiting = $derived(
    talks && visible ? otherInboxCount(app.devices, { device: api.dev.url, session, agent: agent.id }) : 0,
  )

  async function answer(a: Answer, jump = false) {
    busy = true
    error = ''
    try {
      prompt = await api.answer(session, agent.id, a)
      misses = 0
      if (jump && !prompt) {
        app.jumpInbox(1, true, agent.id)
      }
    } catch (e) {
      error = message(e)
      prompt = await api.prompt(session, agent.id).catch(() => prompt)
      if (!prompt) error = '' // answered already, on another screen or in the terminal
    } finally {
      busy = false
    }
  }

  // --- writing ---

  // svelte-ignore state_referenced_locally
  let text = $state(drafts.get(agent.id) ?? '')
  let box: HTMLTextAreaElement | undefined = $state()
  let fileInput: HTMLInputElement | undefined = $state()
  let error = $state('')
  let stopping = $state(false)
  let resuming = $state(false)
  let uploading = $state(false)
  let dragging = $state(false)
  let dragDepth = 0
  let attached = $state<{ id: number; file: File; url?: string; name: string; isImage: boolean; isAudio: boolean; size: number }[]>([])
  let nextAtt = 0
  let copiedKey = $state('')
  let copyTimer = 0
  let cmdOpen = $state(false)
  let addOpen = $state(false) // the menu with what can go in a message
  let slashIndex = $state(0)
  let extItems = $state<ExtItem[]>([])
  let cursor = $state(0)
  let mentionFiles = $state<string[]>([])
  let mentionIndex = $state(0)
  let mentionDismissed = $state(false)
  let paletteEl: HTMLDivElement | undefined = $state()
  const touch = matchMedia('(pointer: coarse)').matches

  $effect(() => {
    const a = api
    const k = agentKind
    if (isSub || (k !== 'claude' && k !== 'agy')) {
      extItems = []
      return
    }
    let alive = true
    a.extensions()
      .then((res) => {
        if (alive) extItems = res.items ?? []
      })
      .catch(() => {})
    return () => {
      alive = false
    }
  })

  const skillCmds = $derived.by(() => {
    const base = skillCommands(extItems, agent.kind)
    const acp = agent.available_commands
    if (!acp?.length) return base
    const seen = new Set(base.map((c) => c.send?.toLowerCase() ?? c.label.toLowerCase()))
    const merged = [...base]
    for (const c of acp) {
      const send = c.name.startsWith('/') ? c.name : `/${c.name}`
      if (seen.has(send.toLowerCase())) continue
      seen.add(send.toLowerCase())
      merged.push({
        id: `acp-${c.name}`,
        label: send,
        description: c.description || 'ACP command',
        group: 'skills',
        send,
        fill: true,
      })
    }
    return merged
  })
  const allCommands = $derived(commandsFor(agent.kind, 'chat', skillCmds))
  const slashMatches = $derived(talks && !agent.stopped ? matchSlashCommands(agent.kind, text, skillCmds) : [])
  const mentionSpan = $derived(
    talks && !agent.stopped && !slashMatches.length && !mentionDismissed ? activeMention(text, cursor) : null,
  )
  const matchedAgents = $derived(mentionSpan ? filterAgentMentions(agentMentions, mentionSpan.query, 6) : [])
  const totalMentions = $derived(matchedAgents.length + mentionFiles.length)

  $effect(() => {
    const span = mentionSpan
    const p = project
    const a = api
    if (!span || !p) {
      mentionFiles = []
      return
    }
    const ctl = new AbortController()
    const timer = window.setTimeout(() => {
      a.searchFiles(p, span.query, ctl.signal)
        .then((paths) => {
          if (!ctl.signal.aborted) {
            const next = paths.slice(0, 12)
            mentionFiles = next
            const total = matchedAgents.length + next.length
            if (mentionIndex >= total) mentionIndex = 0
          }
        })
        .catch(() => {})
    }, 60)
    return () => {
      clearTimeout(timer)
      ctl.abort()
    }
  })

  async function pickMention(path: string) {
    if (!mentionSpan) return
    const res = insertMention(text, mentionSpan, path)
    text = res.text
    cursor = res.cursor
    mentionFiles = []
    await tick()
    if (box) {
      box.focus()
      box.selectionStart = box.selectionEnd = res.cursor
    }
  }

  function onInputCursor() {
    if (!box) return
    mentionDismissed = false
    cursor = box.selectionStart ?? text.length
    mentionIndex = 0
  }

  function syncCursor(e?: Event) {
    if (!box) return
    if (
      e instanceof KeyboardEvent &&
      (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Escape' || e.key === 'Enter' || e.key === 'Tab')
    ) {
      return
    }
    const next = box.selectionStart ?? text.length
    if (next !== cursor) {
      mentionDismissed = false
      cursor = next
      mentionIndex = 0
    }
  }

  $effect(() => {
    void mentionIndex
    void slashIndex
    paletteEl?.querySelector<HTMLElement>('.cmd-row.sel')?.scrollIntoView({ block: 'nearest' })
  })
  const lastUserKey = $derived.by(() => {
    for (let i = list.length - 1; i >= 0; i--) {
      if (list[i].type === 'user' && (list[i] as { item: { text?: string } }).item.text?.trim()) return list[i].key
    }
    return ''
  })
  const lastUserText = $derived.by(() => {
    for (let i = conv.pending.length - 1; i >= 0; i--) {
      if (conv.pending[i].text.trim()) return conv.pending[i].text.trim()
    }
    for (let i = list.length - 1; i >= 0; i--) {
      const b = list[i]
      if (b.type === 'user' && b.item.text?.trim()) return b.item.text.trim()
    }
    return ''
  })

  $effect(() => {
    void slashMatches.length
    slashIndex = 0
  })

  async function copyMsg(key: string, value: string) {
    if (!(await copyToClipboard(value))) return
    copiedKey = key
    clearTimeout(copyTimer)
    copyTimer = window.setTimeout(() => (copiedKey = ''), 1500)
  }

  async function editMessage(value: string, stopFirst = false) {
    if (!talks || agent.stopped) return
    if (stopFirst && agent.state === 'working' && !stopping) {
      await stop()
    }
    text = value
    cmdOpen = false
    await tick()
    if (box) {
      box.focus()
      box.selectionStart = box.selectionEnd = box.value.length
    }
  }

  async function runCommand(cmd: AgentCommand) {
    cmdOpen = false
    if (!talks || agent.stopped) return
    if (cmd.idleOnly && agent.state !== 'idle') {
      error = `${cmd.label} only runs while ${name} is idle`
      return
    }
    if (cmd.confirm) {
      const ok = await dialog.confirm(
        cmd.id === 'clear'
          ? clearAsk(name, agent)
          : { title: `Run ${cmd.label}?`, body: cmd.description, ok: `Run ${cmd.label}`, danger: true },
      )
      if (!ok) return
    }
    if (cmd.keys?.length) {
      error = ''
      await api.keys(session, agent.id, ...cmd.keys).catch((e) => (error = message(e)))
      return
    }
    if (!cmd.send) return
    if (cmd.fill) {
      text = `${cmd.send} `
      await tick()
      if (box) {
        box.focus()
        box.selectionStart = box.selectionEnd = box.value.length
      }
      return
    }
    text = ''
    error = ''
    toEnd()
    try {
      const id = await conv.send(cmd.send, started)
      if (cmd.menu || cmd.send.startsWith('/')) look++
      forget(id)
    } catch (e) {
      error = message(e)
      if (e instanceof ApiError && e.status === 409) look++
    }
  }

  function addAttachments(files: File[]) {
    if (!talks || agent.stopped) return
    error = ''
    for (const file of files) {
      if (!isSupportedAttachment(file)) {
        error = 'Unsupported file type (use PDF, Office docs, text, CSV, JSON, code, audio or images)'
        continue
      }
      if (file.size > MAX_ATTACHMENT_BYTES) {
        error = 'File is too large (25 MB max)'
        continue
      }
      const isImage = isSupportedImage(file)
      const isAudio = !isImage && isSupportedAudio(file)
      attached = [
        ...attached,
        {
          id: ++nextAtt,
          file,
          url: isImage ? URL.createObjectURL(file) : undefined,
          name: file.name || (isImage ? 'image.png' : isAudio ? 'audio.mp3' : 'document.txt'),
          isImage,
          isAudio,
          size: file.size,
        },
      ]
    }
  }
  function removeAttachment(id: number) {
    const item = attached.find((x) => x.id === id)
    if (item?.url) URL.revokeObjectURL(item.url)
    attached = attached.filter((x) => x.id !== id)
  }
  function clearAttachments() {
    for (const x of attached) if (x.url) URL.revokeObjectURL(x.url)
    attached = []
  }
  function onpaste(e: ClipboardEvent) {
    if (!visible || !talks || agent.stopped) return
    const target = e.target as HTMLElement | null
    if (target && target !== box && target.matches('input, textarea')) return
    const files = extractAttachments(e.clipboardData)
    if (!files.length) return
    if (!(e.clipboardData?.getData('text/plain') ?? '').trim()) e.preventDefault()
    addAttachments(files)
  }
  function onpickfiles(e: Event) {
    const input = e.currentTarget as HTMLInputElement
    if (input.files?.length) addAttachments(Array.from(input.files))
    input.value = ''
  }
  function ondragenter(e: DragEvent) {
    if (!talks || agent.stopped || !e.dataTransfer?.types?.includes('Files')) return
    e.preventDefault()
    dragDepth++
    dragging = true
  }
  function ondragover(e: DragEvent) {
    if (!talks || agent.stopped || !e.dataTransfer?.types?.includes('Files')) return
    e.preventDefault()
    if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy'
  }
  function ondragleave() {
    if (dragDepth > 0 && --dragDepth === 0) dragging = false
  }
  function ondrop(e: DragEvent) {
    dragDepth = 0
    dragging = false
    if (!talks || agent.stopped) return
    const files = extractAttachments(e.dataTransfer)
    if (!files.length) return
    e.preventDefault()
    addAttachments(files)
  }

  $effect(() => {
    if (text) drafts.set(agent.id, text)
    else drafts.delete(agent.id)
  })
  $effect(() => {
    void text
    if (!box || !visible) return
    box.style.height = 'auto'
    box.style.height = `${box.scrollHeight}px`
    // Rounding must not leave a scrollbar next to a single line.
    box.style.overflowY = box.scrollHeight > box.clientHeight + 2 ? 'auto' : 'hidden'
  })

  // Only the daemon's own words are worth showing.
  const message = (e: unknown) => (e instanceof ApiError ? e.message.replace(/^\w[\w ]*: /, '') : `Can’t reach ${api.dev.name || 'the device'}`)

  // Keys sent while an agent starts could land on its first dialog. One that
  // doesn't report its state (no `tofu integrate`) never stops "starting".
  async function started() {
    for (let i = 0; i < 24 && agent.state === 'starting'; i++) await new Promise((r) => setTimeout(r, 250))
  }

  let queueTick = $state(0)
  let draining = $state(false)
  const queued = $derived.by((): QueuedMessage[] => {
    void queueTick
    return isSub ? [] : messageQueue.list(agent.id)
  })
  const queuePaused = $derived.by(() => {
    void queueTick
    return isSub ? '' : messageQueue.pausedError(agent.id)
  })
  $effect(() => messageQueue.subscribe(() => queueTick++))

  // Deliver the next queued user message as soon as the agent returns to idle (ADR 0031).
  // Pauses on failure instead of re-queueing into a tight infinite retry loop.
  $effect(() => {
    if (!talks || agent.stopped || prompt || draining || queuePaused || agent.state !== 'idle' || !queued.length) return
    const next = messageQueue.shift(agent.id)
    if (!next) return
    draining = true
    error = ''
    toEnd()
    conv
      .send(next.text, started)
      .then((id) => {
        if (next.text.startsWith('/')) look++
        forget(id)
      })
      .catch((e) => {
        const msg = message(e)
        if (e instanceof ApiError && e.status === 409 && /still working/i.test(msg)) {
          messageQueue.unshift(agent.id, next)
          return
        }
        error = msg
        messageQueue.unshift(agent.id, next)
        messageQueue.pause(agent.id, msg)
        if (e instanceof ApiError && e.status === 409) look++
      })
      .finally(() => {
        draining = false
      })
  })

  async function sendQueuedNow(item: QueuedMessage) {
    if (!talks || agent.stopped) return
    messageQueue.remove(agent.id, item.id)
    messageQueue.resume(agent.id)
    error = ''
    toEnd()
    try {
      const id = await conv.send(item.text, started)
      if (item.text.startsWith('/')) look++
      forget(id)
    } catch (e) {
      const msg = message(e)
      if (e instanceof ApiError && e.status === 409 && /still working/i.test(msg)) {
        messageQueue.unshift(agent.id, item)
        return
      }
      error = msg
      messageQueue.unshift(agent.id, item)
      messageQueue.pause(agent.id, msg)
      if (e instanceof ApiError && e.status === 409) look++
    }
  }

  async function editQueued(item: QueuedMessage) {
    messageQueue.remove(agent.id, item.id)
    text = text.trim() ? `${item.text}\n${text}` : item.text
    await tick()
    if (box) {
      box.focus()
      box.selectionStart = box.selectionEnd = box.value.length
    }
  }

  async function send(jump = false) {
    const t = text.trim()
    const items = [...attached]
    if ((!t && !items.length) || !talks || uploading) return
    error = ''
    let mentions: string[] = []
    if (items.length) {
      uploading = true
      try {
        mentions = await Promise.all(items.map((x) => api.uploadAttachment(session, agent.id, x.file).then((r) => r.mention)))
      } catch (e) {
        error = message(e)
        uploading = false
        return
      }
      uploading = false
    }
    const body = composeWithImages(t, mentions)
    // Chat-First @mention routing (ADR 0036): `@coder fix bug` or `@neon write shaders`
    if (onmentionroute && agentMentions.length) {
      const hit = extractLeadingMention(body, agentMentions)
      if (hit && hit.option.agentId !== agent.id) {
        text = ''
        clearAttachments()
        try {
          const handled = await onmentionroute(hit.option, hit.body)
          if (handled) {
            if (jump) app.jumpInbox(1, true, agent.id)
            return
          }
        } catch (e) {
          error = message(e)
          text = body
          return
        }
        text = body
      }
    }
    text = ''
    clearAttachments()
    // While working or starting, queue regular user messages instead of interrupting or losing thought.
    if ((agent.state === 'working' || agent.state === 'starting') && !t.startsWith('/')) {
      messageQueue.enqueue(agent.id, body)
      if (jump) app.jumpInbox(1, true, agent.id)
      return
    }
    toEnd()
    try {
      const id = await conv.send(body, started)
      if (t.startsWith('/')) look++ // it may open a menu
      forget(id)
      if (jump) app.jumpInbox(1, true, agent.id)
    } catch (e) {
      const msg = message(e)
      if (e instanceof ApiError && e.status === 409 && /still working/i.test(msg)) {
        messageQueue.enqueue(agent.id, body)
        if (jump) app.jumpInbox(1, true, agent.id)
        return
      }
      error = msg
      text = text ? `${body}\n${text}` : body
      if (e instanceof ApiError && e.status === 409) look++
    }
  }
  // Commands such as /help never reach the conversation.
  const timers = new Set<number>()
  function forget(id: number) {
    const t = window.setTimeout(() => {
      timers.delete(t)
      if (agent.state === 'idle' || agent.state === 'ended') conv.drop(id)
      else forget(id)
    }, 6000)
    timers.add(t)
  }
  onDestroy(() => {
    timers.forEach(clearTimeout)
    clearTimeout(copyTimer)
    clearAttachments()
    convSlot.dispose()
  })

  async function stop() {
    stopping = true
    setTimeout(() => (stopping = false), 2000) // a second Escape means something else
    await api.keys(session, agent.id, 'Escape').catch((e) => (error = message(e)))
  }
  function onkeydown(e: KeyboardEvent) {
    if (slashMatches.length) {
      if (e.key === 'ArrowDown') {
        e.preventDefault()
        slashIndex = (slashIndex + 1) % slashMatches.length
        return
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault()
        slashIndex = (slashIndex - 1 + slashMatches.length) % slashMatches.length
        return
      }
      if (e.key === 'Tab' || (e.key === 'Enter' && !e.shiftKey && !e.isComposing && !touch)) {
        e.preventDefault()
        runCommand(slashMatches[slashIndex] ?? slashMatches[0])
        return
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        text = ''
        return
      }
    }
    if (mentionSpan && totalMentions > 0) {
      if (e.key === 'ArrowDown') {
        e.preventDefault()
        mentionIndex = (mentionIndex + 1) % totalMentions
        return
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault()
        mentionIndex = (mentionIndex - 1 + totalMentions) % totalMentions
        return
      }
      if (e.key === 'Tab' || (e.key === 'Enter' && !e.shiftKey && !e.isComposing && !touch)) {
        e.preventDefault()
        const idx = Math.min(mentionIndex, totalMentions - 1)
        if (idx < matchedAgents.length) {
          pickMention(matchedAgents[idx].handle)
        } else {
          pickMention(mentionFiles[idx - matchedAgents.length] ?? mentionFiles[0])
        }
        return
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        mentionDismissed = true
        mentionFiles = []
        return
      }
    }
    if (e.key === 'Escape' && addOpen) {
      e.preventDefault()
      addOpen = false
      return
    }
    if (e.key === 'Escape' && cmdOpen) {
      e.preventDefault()
      cmdOpen = false
      return
    }
    // Alt+Up in an empty composer pulls the last sent prompt back for quick editing (ADR 0031).
    if (e.altKey && e.key === 'ArrowUp' && !text.trim() && lastUserText && talks && !agent.stopped) {
      e.preventDefault()
      editMessage(lastUserText, false)
      return
    }
    if (e.key === 'Escape' && !step && agent.state === 'working' && !stopping) stop()
    // Ctrl+Enter / Cmd+Enter sends and jumps immediately to the next actionable inbox item (ADR 0039).
    if ((e.ctrlKey || e.metaKey) && e.key === 'Enter' && !e.shiftKey && !e.altKey && !e.isComposing && !touch) {
      e.preventDefault()
      send(true)
      return
    }
    // On a phone, Enter starts a new line: there's a button to send.
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && !touch) {
      e.preventDefault()
      send()
    }
  }

  // With a keyboard at hand, writing needs no click first.
  $effect(() => {
    if (box && visible && !touch && !document.activeElement?.matches('input, textarea')) box.focus({ preventScroll: true })
  })

  const trouble: Record<string, string> = {
    error: 'Something went wrong',
    auth_required: 'Sign in from the terminal',
    over_limit: 'Stopped at a limit',
  }
  // Detect an open shell command in the live transcript too, so waiting works
  // immediately even if PreToolUse wasn't integrated yet.
  const openRun = $derived.by(() => {
    if (phase !== 'working' || isSub) return ''
    if ((agent.subagents ?? []).some((s) => !s.ended_at)) return ''
    const last = list[list.length - 1]
    if (!last || last.type !== 'work') return ''
    const s = last.steps[last.steps.length - 1]
    if (!s || s.result || s.item.tool?.kind !== 'run') return ''
    return stepTitle(s) || 'command'
  })
  const turnTok = $derived(isSub ? null : turnTokensText(agent.turn_tokens))
  const line = $derived.by((): { mood: Mood; text: string } | null => {
    // What it last said it did is old news when its computer is gone.
    if (away && phase !== 'ended') return { mood: 'grumpy', text: `Can’t reach ${away}` }
    // In `tofu team wait` it only waits for its team (DESIGN §9.7).
    const waits = isSub ? [] : waitsFor(agent)
    if (phase === 'working' && waits.length) return { mood: 'thinking', text: `${waitingText(waits)}…` }
    const cmd = isSub ? '' : runningCommand(agent) || openRun
    if (phase === 'working' && cmd) return { mood: 'coding', text: `${runningText(cmd)}…` }
    // Between an answer and the agent's next move it's working too.
    if (phase === 'working' || (asking && !prompt && misses <= 3)) return { mood: 'walking', text: 'Working…' }
    if (phase === 'starting') return { mood: 'stretch', text: 'Waking up…' }
    if (trouble[phase]) return { mood: 'grumpy', text: trouble[phase] }
    // Its turn is over, but it goes on by itself when this is done.
    if (!isSub && inBackground(agent).length) return { mood: 'thinking', text: `${backgroundText(agent.background!)}…` }
    return null
  })
  // An agent that never reports back isn't set up for Tofu (`tofu integrate`).
  let silent = $state(false)
  $effect(() => {
    if (phase !== 'starting' || prompt) return
    const t = window.setTimeout(() => (silent = true), 20_000)
    return () => {
      clearTimeout(t)
      silent = false
    }
  })

  const empty = $derived(conv.status !== 'loading' && !list.length && !conv.pending.length)
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && visible && (picked = '')} {onpaste} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="reader" class:hidden={!visible} class:dragging bind:clientWidth={width} {ondragenter} {ondragover} {ondragleave} {ondrop}>
  <div class="main">
    {#if sub}
      <div class="subhead">
        <Icon name="bot" size={15} />
        <span class="subtitle">{sub.description || sub.type || 'Subagent'}</span>
        <button class="btn icon" title="Close" onclick={onclose}><Icon name="x" /></button>
      </div>
    {/if}

    {#if past}
      <div class="subhead">
        <Icon name="clock" size={15} />
        <span class="subtitle">{past.title || 'An earlier conversation'}</span>
        <button class="btn outline" onclick={onclose}><Icon name="arrow-left" size={13} />Back</button>
      </div>
    {/if}

    {#if hasProgress && (!wide || step)}<Progress progress={conv.progress} live={phase === 'working'} line />{/if}

    <div class="scroller scroll" bind:this={scroller} {onscroll}>
      <div class="content" bind:this={content}>
        {#if conv.status === 'failed'}
          <div class="blank"><Cat mood="grumpy" size={96} /><p>{conv.error}</p></div>
        {:else if conv.status === 'loading'}
          <div class="blank wait"><Cat mood="stretch" size={96} /></div>
        {:else if empty && !line && !prompt}
          <div class="blank"><Cat mood={ended ? 'sleepy' : 'coding'} size={96} /><p>{ended || isSub ? 'Nothing here' : 'Ready when you are'}</p></div>
        {/if}
        {#if conv.more && list.length}<div class="older wait"><Loading size={32} text="Loading earlier messages…" /></div>{/if}

        {#each list as b, i (b.key)}
          {#if b.type === 'work'}
            {@const touched = editedFiles(b.steps)}
            <Work
              {conv}
              steps={b.steps}
              live={i === list.length - 1 && busyNow}
              tail={wide ? 8 : 2}
              {picked}
              onpick={wide ? (id) => (picked = picked === id ? '' : id) : undefined}
            />
            {#if touched.length && onopenfile}
              <div class="turn-files">
                <Icon name="file-text" size={12} />
                {#each touched.slice(0, 4) as fp (fp)}
                  <button type="button" class="tf-chip mono" title={fp} onclick={() => onopenfile(fp)}>
                    {fp.split('/').pop() || fp}
                  </button>
                {/each}
                {#if touched.length > 4}
                  <span class="muted small">+{touched.length - 4} more</span>
                {/if}
              </div>
            {/if}
          {:else if b.type === 'user'}
            {@const msgText = (b.item.text ?? '').trim()}
            {@const folded = splitSystemPrompt(msgText)}
            {@const task = isSub ? undefined : taskOf(msgText, !!b.item.cut, b.item.at, agent.id, handoffs)}
            {@const relayed = task ? undefined : relayedBy(msgText)}
            {@const rawBody = folded.systemBlock ? folded.userBody : msgText}
            {@const parsedAtt = stripAttachmentMentions(rawBody)}
            {@const displayBody = parsedAtt.text}
            {@const chipAtts = b.item.images ? parsedAtt.attachments.filter((a) => a.kind !== 'image') : parsedAtt.attachments}
            {@const showGenericFile = !!b.item.files && chipAtts.length === 0}
            {@const hasBubble = !!(displayBody || chipAtts.length || showGenericFile || b.item.cut)}
            {@const isLastUser = b.key === lastUserKey}
            {@const turnCp = turnCheckpoints.get(b.key)}
            {#if b.item.images}<div class="sent"><Shots {conv} shots={shots(b.item)} /></div>{/if}
            {#if task || relayed}
              <TeamLine
                from={task ? roleLabel(task.by || ORCHESTRATOR) : relayed!.from}
                to={agent.role ? roleLabel(agent.role) : name}
                title={talkTitle(task?.text ?? relayed!.text)}
                text={task?.text ?? relayed!.text}
                onopen={task && task.from !== agent.id && onagent ? () => onagent(task.from) : undefined}
                openLabel={task ? `Open ${roleLabel(task.by || ORCHESTRATOR)}’s chat` : ''}
              >
                {#if task && folded.systemBlock}
                  <details class="sys-fold left">
                    <summary class="sys-badge"><Icon name="chevron-right" size={11} /><span>{folded.metaBadge}</span></summary>
                    <pre class="sys-pre">{folded.systemBlock}</pre>
                  </details>
                {/if}
              </TeamLine>
            {:else if folded.systemBlock || hasBubble}
              <div class="user-wrap">
                {#if folded.systemBlock}
                  <details class="sys-fold">
                    <summary class="sys-badge">
                      <Icon name="chevron-right" size={11} />
                      <span>{folded.metaBadge}</span>
                    </summary>
                    <pre class="sys-pre">{folded.systemBlock}</pre>
                  </details>
                {/if}
                {#if hasBubble}
                  <div class="user" title={b.item.at ? new Date(b.item.at).toLocaleString() : undefined}>
                    {#if chipAtts.length}
                      <div class="user-atts">
                        {#each chipAtts as att (att.path)}
                          {#if onopenfile}
                            <button type="button" class="user-att" title={att.path} onclick={() => onopenfile(att.path)}>
                              <Icon name={att.kind === 'image' ? 'image' : att.kind === 'audio' ? 'volume-2' : 'file-text'} size={13} />
                              <span>{att.label}</span>
                            </button>
                          {:else}
                            <span class="user-att" title={att.path}>
                              <Icon name={att.kind === 'image' ? 'image' : att.kind === 'audio' ? 'volume-2' : 'file-text'} size={13} />
                              <span>{att.label}</span>
                            </span>
                          {/if}
                        {/each}
                      </div>
                    {/if}
                    {#if displayBody}
                      <span class="user-text" class:clamped={isLong(displayBody) && !whole[b.key]}>{displayBody}</span>
                      {#if isLong(displayBody)}
                        <button type="button" class="more-text" onclick={() => (whole[b.key] = !whole[b.key])}>{whole[b.key] ? 'Show less' : 'Show more'}</button>
                      {/if}
                    {/if}
                    {#if showGenericFile}<span class="attached"><Icon name="file" size={13} />{b.item.files && b.item.files > 1 ? `${b.item.files} files` : 'File'}</span>{/if}
                    {#if b.item.cut}<span class="attached">Shortened</span>{/if}
                  </div>
                {/if}
                {#if rawBody || msgText}
                  <div class="msg-acts right">
                    <button class="act" title="Copy message" onclick={() => copyMsg(b.key, displayBody || rawBody || msgText)}>
                      <Icon name={copiedKey === b.key ? 'check' : 'copy'} size={13} />
                    </button>
                    {#if talks && !agent.stopped}
                      <button
                        class="act"
                        title={isLastUser && agent.state === 'working' ? 'Stop and edit message' : 'Edit and resend'}
                        onclick={() => editMessage(rawBody || msgText, isLastUser && agent.state === 'working')}
                      >
                        <Icon name="pencil" size={13} />
                        {#if isLastUser && agent.state === 'working'}<span>Stop &amp; edit</span>{/if}
                      </button>
                    {/if}
                    {#if turnCp && !away}
                      <button
                        class="act"
                        title={agent.state === 'working' ? 'Wait for the agent to finish before restoring files' : 'Restore files to before this message'}
                        disabled={agent.state === 'working'}
                        onclick={() => (rewindTarget = { cp: turnCp, messageText: rawBody || msgText })}
                      >
                        <Icon name="rotate-ccw" size={13} />
                      </button>
                    {/if}
                  </div>
                {/if}
              </div>
            {/if}
          {:else if b.type === 'note'}
            <p class="note" class:err={b.item.error} title={b.item.text}>{b.item.text}</p>
          {:else if b.type === 'plan'}
            <div class="plan"><Markdown text={b.item.tool?.detail ?? ''} /></div>
          {:else}
            {@const ansText = b.item.text ?? ''}
            <div class="assistant-wrap">
              <Markdown text={ansText} />
              {#if ansText.trim()}
                <div class="msg-acts">
                  <button class="act" title="Copy response" onclick={() => copyMsg(b.key, ansText)}>
                    <Icon name={copiedKey === b.key ? 'check' : 'copy'} size={13} />
                    {#if copiedKey === b.key}<span>Copied</span>{/if}
                  </button>
                  {#if !isSub && onhandoff && peers.length}
                    {#each peers.slice(0, 3) as peer (peer.id)}
                      <button
                        class="act handoff"
                        title={`Send this response to ${peer.label} (queues if busy)`}
                        onclick={() => onhandoff(peer.id, ansText)}
                      >
                        <Icon name="send" size={12} />
                        <span>Send to {peer.label}</span>
                      </button>
                    {/each}
                  {/if}
                </div>
              {/if}
            </div>
          {/if}
          {#each teamLines.get(b.key) ?? [] as t (t.id)}
            {@const other = t.way === 'gave' ? t.h.to : t.h.from}
            {@const otherRole = roleLabel(t.way === 'gave' ? t.h.role : t.h.by || ORCHESTRATOR)}
            <TeamLine
              from={roleLabel(t.way === 'gave' ? t.h.by || ORCHESTRATOR : t.h.role)}
              to={otherRole}
              title={t.way === 'gave' ? talkTitle(t.h.text) : 'Sent its answer back'}
              state={t.way === 'gave' ? talkState(t.h) : filesText(t.h)}
              tone={['approval', 'needs_input'].includes(t.h.state) ? 'ask' : t.h.state === 'working' ? 'work' : ''}
              text={t.way === 'gave' ? t.h.text : (t.h.files ?? []).join('\n')}
              onopen={other && onagent ? () => onagent(other) : undefined}
              openLabel={`Open ${otherRole}’s chat`}
            />
          {/each}
        {/each}
        {#each conv.pending as p (p.id)}
          {@const pendingAtt = stripAttachmentMentions(p.text)}
          <div class="user-wrap">
            <div class="user pending">
              {#if pendingAtt.attachments.length}
                <div class="user-atts">
                  {#each pendingAtt.attachments as att (att.path)}
                    <span class="user-att" title={att.path}>
                      <Icon name={att.kind === 'image' ? 'image' : att.kind === 'audio' ? 'volume-2' : 'file-text'} size={13} />
                      <span>{att.label}</span>
                    </span>
                  {/each}
                </div>
              {/if}
              {#if pendingAtt.text}<span class="user-text">{pendingAtt.text}</span>{/if}
            </div>
            <div class="msg-acts right">
              <button class="act" title="Copy message" onclick={() => copyMsg(`p:${p.id}`, pendingAtt.text || p.text)}>
                <Icon name={copiedKey === `p:${p.id}` ? 'check' : 'copy'} size={13} />
              </button>
              {#if talks && !agent.stopped}
                <button class="act" title="Stop and edit message" onclick={() => editMessage(p.text, agent.state === 'working')}>
                  <Icon name="pencil" size={13} /><span>Stop &amp; edit</span>
                </button>
              {/if}
            </div>
          </div>
        {/each}
        {#if line}
          <div class="status">
            <Cat mood={line.mood} size={40} />
            <span class="st-text">{line.text}</span>
            {#if line.mood === 'walking' && turnTok}
              <span class="tok mono" title={turnTok.title}>{turnTok.label}</span>
            {/if}
          </div>
        {/if}
        {#if silent}
          <div class="silent">
            <span>Nothing from {name} yet. If it’s running in its terminal, run <code>tofu integrate</code> on that device and start it again.</span>
            {#if onterminal}<button class="btn outline" onclick={onterminal}><Icon name="terminal" size={14} />Open terminal</button>{/if}
          </div>
        {/if}
      </div>
    </div>

    <div class="bottom">
      {#if !stick && !prompt}
        <button class="down surface" title="Latest" onclick={toEnd}><Icon name="arrow-down" /></button>
      {/if}
      {#if conv.status === 'offline'}<p class="hint">Reconnecting…</p>{/if}
      {#if error}<p class="hint err" role="alert">{error}</p>{/if}
      {#if undoNotice}
        <div class="undo-bar" role="status">
          <Icon name="rotate-ccw" size={13} />
          <span class="grow">{undoNotice.summary}</span>
          {#if undoNotice.backup && !away}
            <button type="button" class="btn compact" disabled={undoing || agent.state === 'working'} onclick={undoLastRewind}>
              {undoing ? 'Undoing…' : 'Undo'}
            </button>
          {/if}
          <button type="button" class="btn icon sm" title="Dismiss" onclick={() => (undoNotice = null)}>
            <Icon name="x" size={13} />
          </button>
        </div>
      {/if}
      {#if prompt}
        <Question {prompt} {busy} nextCount={nextInboxWaiting} onanswer={answer} onautotrust={trustAndEnableAutoTrust} />
      {:else if asking && misses > 3}
        <div class="bar">
          <span class="grow">{name} needs you</span>
          {#if onterminal}<button class="btn outline" onclick={onterminal}><Icon name="terminal" size={14} />Open terminal</button>{/if}
        </div>
      {:else if talks}
        {#if slashMatches.length}
          <div bind:this={paletteEl} class="palette surface scroll" role="listbox" aria-label="Slash commands">
            {#each slashMatches as c, i (c.id)}
              <button
                type="button"
                class="cmd-row"
                class:sel={i === slashIndex}
                class:dim={c.idleOnly && agent.state !== 'idle'}
                onpointerdown={(e) => e.preventDefault()}
                onclick={() => runCommand(c)}
              >
                <span class="mono cmd-name">{c.label}</span>
                <span class="cmd-desc muted">{c.description}</span>
              </button>
            {/each}
          </div>
        {:else if mentionSpan && totalMentions > 0}
          <div bind:this={paletteEl} class="palette surface scroll" role="listbox" aria-label="Agents, roles and files">
            {#if matchedAgents.length}
              <div class="pal-head">
                <strong>Agents &amp; Roles</strong>
              </div>
              {#each matchedAgents as am, i (am.handle)}
                {@const spec = formatMentionSpec(am)}
                <button
                  type="button"
                  class="cmd-row"
                  class:sel={i === mentionIndex}
                  onpointerdown={(e) => e.preventDefault()}
                  onclick={() => pickMention(am.handle)}
                >
                  <AgentIcon kind={am.kind} size={13} />
                  <span class="mono cmd-name">{am.label}</span>
                  <span class="cmd-desc muted">{am.detail}</span>
                  {#if spec}<span class="mono muted cmd-spec">{spec}</span>{/if}
                </button>
              {/each}
            {/if}
            {#if mentionFiles.length}
              <div class="pal-head">
                <strong>Project files</strong>
              </div>
              {#each mentionFiles as fp, j (fp)}
                {@const idx = matchedAgents.length + j}
                <button
                  type="button"
                  class="cmd-row"
                  class:sel={idx === mentionIndex}
                  onpointerdown={(e) => e.preventDefault()}
                  onclick={() => pickMention(fp)}
                >
                  <Icon name="file" size={13} />
                  <span class="mono cmd-name">{fp}</span>
                </button>
              {/each}
            {/if}
          </div>
        {:else if addOpen}
          <div class="cmd-scrim" role="presentation" onclick={() => (addOpen = false)}></div>
          <div class="add-menu surface" role="menu" aria-label="Add to the message">
            {#snippet add(icon: IconName, label: string, help: string, run: () => void, disabled = false)}
              <button type="button" role="menuitem" {disabled} onclick={() => ((addOpen = false), run())}>
                <Icon name={icon} size={16} />
                <span><strong>{label}</strong><span class="muted">{help}</span></span>
              </button>
            {/snippet}
            {@render add('paperclip', 'Attach files', 'Images, audio or documents. You can also paste or drop them', () => fileInput?.click())}
            {@render add('terminal', 'Use a command', `What ${name} can do: compact, change model…`, () => (cmdOpen = true))}
            {@render add(
              'list-checks',
              'Plan first',
              agent.state === 'working' ? 'Available when it finishes' : 'It proposes a plan before changing anything',
              () => runCommand({ id: 'plan', label: '/plan', description: 'Plan mode', group: 'mode', send: '/plan' }),
              agent.state === 'working',
            )}
          </div>
        {:else if cmdOpen}
          <div class="cmd-scrim" role="presentation" onclick={() => (cmdOpen = false)}></div>
          <div class="palette surface scroll" role="menu" aria-label="CLI commands">
            <div class="pal-head">
              <strong>{name} commands</strong>
            </div>
            {#each ['skills', 'context', 'mode', 'workflow', 'tools', 'keys'] as const as g (g)}
              {@const groupCmds = allCommands.filter((c) => c.group === g)}
              {#if groupCmds.length}
                <div class="pal-group label">{GROUP_LABELS[g]}</div>
                {#each groupCmds as c (c.id)}
                  <button
                    type="button"
                    class="cmd-row"
                    class:dim={c.idleOnly && agent.state !== 'idle'}
                    onclick={() => runCommand(c)}
                  >
                    <span class="mono cmd-name">{c.label}</span>
                    <span class="cmd-desc muted">{c.description}</span>
                  </button>
                {/each}
              {/if}
            {/each}
          </div>
        {/if}
        {#if queued.length}
          <div class="queue-tray" aria-label="Queued messages">
            <div class="queue-head">
              <span class="label">
                {queuePaused ? `Queue paused (${queued.length})` : `Queued (${queued.length})`}
              </span>
              {#if queuePaused}
                <button type="button" class="q-clear" onclick={() => messageQueue.resume(agent.id)}>Retry</button>
              {/if}
              {#if queued.length > 1}
                <button type="button" class="q-clear" onclick={() => messageQueue.clear(agent.id)}>Clear all</button>
              {/if}
            </div>
            {#each queued as q (q.id)}
              <div class="q-item">
                <span class="q-text" title={q.text}>{q.text}</span>
                <button type="button" class="q-btn" title="Send now" onclick={() => sendQueuedNow(q)}>
                  <Icon name="arrow-up" size={12} />
                </button>
                <button type="button" class="q-btn" title="Edit" onclick={() => editQueued(q)}>
                  <Icon name="pencil" size={12} />
                </button>
                <button type="button" class="q-btn" title="Remove" onclick={() => messageQueue.remove(agent.id, q.id)}>
                  <Icon name="x" size={12} />
                </button>
              </div>
            {/each}
          </div>
        {/if}
        <form class="composer" onsubmit={(e) => (e.preventDefault(), send())}>
          {#if attached.length}
            <div class="thumbs">
              {#each attached as att (att.id)}
                {#if att.isImage && att.url}
                  <div class="thumb">
                    <img src={att.url} alt={att.name} />
                    <button type="button" class="rm" title="Remove attachment" onclick={() => removeAttachment(att.id)}>
                      <Icon name="x" size={11} stroke={2.4} />
                    </button>
                  </div>
                {:else}
                  <div class="doc-chip" title={att.name}>
                    <Icon name={att.isAudio ? 'volume-2' : 'file-text'} size={14} />
                    <span class="doc-name">{att.name}</span>
                    <span class="muted doc-size">{formatFileSize(att.size)}</span>
                    <button type="button" class="doc-rm" title="Remove attachment" onclick={() => removeAttachment(att.id)}>
                      <Icon name="x" size={11} stroke={2.4} />
                    </button>
                  </div>
                {/if}
              {/each}
            </div>
          {/if}
          <div class="row-in">
            <input
              bind:this={fileInput}
              type="file"
              accept={ACCEPT_ATTACHMENTS}
              multiple
              hidden
              onchange={onpickfiles}
            />
            <button
              type="button"
              class="attach"
              class:on={addOpen}
              title="Attach files, use a command or ask for a plan"
              aria-label="Add to the message"
              aria-expanded={addOpen}
              disabled={agent.stopped || uploading}
              onclick={() => ((cmdOpen = false), (addOpen = !addOpen))}
            >
              <Icon name="plus" size={18} />
            </button>
            <textarea
              bind:this={box}
              bind:value={text}
              rows="1"
              placeholder={agent.stopped
                ? 'Raise the limit to continue'
                : agent.state === 'working'
                  ? `Next message for ${name}…`
                  : `Message ${name}…`}
              disabled={agent.stopped || uploading}
              oninput={onInputCursor}
              onclick={syncCursor}
              onkeyup={syncCursor}
              {onkeydown}
              maxlength="20000"
            ></textarea>
            {#if agent.state === 'working' && !text.trim() && !attached.length}
              <button type="button" class="round wide" title="Stop what it is doing" disabled={stopping} onclick={stop}><Icon name="square" size={11} stroke={2.4} />Stop</button>
            {:else}
              <!-- Keeps the keyboard open on a phone. -->
              <button
                class="round"
                class:queue-go={agent.state === 'working' && !text.trim().startsWith('/')}
                title={agent.state === 'working' && !text.trim().startsWith('/') ? 'Sends it when the agent finishes' : 'Send'}
                disabled={(!text.trim() && !attached.length) || uploading}
                onpointerdown={(e) => e.preventDefault()}
              >
                <Icon name={agent.state === 'working' && !text.trim().startsWith('/') ? 'clock' : 'arrow-up'} size={16} stroke={2.2} />
              </button>
            {/if}
          </div>
          {#if !touch && nextInboxWaiting > 0 && !agent.stopped}
            <div class="triage-hint muted">
              <kbd>Ctrl+Enter</kbd>
              <span>{nextInboxWaiting === 1 ? 'go to the session that needs you' : `go to the next of ${nextInboxWaiting} sessions that need you`}</span>
            </div>
          {/if}
        </form>
      {:else if ended && !isSub}
        <div class="bar">
          <span class="grow muted">Ended {since(agent.ended_at ?? 0)}</span>
          {#if agent.resumable && onresume}
            <button
              class="btn primary"
              disabled={resuming}
              onclick={async () => {
                if (resuming) return
                resuming = true
                try {
                  await onresume()
                } finally {
                  resuming = false
                }
              }}
            >
              <Icon name="play" size={13} stroke={2} />{resuming ? 'Resuming…' : 'Resume'}
            </button>
          {/if}
        </div>
      {/if}
    </div>
  </div>

  {#if step}
    {#if wide}<Resizer name="step" panel="after" min={300} max={1000} />{/if}
    <aside class="beside open" style:width={wide ? widths.css('step') : undefined}>
      <div class="subhead">
        <span class="subtitle">{stepTitle(step)}</span>
        <button class="btn icon" title="Close" onclick={() => (picked = '')}><Icon name="x" /></button>
      </div>
      <div class="scroll detail">
        {#key step.item.id}<StepDetail {conv} {step} running={busyNow && !step.result} tall />{/key}
      </div>
    </aside>
  {:else if wide && hasProgress}
    <Resizer name="progress" panel="after" min={200} max={520} />
    <aside class="beside scroll" style:width={widths.css('progress')}><Progress progress={conv.progress} live={phase === 'working'} /></aside>
  {/if}
</div>

{#if rewindTarget}
  <RewindDialog
    {api}
    {session}
    {agent}
    checkpoint={rewindTarget.cp}
    messageText={rewindTarget.messageText}
    onclose={() => (rewindTarget = null)}
    onrestored={onRewindDone}
  />
{/if}

<style>
  .reader {
    flex: 1;
    display: flex;
    min-height: 0;
    min-width: 0;
    background: var(--bg);
  }
  .main {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-height: 0;
    min-width: 0;
  }
  .beside {
    flex: none;
    width: 270px;
    border-left: 1px solid var(--line);
    min-height: 0;
  }
  .beside.open {
    display: flex;
    flex-direction: column;
    width: 46%;
  }
  .detail {
    flex: 1;
    min-height: 0;
    padding: 14px 16px 18px;
  }
  .sent {
    align-self: flex-end;
    max-width: 85%;
  }
  .reader.hidden {
    display: none;
  }
  .undo-bar {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 10px;
    margin-bottom: 6px;
    border: 1px solid var(--line);
    border-radius: 7px;
    background: var(--bg-side);
    font-size: 12.5px;
    color: var(--fg);
  }
  .undo-bar .grow {
    flex: 1;
    min-width: 0;
  }
  .undo-bar .btn.compact {
    height: 26px;
    padding: 0 10px;
    font-size: 12px;
  }
  .triage-hint {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 6px;
    padding: 0 8px 2px;
    font-size: 11px;
    font-variant-numeric: tabular-nums;
  }
  .triage-hint kbd {
    font-family: var(--font-mono);
    font-size: 10px;
    padding: 1px 4px;
    border-radius: 4px;
    border: 1px solid var(--line);
    background: var(--bg-side);
    color: var(--fg-soft);
  }
  .subhead {
    display: flex;
    align-items: center;
    gap: 8px;
    flex: none;
    padding: 4px 10px 4px 18px;
    border-bottom: 1px solid var(--line);
  }
  .subtitle {
    flex: 1;
    font-size: 13.5px;
    font-weight: 700;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .scroller {
    flex: 1;
    min-height: 0;
    overflow-x: hidden;
  }
  .content {
    display: flex;
    flex-direction: column;
    gap: 14px;
    max-width: 760px;
    min-height: 100%;
    margin: 0 auto;
    padding: 18px 18px 22px;
    font-size: 15px;
    line-height: 1.55;
  }
  .content > :global(*) {
    min-width: 0;
  }
  .blank {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    color: var(--muted);
  }
  .blank p {
    margin: 0;
  }
  /* Loading signs only appear if loading takes a while. */
  .wait {
    animation: wait 0.25s ease-out 0.35s both;
  }
  @keyframes wait {
    from {
      opacity: 0;
    }
  }
  .older {
    display: flex;
    justify-content: center;
    margin: 0;
    font-size: 12px;
    color: var(--muted);
  }
  .user-wrap {
    align-self: flex-end;
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    max-width: 85%;
    gap: 3px;
  }
  .sys-fold {
    align-self: flex-end;
    margin-bottom: 2px;
    max-width: 100%;
  }
  .sys-badge {
    list-style: none;
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 2px 0;
    border: 0;
    background: none;
    color: var(--muted);
    font-size: 11.5px;
    font-weight: 600;
    cursor: pointer;
    user-select: none;
  }
  .sys-badge::-webkit-details-marker {
    display: none;
  }
  .sys-badge:hover {
    color: var(--fg);
  }
  .sys-fold[open] .sys-badge :global(svg) {
    transform: rotate(90deg);
  }
  .sys-pre {
    margin: 5px 0 4px;
    padding: 8px 10px;
    max-height: 240px;
    overflow: auto;
    border: 1px solid var(--line);
    border-radius: 5px;
    background: var(--bg-side);
    color: var(--fg-soft);
    font-family: var(--mono);
    font-size: 11.5px;
    line-height: 1.45;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    text-align: left;
  }
  .user {
    max-width: 100%;
    padding: 9px 14px;
    border-radius: 12px 12px 4px 12px;
    background: var(--bg-active);
    overflow-wrap: anywhere;
  }
  .assistant-wrap {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .msg-acts {
    display: flex;
    align-items: center;
    gap: 4px;
    opacity: 0;
    transition: opacity 0.12s;
  }
  .msg-acts.right {
    justify-content: flex-end;
  }
  .user-wrap:hover .msg-acts,
  .user-wrap:focus-within .msg-acts,
  .assistant-wrap:hover .msg-acts,
  .assistant-wrap:focus-within .msg-acts {
    opacity: 1;
  }
  @media (hover: none) {
    .msg-acts {
      opacity: 0.75;
    }
  }
  .act {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 24px;
    padding: 0 6px;
    border: 0;
    border-radius: 7px;
    background: none;
    color: var(--muted);
    font-size: 11.5px;
    font-weight: 650;
  }
  .act:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .cmd-scrim {
    position: fixed;
    inset: 0;
    z-index: 14;
  }
  .palette {
    position: relative;
    z-index: 15;
    max-height: 290px;
    padding: 6px;
    border-radius: 10px;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .pal-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 8px;
    padding: 4px 10px 6px;
    font-size: 12.5px;
  }
  .pal-group {
    padding: 6px 10px 2px;
    font-size: 10.5px;
  }
  .cmd-row {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    padding: 6px 10px;
    border: 0;
    border-radius: 6px;
    background: none;
    color: var(--fg);
    font-size: 13px;
    text-align: left;
  }
  .cmd-row:hover,
  .cmd-row.sel {
    background: var(--bg-hover);
  }
  .cmd-row.dim {
    opacity: 0.45;
  }
  .cmd-name {
    flex: none;
    min-width: 96px;
    font-size: 12px;
    font-weight: 750;
  }
  .cmd-desc {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
  }
  .cmd-spec {
    flex: none;
    font-size: 11px;
    white-space: nowrap;
  }
  .user-text {
    display: block;
    white-space: pre-wrap;
  }
  .user-atts {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 12px;
  }
  .user-text.clamped {
    max-height: 13em;
    overflow: hidden;
    mask-image: linear-gradient(#000 70%, transparent);
  }
  .more-text {
    margin-top: 4px;
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg);
    font-size: 12.5px;
    font-weight: 700;
    cursor: pointer;
  }
  .sys-fold.left {
    margin-top: 6px;
  }
  .user-atts + .user-text {
    margin-top: 6px;
  }
  .user-att {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-soft);
    font-family: var(--mono);
    font-size: 12px;
    line-height: 1.35;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  button.user-att {
    cursor: pointer;
  }
  button.user-att:hover {
    color: var(--fg);
    text-decoration: underline;
    text-underline-offset: 2px;
  }
  .user.pending {
    opacity: 0.55;
  }
  .attached {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12.5px;
    color: var(--fg-soft);
  }
  .note {
    margin: 0;
    font-size: 12.5px;
    text-align: center;
    color: var(--muted);
    overflow-wrap: anywhere;
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    overflow: hidden;
  }
  .err {
    color: var(--red);
  }
  .plan {
    padding: 10px 14px;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--ink);
    border-radius: 5px;
    background: var(--bg-raise);
  }
  .status {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 13.5px;
    font-weight: 650;
    color: var(--muted);
    min-width: 0;
  }
  .st-text {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .tok {
    flex: none;
    color: var(--muted);
    font-size: 11.5px;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .silent {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 10px;
    font-size: 13.5px;
    color: var(--fg-soft);
  }
  .bottom {
    position: relative;
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
    width: 100%;
    max-width: 760px;
    max-height: 75%;
    margin: 0 auto;
    padding: 8px 12px calc(10px + env(safe-area-inset-bottom));
  }
  .down {
    position: absolute;
    top: -40px;
    left: 50%;
    display: grid;
    place-items: center;
    width: 34px;
    height: 34px;
    margin-left: -17px;
    padding: 0;
    border-radius: 50%;
    border-width: var(--stroke);
  }
  .hint {
    margin: 0 6px;
    font-size: 12.5px;
    color: var(--muted);
  }
  .hint.err {
    color: var(--red);
  }
  .composer {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 5px;
    border: var(--stroke) solid var(--line);
    border-radius: 10px;
    background: var(--bg-raise);
    transition: border-color 0.12s;
  }
  .reader.dragging .composer {
    border-color: var(--blue);
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--blue) 22%, transparent);
  }
  .thumbs {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    padding: 4px 6px 0;
  }
  .thumb {
    position: relative;
    width: 56px;
    height: 56px;
    border-radius: 7px;
    border: 1px solid var(--line);
    overflow: hidden;
    background: var(--bg-side);
  }
  .thumb img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }
  .thumb .rm {
    position: absolute;
    top: 2px;
    right: 2px;
    display: grid;
    place-items: center;
    width: 18px;
    height: 18px;
    padding: 0;
    border: 0;
    border-radius: 50%;
    background: color-mix(in srgb, var(--ink) 80%, transparent);
    color: var(--bg);
    cursor: pointer;
  }
  .doc-chip {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    max-width: 240px;
    height: 34px;
    padding: 0 6px 0 10px;
    border-radius: 7px;
    border: 1px solid var(--line);
    background: var(--bg-side);
    color: var(--fg);
    font-size: 12px;
  }
  .doc-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 600;
  }
  .doc-size {
    flex: none;
    font-size: 11px;
  }
  .doc-rm {
    flex: none;
    display: grid;
    place-items: center;
    width: 20px;
    height: 20px;
    padding: 0;
    border: 0;
    border-radius: 50%;
    background: none;
    color: var(--muted);
    cursor: pointer;
  }
  .doc-rm:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .row-in {
    display: flex;
    align-items: flex-end;
    gap: 4px;
  }
  .attach {
    display: grid;
    place-items: center;
    flex: none;
    width: 33px;
    height: 33px;
    padding: 0;
    border: 0;
    border-radius: 7px;
    background: none;
    color: var(--muted);
  }
  .attach:hover:not(:disabled) {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .attach:disabled {
    opacity: 0.3;
    cursor: default;
  }
  .composer:focus-within {
    border-color: var(--ink);
  }
  textarea {
    flex: 1;
    min-width: 0;
    max-height: 34vh;
    padding: 5px 4px;
    border: 0;
    background: none;
    outline: none;
    resize: none;
    font-size: 16px; /* smaller makes phones zoom in */
    line-height: 1.4;
    scrollbar-width: thin;
    scrollbar-color: var(--line) transparent;
  }
  textarea::placeholder {
    color: var(--muted);
  }
  .round {
    display: grid;
    place-items: center;
    flex: none;
    width: 33px;
    height: 33px;
    padding: 0;
    border: 0;
    border-radius: 7px;
    background: var(--ink);
    color: var(--bg);
  }
  .round.wide {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    width: auto;
    padding: 0 12px;
    font-size: 13px;
    font-weight: 700;
  }
  .add-menu {
    position: absolute;
    left: 0;
    bottom: calc(100% + 6px);
    z-index: 40;
    width: min(330px, 100%);
    padding: 5px;
    border-radius: 10px;
  }
  .add-menu button {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    width: 100%;
    padding: 8px 10px;
    border: 0;
    border-radius: 7px;
    background: none;
    color: var(--fg);
    text-align: left;
    font-size: 13px;
  }
  .add-menu button > span {
    display: flex;
    flex-direction: column;
    line-height: 1.35;
  }
  .add-menu .muted {
    font-size: 12px;
  }
  .add-menu button:hover:not(:disabled) {
    background: var(--bg-hover);
  }
  .add-menu button:disabled {
    opacity: 0.5;
  }
  .round:disabled {
    opacity: 0.25;
    cursor: default;
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 4px 6px;
    font-weight: 650;
  }
  .grow {
    flex: 1;
  }
  .queue-tray {
    display: flex;
    flex-direction: column;
    gap: 2px;
    margin-bottom: 4px;
    padding: 6px 10px;
    border-radius: 10px;
    border: 1px solid var(--line);
    background: var(--bg-side);
  }
  .queue-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding-bottom: 2px;
  }
  .queue-head .label {
    font-size: 11px;
    color: var(--muted);
  }
  .q-clear {
    border: 0;
    background: none;
    color: var(--muted);
    font-size: 11px;
    font-weight: 700;
    padding: 0 4px;
    cursor: pointer;
  }
  .q-clear:hover {
    color: var(--red);
  }
  .q-item {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 4px 0;
  }
  .q-item + .q-item {
    border-top: 1px solid var(--line);
  }
  .q-text {
    flex: 1;
    min-width: 0;
    font-size: 12.5px;
    color: var(--fg);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .q-btn {
    flex: none;
    display: grid;
    place-items: center;
    width: 22px;
    height: 22px;
    padding: 0;
    border: 0;
    border-radius: 6px;
    background: none;
    color: var(--muted);
    cursor: pointer;
  }
  .q-btn:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .round.queue-go {
    background: var(--amber);
    color: var(--bg);
  }
  .act.handoff {
    color: var(--fg-soft);
  }
  .turn-files {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 10px;
    margin-top: -6px;
    padding-left: 4px;
    color: var(--muted);
  }
  .tf-chip {
    padding: 0;
    border: 0;
    background: none;
    color: var(--muted);
    font-size: 11.5px;
    cursor: pointer;
  }
  .tf-chip:hover {
    color: var(--fg);
    text-decoration: underline;
    text-underline-offset: 2px;
  }
</style>
