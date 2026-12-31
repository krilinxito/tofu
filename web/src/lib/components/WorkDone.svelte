<script lang="ts">
  import { untrack } from 'svelte'
  import type { Daemon } from '../api'
  import { ago, kindLabel } from '../sessions'
  import { checkOf, checkText, filesText, roleLabel, talkTitle, tookText } from '../teamTalk'
  import { ORCHESTRATOR } from '../team'
  import type { Agent, DoneTask, PastConversation, Session, WorkHistory } from '../types'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'
  import Loading from './Loading.svelte'
  import Markdown from './Markdown.svelte'
  import Reader from './Reader.svelte'

  // What the agents of a session have done (ADR 0054). It comes from the
  // daemon's record, so clearing a context or ending an agent loses nothing.
  let { api, s, agent = '', visible = true, onopenfile, onclose }: {
    api: Daemon
    s: Session
    agent?: string // whose work to show first
    visible?: boolean
    onopenfile?: (path: string) => void
    onclose: () => void
  } = $props()

  const people = $derived(s.agents.filter((a) => a.kind !== 'shell'))
  // Which one to show: '' = the whole team. Follows the chat until picked here.
  let chosen = $state<string | null>(null)
  const who = $derived.by(() => {
    if (chosen === '' || people.some((a) => a.id === chosen)) return chosen!
    const at = people.find((a) => a.id === agent)
    if (at && at.role !== ORCHESTRATOR) return at.id
    return s.team ? '' : (people[0]?.id ?? '') // the orchestrator's work is the team's
  })
  const person = $derived(people.find((a) => a.id === who))

  let data = $state.raw<WorkHistory | null>(null)
  let error = $state('')
  let open = $state<Record<string, boolean>>({})
  let checking = $state('')
  let reading = $state.raw<{ agent: Agent; past: PastConversation } | null>(null)

  const nameOf = (a: Agent) => {
    const base = a.role ? roleLabel(a.role) : (kindLabel[a.kind] ?? a.kind)
    const same = people.filter((x) => (x.role || x.kind) === (a.role || a.kind))
    return `${base}${same.length > 1 ? ` ${same.indexOf(a) + 1}` : ''}${a.state === 'ended' ? ' (ended)' : ''}`
  }

  // Looks again when a task moves or an agent ends a turn.
  const stamp = $derived(
    JSON.stringify([(s.handoffs ?? []).map((h) => [h.id, h.state, h.verified, h.merged_at, h.files?.length]), people.map((a) => [a.id, a.state])]),
  )
  let shownFor = ''
  $effect(() => {
    void stamp
    const [a, id, sid] = [api, who, s.id]
    if (!visible) return
    let on = true
    untrack(() => {
      if (shownFor !== `${sid}/${id}`) data = null
    })
    a.history(sid, id).then(
      (h) => {
        if (!on) return
        shownFor = `${sid}/${id}`
        data = h
        error = ''
      },
      (e) => on && (error = e instanceof Error ? e.message : String(e)),
    )
    return () => (on = false)
  })

  const tasks = $derived(data?.tasks ?? [])
  const done = $derived(tasks.filter((t) => t.state === 'done').length)

  const stateText = (t: DoneTask) =>
    t.state === 'done' ? 'Done' : t.state === 'ended' ? (t.reason === 'crash' ? 'Failed' : 'Stopped') : t.state === 'refused' ? 'Not sent' : t.state === 'canceled' ? 'Canceled' : 'Under way'

  function read(t: DoneTask) {
    const a = people.find((x) => x.id === t.to)
    if (a && t.conversation) reading = { agent: a, past: { id: t.conversation, started_at: t.at, title: talkTitle(t.text) } }
  }

  async function check(t: DoneTask) {
    checking = t.id
    error = ''
    try {
      const h = await api.verifyTask(s.id, t.id)
      if (data) data = { ...data, tasks: data.tasks.map((x) => (x.id === t.id ? { ...x, ...h } : x)) }
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      checking = ''
    }
  }
</script>

