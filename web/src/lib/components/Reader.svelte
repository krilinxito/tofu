<script lang="ts">
  import Resizer from './Resizer.svelte'
  import { widths } from '../widths.svelte'
  import Loading from './Loading.svelte'
  import { onDestroy, tick, untrack } from 'svelte'
  import { ApiError, type Daemon } from '../api'
  import { blocks, shots, stepTitle } from '../conversation'
  import type { Mood } from '../mood'
  import { Conversation, drafts } from '../reader.svelte'
  import { kindLabel, since, waitingText, waitsFor } from '../sessions'
  import { app } from '../state.svelte'
  import type { Agent, Answer, Prompt, Subagent } from '../types'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'
  import Markdown from './Markdown.svelte'
  import Progress from './Progress.svelte'
  import Question from './Question.svelte'
  import Shots from './Shots.svelte'
  import StepDetail from './StepDetail.svelte'
  import Work from './Work.svelte'

  // An agent's conversation as a chat (DESIGN §9.6). Mount it again for
  // another agent or subagent: these props pick what it follows once.
  let {
    api, session, agent, sub, visible = true, away = '', onterminal, onresume, onclose,
  }: {
    api: Daemon
    session: string
    agent: Agent
    sub?: Subagent
    visible?: boolean
    away?: string // the name of its computer, when that doesn't answer
    onterminal?: () => void
    onresume?: () => void
    onclose?: () => void
  } = $props()

  const ended = $derived(agent.state === 'ended')
  const talks = $derived(!sub && !ended) // it can be written to
  const name = $derived(kindLabel[agent.kind] ?? agent.kind)
  const phase = $derived(sub ? (sub.ended_at || ended ? 'ended' : 'working') : agent.state)

  // svelte-ignore state_referenced_locally
  const conv = new Conversation(api, session, agent.id, sub?.id)
  const list = $derived(blocks(conv.feed.items))

  $effect(() => {
    void app.wake
    if (!visible || app.hidden) return
    const follow = phase !== 'ended'
    untrack(() => conv.start(follow))
    return () => conv.stop()
  })

  // A chat that loads fast shows no cat at all (.wait waits before it
  // appears), and when it has loaded the messages fade in instead of
  // replacing the cat at once.
  let wasLoading = true
  $effect(() => {
    const loading = conv.status === 'loading'
    if (wasLoading && !loading && conv.status !== 'failed' && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
      content?.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 220, easing: 'ease-out' })
    }
    wasLoading = loading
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
    if (conv.loadingOlder || !conv.more) return
    await conv.older()
    const fromEnd = scroller!.scrollHeight - scroller!.scrollTop
    await tick()
    if (!stick) scroller!.scrollTop = scroller!.scrollHeight - fromEnd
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

  async function answer(a: Answer) {
    busy = true
    error = ''
    try {
      prompt = await api.answer(session, agent.id, a)
      misses = 0
    } catch (e) {
      error = message(e)
      prompt = await api.prompt(session, agent.id).catch(() => prompt)
    } finally {
      busy = false
    }
  }

  // --- writing ---

  // svelte-ignore state_referenced_locally
  let text = $state(drafts.get(agent.id) ?? '')
  let box: HTMLTextAreaElement | undefined = $state()
  let error = $state('')
  let stopping = $state(false)
  const touch = matchMedia('(pointer: coarse)').matches

  $effect(() => {
    if (text) drafts.set(agent.id, text)
    else drafts.delete(agent.id)
  })
  $effect(() => {
    void text
    if (!box || !visible) return
    box.style.height = 'auto'
    box.style.height = `${box.scrollHeight}px`
  })

  // Only the daemon's own words are worth showing.
  const message = (e: unknown) => (e instanceof ApiError ? e.message.replace(/^\w[\w ]*: /, '') : `Can’t reach ${api.dev.name || 'the device'}`)

  // Keys sent while an agent starts could land on its first dialog. One that
  // doesn't report its state (no `tofu integrate`) never stops "starting".
  async function started() {
    for (let i = 0; i < 24 && agent.state === 'starting'; i++) await new Promise((r) => setTimeout(r, 250))
  }

  async function send() {
    const t = text.trim()
    if (!t || !talks) return
    text = ''
    error = ''
    toEnd()
    try {
      const id = await conv.send(t, started)
      if (t.startsWith('/')) look++ // it may open a menu
      forget(id)
    } catch (e) {
      error = message(e)
      text = text ? `${t}\n${text}` : t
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
    conv.dispose()
  })

  async function stop() {
    stopping = true
    setTimeout(() => (stopping = false), 2000) // a second Escape means something else
    await api.keys(session, agent.id, 'Escape').catch((e) => (error = message(e)))
  }
  function onkeydown(e: KeyboardEvent) {
    if (e.key === 'Escape' && !step && agent.state === 'working' && !stopping) stop()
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
    over_limit: 'Stopped at its budget',
  }
  const line = $derived.by((): { mood: Mood; text: string } | null => {
    // What it last said it did is old news when its computer is gone.
    if (away && phase !== 'ended') return { mood: 'grumpy', text: `Can’t reach ${away}` }
    // In `tofu team wait` it only waits for its team (DESIGN §9.7).
    const waits = sub ? [] : waitsFor(agent)
    if (phase === 'working' && waits.length) return { mood: 'loaf', text: `${waitingText(waits)}…` }
    // Between an answer and the agent's next move it's working too.
    if (phase === 'working' || (asking && !prompt && misses <= 3)) return { mood: 'walking', text: 'Working…' }
    if (phase === 'starting') return { mood: 'stretch', text: 'Waking up…' }
    if (trouble[phase]) return { mood: 'grumpy', text: trouble[phase] }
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

<svelte:window onkeydown={(e) => e.key === 'Escape' && visible && (picked = '')} />

<div class="reader" class:hidden={!visible} bind:clientWidth={width}>
  <div class="main">
    {#if sub}
      <div class="subhead">
        <Icon name="bot" size={15} />
        <span class="subtitle">{sub.description || sub.type || 'Subagent'}</span>
        <button class="btn icon" title="Close" onclick={onclose}><Icon name="x" /></button>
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
          <div class="blank"><Cat mood={ended ? 'sleepy' : 'loaf'} size={96} /><p>{ended || sub ? 'Nothing here' : 'Ready when you are'}</p></div>
        {/if}
        {#if conv.more && list.length}<div class="older wait"><Loading size={32} text="Loading earlier messages…" /></div>{/if}

        {#each list as b, i (b.key)}
          {#if b.type === 'work'}
            <Work
              {conv}
              steps={b.steps}
              live={i === list.length - 1 && busyNow}
              tail={wide ? 8 : 2}
              {picked}
              onpick={wide ? (id) => (picked = picked === id ? '' : id) : undefined}
            />
          {:else if b.type === 'user'}
            {#if b.item.images}<div class="sent"><Shots {conv} shots={shots(b.item)} /></div>{/if}
            {#if b.item.text || b.item.files}
              <div class="user" title={b.item.at ? new Date(b.item.at).toLocaleString() : undefined}>
                <span>{(b.item.text ?? '').trim()}</span>
                {#if b.item.files}<span class="attached"><Icon name="file" size={13} />{b.item.files > 1 ? `${b.item.files} files` : 'File'}</span>{/if}
                {#if b.item.cut}<span class="attached">Shortened</span>{/if}
              </div>
            {/if}
          {:else if b.type === 'note'}
            <p class="note" class:err={b.item.error} title={b.item.text}>{b.item.text}</p>
          {:else if b.type === 'plan'}
            <div class="plan"><Markdown text={b.item.tool?.detail ?? ''} /></div>
          {:else}
            <Markdown text={b.item.text ?? ''} />
          {/if}
        {/each}
        {#each conv.pending as p (p.id)}
          <div class="user pending"><span>{p.text}</span></div>
        {/each}
        {#if line}
          <div class="status"><Cat mood={line.mood} size={40} /><span>{line.text}</span></div>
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
      {#if prompt}
        <Question {prompt} {busy} onanswer={answer} />
      {:else if asking && misses > 3}
        <div class="bar">
          <span class="grow">{name} needs you</span>
          {#if onterminal}<button class="btn outline" onclick={onterminal}><Icon name="terminal" size={14} />Open terminal</button>{/if}
        </div>
      {:else if talks}
        <form class="composer" onsubmit={(e) => (e.preventDefault(), send())}>
          <textarea
            bind:this={box}
            bind:value={text}
            rows="1"
            placeholder={agent.stopped ? 'Raise its budget to send it more' : `Message ${name}`}
            disabled={agent.stopped}
            {onkeydown}
            maxlength="20000"
          ></textarea>
          {#if agent.state === 'working' && !text.trim()}
            <button type="button" class="round" title="Stop" disabled={stopping} onclick={stop}><Icon name="square" size={13} stroke={2.4} /></button>
          {:else}
            <!-- Keeps the keyboard open on a phone. -->
            <button class="round" title="Send" disabled={!text.trim()} onpointerdown={(e) => e.preventDefault()}><Icon name="arrow-up" size={17} stroke={2.2} /></button>
          {/if}
        </form>
      {:else if ended && !sub}
        <div class="bar">
          <span class="grow muted">Ended {since(agent.ended_at ?? 0)}</span>
          {#if agent.resumable && onresume}<button class="btn primary" onclick={onresume}><Icon name="play" size={13} stroke={2} />Resume</button>{/if}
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
  .user {
    align-self: flex-end;
    max-width: 85%;
    padding: 9px 15px;
    border-radius: 18px 18px 5px 18px;
    background: var(--bg-active);
    overflow-wrap: anywhere;
  }
  .user > span:first-child {
    white-space: pre-wrap;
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
    padding-left: 14px;
    border-left: 3px solid var(--ink);
  }
  .status {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 13.5px;
    font-weight: 650;
    color: var(--muted);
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
    align-items: flex-end;
    gap: 6px;
    padding: 5px;
    border: var(--stroke) solid var(--line);
    border-radius: 23px;
    background: var(--bg-raise);
    transition: border-color 0.12s;
  }
  .composer:focus-within {
    border-color: var(--ink);
  }
  textarea {
    flex: 1;
    min-width: 0;
    max-height: 34vh;
    padding: 5px 4px 5px 12px;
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
    border-radius: 50%;
    background: var(--ink);
    color: var(--bg);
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
</style>