{#if reading}
  {#key reading.past.id}
    <Reader {api} session={s.id} agent={reading.agent} past={reading.past} {visible} {onopenfile} onclose={() => (reading = null)} />
  {/key}
{:else}
  <div class="work">
    <div class="head">
      <strong>Done</strong>
      {#if people.length > 1 || s.team}
        <select class="field" aria-label="Whose work" value={who} onchange={(e) => (chosen = e.currentTarget.value)}>
          <option value="">Everyone</option>
          {#each people as a (a.id)}<option value={a.id}>{nameOf(a)}</option>{/each}
        </select>
      {/if}
      <span class="grow"></span>
      <button class="btn icon" title="Close" onclick={onclose}><Icon name="x" size={15} /></button>
    </div>

    <div class="body scroll">
      {#if error}<p class="error" role="alert">{error}</p>{/if}
      {#if !data}
        {#if !error}<div class="blank"><Loading size={48} text="Looking…" /></div>{/if}
      {:else if !tasks.length && !data.conversations.length}
        <div class="blank">
          <Cat mood="sleepy" size={88} />
          <p class="muted">{who || !s.team ? 'Nothing yet' : 'No tasks yet. Pick an agent to see its conversations'}</p>
        </div>
      {:else}
        {#if tasks.length}
          <h4>Tasks <span class="muted">{done} done</span></h4>
          <ul>
            {#each tasks as t (t.id)}
              {@const c = checkOf(t)}
              <li class="card">
                <button class="top" aria-expanded={!!open[t.id]} onclick={() => (open[t.id] = !open[t.id])}>
                  <Icon name={open[t.id] ? 'chevron-down' : 'chevron-right'} size={13} />
                  <span class="title">{talkTitle(t.text)}</span>
                </button>
                <div class="meta">
                  <span class="state {t.state}" class:bad={t.reason === 'crash'}>{stateText(t)}</span>
                  {#if c}<span class="state {c}" title={t.verified ? `By ${t.verified_by}` : 'It finished its turn, but nobody ran any checks on its work'}>{checkText[c]}</span>{/if}
                  {#if t.merged_at}<span>merged</span>{/if}
                  {#if !who}<span>{roleLabel(t.role)}</span>{/if}
                  {#if tookText(t)}<span>{tookText(t)}</span>{/if}
                  {#if filesText(t)}<span>{filesText(t)}</span>{/if}
                  {#if t.tokens}<span>{t.tokens >= 1000 ? `${Math.round(t.tokens / 1000)}k` : t.tokens} tokens</span>{/if}
                  <span>{ago(t.done_at || t.at)}</span>
                </div>
                {#if open[t.id]}
                  <div class="more">
                    <h5>{roleLabel(t.by || ORCHESTRATOR)} asked</h5>
                    <p class="asked">{t.text}</p>
                    {#if t.reply}
                      <h5>{roleLabel(t.role)} answered</h5>
                      <div class="reply"><Markdown text={t.reply} /></div>
                      {#if t.reply_cut}<p class="muted">Shortened. The conversation has all of it.</p>{/if}
                    {/if}
                    {#if t.verified === 'failed' && t.verify_note}
                      <h5>What failed</h5>
                      <pre>{t.verify_note}</pre>
                    {/if}
                    {#if t.files?.length}
                      <h5>Files</h5>
                      <div class="files">
                        {#each t.files as f (f)}
                          <button class="file mono" title="Open {f}" disabled={!onopenfile} onclick={() => onopenfile?.(f)}>{f}</button>
                        {/each}
                      </div>
                    {/if}
                    <div class="acts">
                      {#if t.conversation}
                        <button class="btn outline" onclick={() => read(t)}><Icon name="message-circle" size={13} />Read conversation</button>
                      {/if}
                      {#if t.state === 'done' && !t.device && !t.merged_at}
                        <button class="btn outline" title="Runs the project’s checks where it worked, as things are now" disabled={!!checking} onclick={() => check(t)}>
                          <Icon name="list-checks" size={13} />{checking === t.id ? 'Checking…' : t.verified ? 'Check again' : 'Run checks'}
                        </button>
                      {/if}
                    </div>
                  </div>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}
        {#if person && data.conversations.length}
          <h4>Conversations</h4>
          <ul>
            {#each data.conversations as c, i (c.id)}
              <li>
                <button class="conv" onclick={() => (reading = { agent: person, past: c })}>
                  <span class="title">{c.title || 'No messages'}</span>
                  <span class="muted">{i === 0 && person.state !== 'ended' ? 'now' : ago(c.started_at)}</span>
                </button>
              </li>
            {/each}
          </ul>
        {/if}
      {/if}
    </div>
  </div>
{/if}

<style>
  .work {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-width: 0;
    background: var(--bg);
  }
  .head {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 8px 8px 8px 14px;
    border-bottom: 1px solid var(--line);
  }
  .grow {
    flex: 1;
  }
  .head select {
    min-width: 0;
    max-width: 200px;
  }
  .body {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 6px 12px 20px;
  }
  .blank {
    display: grid;
    justify-items: center;
    gap: 6px;
    padding: 40px 12px;
    text-align: center;
  }
  h4 {
    margin: 12px 2px 6px;
    font-size: 13px;
  }
  h4 .muted {
    margin-left: 4px;
    font-weight: 600;
  }
  h5 {
    margin: 10px 0 3px;
    color: var(--muted);
    font-size: 12px;
  }
  ul {
    display: grid;
    gap: 6px;
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    min-width: 0;
  }
  .card {
    border: 1px solid var(--line);
    border-radius: 10px;
    background: var(--bg-raise);
  }
  .top,
  .conv {
    display: flex;
    align-items: center;
    gap: 6px;
    width: 100%;
    padding: 8px 10px 2px;
    border: 0;
    background: none;
    color: var(--fg);
    text-align: left;
    cursor: pointer;
  }
  .conv {
    padding: 8px 10px;
    border-radius: 8px;
  }
  .conv:hover {
    background: var(--bg-hover);
  }
  .conv .muted {
    flex: none;
    font-size: 12px;
  }
  .title {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 700;
    font-size: 13px;
  }
  .meta {
    display: flex;
    flex-wrap: wrap;
    gap: 2px 10px;
    padding: 0 10px 8px 29px;
    color: var(--muted);
    font-size: 12px;
  }
  .state {
    font-weight: 700;
  }
  .state.done,
  .state.passed {
    color: var(--green);
  }
  .state.failed,
  .state.bad {
    color: var(--red);
  }
  .more {
    padding: 0 12px 12px;
    border-top: 1px solid var(--line);
    font-size: 13px;
  }
  .asked {
    margin: 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  pre {
    max-height: 220px;
    margin: 0;
    overflow: auto;
    white-space: pre-wrap;
    font-size: 12px;
  }
  .files {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }
  .file {
    max-width: 100%;
    padding: 2px 7px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--bg);
    color: var(--fg);
    font-size: 11.5px;
    overflow-wrap: anywhere;
    text-align: left;
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 12px;
  }
</style>
