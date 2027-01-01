<script lang="ts">
  import { app } from '../state.svelte'
  import {
    defaultGuideLang,
    filterChatRules,
    filterGuideChapters,
    GUIDE_COPY,
    type GuideLang,
    type GuideRoute,
    type GuideVisual,
  } from '../guideData'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'

  const LANG_KEY = 'tofu.guide.lang'

  function loadLang(): GuideLang {
    try {
      const saved = localStorage.getItem(LANG_KEY)
      if (saved === 'en' || saved === 'es') return saved
    } catch {
      /* ignore storage errors */
    }
    return defaultGuideLang(typeof navigator !== 'undefined' ? navigator.language : '')
  }

  let lang = $state<GuideLang>(loadLang())
  let query = $state('')
  let chatFilter = $state<'all' | 'button' | 'chat'>('all')
  let activeId = $state('start')
  let scroller = $state<HTMLDivElement>()

  const copy = $derived(GUIDE_COPY[lang])
  const visibleChapters = $derived(filterGuideChapters(copy.chapters, query))
  const visibleRules = $derived(filterChatRules(copy.chatRules, query, chatFilter))
  const showChatVsSection = $derived(!query.trim() || visibleRules.length > 0)
  const hasAnyResult = $derived(visibleChapters.length > 0 || visibleRules.length > 0)

  const startChapter = $derived(visibleChapters.find((c) => c.id === 'start'))
  const restChapters = $derived(visibleChapters.filter((c) => c.id !== 'start'))

  function setLang(next: GuideLang) {
    lang = next
    try {
      localStorage.setItem(LANG_KEY, next)
    } catch {
      /* ignore */
    }
  }

  function jumpTo(id: string) {
    activeId = id
    if (query.trim()) query = ''
    requestAnimationFrame(() => {
      const el = scroller?.querySelector<HTMLElement>(`[data-chapter="${id}"]`)
      el?.scrollIntoView({ behavior: 'smooth', block: 'start' })
    })
  }

  function go(route: GuideRoute) {
    app.route = { name: route }
  }
</script>

{#snippet visualPreview(kind: GuideVisual)}
  {#if kind === 'context-meter'}
    <div class="ui-demo" aria-hidden="true">
      <div class="demo-row">
        <span class="demo-pill">Orchestrator · Claude</span>
        <span class="demo-meter warn"><span class="demo-fill" style="width:64%"></span></span>
        <span class="demo-num mono">64%</span>
      </div>
      <div class="demo-banner warn">
        <span>{lang === 'es' ? 'Contexto al 64% — guarda decisiones y limpia el escritorio' : 'Context at 64% — save decisions and clear the desk'}</span>
        <span class="demo-btn primary">Save &amp; /clear</span>
      </div>
    </div>
  {:else if kind === 'worktrees'}
    <div class="ui-demo" aria-hidden="true">
      <div class="demo-branches">
        <div class="demo-branch main">
          <Icon name="git-branch" size={12} />
          <span class="mono">main</span>
          <span class="muted">{lang === 'es' ? 'tu versión estable' : 'your safe branch'}</span>
        </div>
        <div class="demo-branch wt">
          <Icon name="git-branch" size={12} />
          <span class="mono">tofu/backend-1</span>
          <span class="muted">src/server/</span>
        </div>
        <div class="demo-branch wt">
          <Icon name="git-branch" size={12} />
          <span class="mono">tofu/ui-2</span>
          <span class="muted">src/client/</span>
        </div>
      </div>
    </div>
  {:else if kind === 'diff-review'}
    <div class="ui-demo" aria-hidden="true">
      <div class="demo-diff">
        <div class="dline del"><span class="dnum">14</span><span>- const price = 100</span></div>
        <div class="dline add"><span class="dnum">14</span><span class="dplus">+</span><span>+ const price = 50</span></div>
        <div class="dnote">
          <span class="mono">shop.luau:14</span>
          <span>{lang === 'es' ? '“Cambia 50 por 75 Estrellas”' : '“Make Double Jump 75 Stars instead”'}</span>
          <span class="demo-btn primary">Send to Agent</span>
        </div>
      </div>
    </div>
  {:else if kind === 'rewind'}
    <div class="ui-demo" aria-hidden="true">
      <div class="demo-msg-row">
        <span class="demo-msg">{lang === 'es' ? 'Prueba gravedad lunar en todo el mapa' : 'Try low-gravity physics across the whole map'}</span>
        <span class="demo-btn"><Icon name="rotate-ccw" size={11} /> Rewind</span>
      </div>
      <div class="demo-row">
        <span class="mono demo-stat">M src/physics.luau +12 -3</span>
        <span class="demo-btn primary">Restore</span>
        <span class="demo-btn">Undo</span>
      </div>
    </div>
  {:else if kind === 'orchestra-tree'}
    <div class="ui-demo" aria-hidden="true">
      <div class="demo-tree">
        <div class="dt-node top">
          <strong>{lang === 'es' ? 'Tú → Orquestador' : 'You → Orchestrator'}</strong>
          <span class="muted">Claude · Spec + Merge</span>
        </div>
        <div class="dt-line"></div>
        <div class="dt-kids">
          <div class="dt-node">
            <strong>Scripter</strong>
            <span class="muted">Antigravity · worktree</span>
          </div>
          <div class="dt-node">
            <strong>UI / Reviewer</strong>
            <span class="muted">Fresh context</span>
          </div>
        </div>
      </div>
    </div>
  {:else if kind === 'modes'}
    <div class="ui-demo" aria-hidden="true">
      <div class="demo-modes">
        <div class="dm-box">
          <strong><Icon name="sun" size={12} /> Co-Pilot</strong>
          <span>{lang === 'es' ? 'Tú guías paso a paso · Split · Diff · Canvas' : 'You steer turn by turn · Split · Diff · Canvas'}</span>
        </div>
        <div class="dm-box night">
          <strong><Icon name="moon" size={12} /> Factory</strong>
          <span>{lang === 'es' ? 'Board + Checks 0 tok · Tope 5h ≤65% · Morning Report' : 'Board + 0-tok Checks · 5h cap ≤65% · Morning Report'}</span>
        </div>
      </div>
    </div>
  {/if}
{/snippet}

{#snippet renderChapter(ch: (typeof copy.chapters)[number])}
  <article class="chapter" data-chapter={ch.id}>
    <div class="ch-head">
      <Cat mood={ch.mood} size={62} />
      <div class="ch-titles">
        <h2 class="title">{ch.title}</h2>
        <p class="ch-sub muted">{ch.subtitle}</p>
      </div>
    </div>
    <p class="ch-intro">{ch.intro}</p>

    <div class="entries">
      {#each ch.cards as card (card.title)}
        <section class="entry">
          <div class="entry-top">
            <h3>{card.title}</h3>
            {#if card.action}
              <button type="button" class="go-btn" onclick={() => go(card.action!.route)}>
                <span>{card.action.label}</span>
                <Icon name="chevron-right" size={13} />
              </button>
            {/if}
          </div>

          {#if card.where?.length}
            <div class="where-bar">
              <span class="where-lbl">{copy.whereLabel}:</span>
              <span class="crumbs">
                {#each card.where as step, idx (step + idx)}
                  {#if idx > 0}<span class="csep" aria-hidden="true">›</span>{/if}
                  <span class="crumb">{step}</span>
                {/each}
              </span>
            </div>
          {/if}

          {#if card.analogy}
            <p class="analogy">
              <span class="klabel">{copy.analogyLabel}:</span>
              {card.analogy}
            </p>
          {/if}

          <p class="ebody">{card.body}</p>

          {#if card.visual}
            {@render visualPreview(card.visual)}
          {/if}

          {#if card.doExample || card.dontExample}
            <div class="prompt-compare">
              {#if card.doExample}
                <div class="pc-box good">
                  <span class="pc-lbl">{copy.doLabel}</span>
                  <p>{card.doExample}</p>
                </div>
              {/if}
              {#if card.dontExample}
                <div class="pc-box bad">
                  <span class="pc-lbl">{copy.dontLabel}</span>
                  <p>{card.dontExample}</p>
                </div>
              {/if}
            </div>
          {/if}

          {#if card.code}
            <pre class="ecode mono"><code>{card.code}</code></pre>
          {/if}

          {#if card.tip}
            <p class="etip">
              <span class="klabel">{copy.tipLabel}:</span>
              {card.tip}
            </p>
          {/if}
        </section>
      {/each}
    </div>

    {#if ch.checklist?.length}
      <div class="checklist">
        <p class="chk-title">{copy.checklistLabel}</p>
        <ul>
          {#each ch.checklist as item (item)}
            <li>{item}</li>
          {/each}
        </ul>
      </div>
    {/if}
  </article>
{/snippet}

<section class="guide-page">
  <header class="guide-head">
    {#if app.narrow}
      <button type="button" class="btn icon" title="Back" aria-label="Back" onclick={() => (app.route = { name: 'home' })}>
        <Icon name="arrow-left" size={18} />
      </button>
    {/if}
    <div class="head-title">
      <h1 class="title">{copy.pageTitle}</h1>
      <span class="muted small head-sub">{copy.pageSubtitle}</span>
    </div>
    <span class="grow"></span>
    <div class="lang-seg" role="group" aria-label="Guide language">
      <button type="button" class:on={lang === 'en'} onclick={() => setLang('en')}>EN</button>
      <button type="button" class:on={lang === 'es'} onclick={() => setLang('es')}>ES</button>
    </div>
  </header>

  <div class="guide-body">
    {#if !app.narrow}
      <aside class="toc scroll" aria-label={copy.tocLabel}>
        <p class="toc-label">{copy.tocLabel}</p>
        {#each copy.chapters.slice(0, 1) as ch (ch.id)}
          <button type="button" class="toc-item" class:on={activeId === ch.id && !query.trim()} onclick={() => jumpTo(ch.id)}>
            {ch.title}
          </button>
        {/each}
        <button type="button" class="toc-item" class:on={activeId === 'chat-vs-ui' && !query.trim()} onclick={() => jumpTo('chat-vs-ui')}>
          {copy.chatVsTitle}
        </button>
        {#each copy.chapters.slice(1) as ch (ch.id)}
          <button type="button" class="toc-item" class:on={activeId === ch.id && !query.trim()} onclick={() => jumpTo(ch.id)}>
            {ch.title}
          </button>
        {/each}
        <button type="button" class="toc-item" class:on={activeId === 'shortcuts' && !query.trim()} onclick={() => jumpTo('shortcuts')}>
          {copy.shortcutsTitle}
        </button>

        <div class="toc-links">
          {#each copy.quickActions as act (act.route)}
            <button type="button" class="quick-link" onclick={() => go(act.route)}>
              <span>{act.label}</span>
              <Icon name="chevron-right" size={13} />
            </button>
          {/each}
        </div>
      </aside>
    {/if}

    <div class="content scroll" bind:this={scroller}>
      <div class="content-inner">
        <div class="hero-strip">
          <div class="hero-top">
            <Cat mood="teacher" size={76} />
            <div class="hero-text">
              <div class="search-box">
                <Icon name="search" size={14} />
                <input
                  type="search"
                  bind:value={query}
                  placeholder={copy.searchPlaceholder}
                  aria-label={copy.searchPlaceholder}
                />
                {#if query}
                  <button type="button" class="clear-btn" onclick={() => (query = '')}>{copy.clearSearch}</button>
                {/if}
              </div>
            </div>
          </div>

          {#if !query.trim()}
            <div class="goals-wrap">
              <p class="goals-lbl">{copy.goalsLabel}</p>
              <div class="goals-grid">
                {#each copy.quickGoals as g (g.chapterId)}
                  <button type="button" class="goal-card" onclick={() => jumpTo(g.chapterId)}>
                    <Cat mood={g.mood} size={40} />
                    <span>{g.label}</span>
                  </button>
                {/each}
              </div>
            </div>
          {/if}
        </div>

        {#if !hasAnyResult}
          <div class="empty-search">
            <Cat mood="detective" size={76} />
            <p class="muted">{copy.noMatches}</p>
            <button type="button" class="btn" onclick={() => ((query = ''), (chatFilter = 'all'))}>{copy.clearSearch}</button>
          </div>
        {:else}
          {#if startChapter}
            {@render renderChapter(startChapter)}
          {/if}

          {#if showChatVsSection}
            <article class="chapter" data-chapter="chat-vs-ui">
              <div class="ch-head">
                <Cat mood="shield" size={62} />
                <div class="ch-titles">
                  <h2 class="title">{copy.chatVsTitle}</h2>
                  <p class="ch-sub muted">{copy.chatVsSubtitle}</p>
                </div>
              </div>
              <p class="ch-intro">{copy.chatVsIntro}</p>

              <div class="rule-filters" role="tablist" aria-label={copy.chatVsTitle}>
                <button type="button" class:on={chatFilter === 'all'} onclick={() => (chatFilter = 'all')}>{copy.filterAll}</button>
                <button type="button" class:on={chatFilter === 'button'} onclick={() => (chatFilter = 'button')}>{copy.filterButton}</button>
                <button type="button" class:on={chatFilter === 'chat'} onclick={() => (chatFilter = 'chat')}>{copy.filterChat}</button>
              </div>

              <div class="rules-list">
                {#each visibleRules as r (r.id)}
                  <div class="rule-card" class:is-btn={r.mode === 'button'} class:is-chat={r.mode === 'chat'}>
                    <div class="rule-head">
                      <strong>{r.situation}</strong>
                      <span class="rule-tag" class:btn-tag={r.mode === 'button'} class:chat-tag={r.mode === 'chat'}>
                        {r.mode === 'button' ? copy.badgeButton : copy.badgeChat}
                      </span>
                    </div>
                    <div class="rule-cols">
                      <p class="rule-avoid"><span class="klabel">{copy.avoidLabel}:</span> {r.avoid}</p>
                      <p class="rule-do"><span class="klabel">{copy.insteadLabel}:</span> {r.instead}</p>
                    </div>
                    <div class="where-bar">
                      <span class="where-lbl">{copy.whereLabel}:</span>
                      <span class="crumbs">
                        {#each r.where as step, idx (step + idx)}
                          {#if idx > 0}<span class="csep" aria-hidden="true">›</span>{/if}
                          <span class="crumb">{step}</span>
                        {/each}
                      </span>
                    </div>
                  </div>
                {/each}
              </div>
            </article>
          {/if}

          {#each restChapters as ch (ch.id)}
            {@render renderChapter(ch)}
          {/each}
        {/if}

        {#if !query.trim()}
          <article class="chapter" data-chapter="shortcuts">
            <div class="ch-head">
              <Cat mood="coding" size={58} />
              <div class="ch-titles">
                <h2 class="title">{copy.shortcutsTitle}</h2>
              </div>
            </div>
            <div class="shortcuts-table">
              {#each copy.shortcuts as sc (sc.keys)}
                <div class="sc-row">
                  <kbd class="mono">{sc.keys}</kbd>
                  <span>{sc.what}</span>
                </div>
              {/each}
            </div>
          </article>
        {/if}
      </div>
    </div>
  </div>
</section>

<style>
  .guide-page {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-width: 0;
    background: var(--bg);
  }
  .guide-head {
    display: flex;
    align-items: center;
    gap: 10px;
    min-height: 52px;
    padding: 8px 16px;
    border-bottom: 1px solid var(--line);
    flex: none;
  }
  .head-title {
    display: flex;
    align-items: baseline;
    gap: 12px;
    min-width: 0;
    flex-wrap: wrap;
  }
  .head-title h1 {
    margin: 0;
    font-size: 18px;
    white-space: nowrap;
  }
  .head-sub {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .grow {
    flex: 1;
  }
  .lang-seg {
    display: inline-flex;
    padding: 2px;
    border: 1px solid var(--line);
    border-radius: 7px;
    background: var(--bg-side);
    gap: 2px;
    flex: none;
  }
  .lang-seg button {
    height: 24px;
    padding: 0 10px;
    border: 0;
    border-radius: 5px;
    background: transparent;
    color: var(--fg-soft);
    font-size: 12px;
    font-weight: 700;
  }
  .lang-seg button.on {
    background: var(--ink);
    color: var(--bg);
  }
  .guide-body {
    flex: 1;
    min-height: 0;
    display: flex;
  }
  .toc {
    width: 240px;
    flex: none;
    border-right: 1px solid var(--line);
    background: var(--bg-side);
    padding: 14px 10px 20px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .toc-label {
    margin: 0 0 6px;
    padding: 0 10px;
    font-size: 12px;
    font-weight: 700;
    color: var(--muted);
  }
  .toc-item {
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--fg-soft);
    padding: 7px 10px;
    font-size: 13px;
    font-weight: 600;
    text-align: left;
    line-height: 1.3;
  }
  .toc-item:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .toc-item.on {
    background: var(--bg-active);
    color: var(--fg);
  }
  .toc-links {
    margin-top: auto;
    padding-top: 14px;
    border-top: 1px solid var(--line);
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .quick-link {
    display: flex;
    align-items: center;
    justify-content: space-between;
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--fg-soft);
    padding: 6px 10px;
    font-size: 12.5px;
    font-weight: 650;
  }
  .quick-link:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .content {
    flex: 1;
    min-width: 0;
    padding: 20px 24px 56px;
  }
  .content-inner {
    max-width: 800px;
    margin: 0 auto;
    display: flex;
    flex-direction: column;
    gap: 28px;
  }
  .hero-strip {
    display: flex;
    flex-direction: column;
    gap: 16px;
    padding-bottom: 20px;
    border-bottom: 1px solid var(--line);
  }
  .hero-top {
    display: flex;
    align-items: center;
    gap: 14px;
  }
  .hero-text {
    flex: 1;
    min-width: 0;
  }
  .search-box {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 38px;
    padding: 0 12px;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--bg-raise);
    color: var(--muted);
  }
  .search-box:focus-within {
    border-color: var(--ink);
  }
  .search-box input {
    flex: 1;
    min-width: 0;
    border: 0;
    background: none;
    color: var(--fg);
    font: inherit;
    font-size: 13.5px;
    outline: none;
  }
  .clear-btn {
    border: 0;
    background: none;
    color: var(--fg-soft);
    font-size: 12px;
    font-weight: 650;
    padding: 2px 6px;
    border-radius: 5px;
  }
  .clear-btn:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .goals-lbl {
    margin: 0 0 8px;
    font-size: 12.5px;
    font-weight: 700;
    color: var(--fg-soft);
  }
  .goals-grid {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 8px;
  }
  .goal-card {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 8px 10px;
    border: 1px solid var(--line);
    border-radius: 9px;
    background: var(--bg-raise);
    color: var(--fg);
    font-size: 13px;
    font-weight: 700;
    text-align: left;
  }
  .goal-card:hover {
    background: var(--bg-hover);
    border-color: var(--ink);
  }
  .empty-search {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 10px;
    padding: 42px 16px;
    text-align: center;
  }
  .empty-search p {
    margin: 0;
    max-width: 440px;
  }
  .chapter {
    scroll-margin-top: 16px;
    padding-bottom: 28px;
    border-bottom: 1px solid var(--line);
  }
  .chapter:last-child {
    border-bottom: 0;
  }
  .ch-head {
    display: flex;
    align-items: center;
    gap: 14px;
    margin-bottom: 10px;
  }
  .ch-titles {
    min-width: 0;
  }
  .ch-titles h2 {
    margin: 0 0 2px;
    font-size: 20px;
    line-height: 1.25;
  }
  .ch-sub {
    margin: 0;
    font-size: 13.5px;
  }
  .ch-intro {
    margin: 0 0 16px;
    color: var(--fg-soft);
    line-height: 1.6;
    font-size: 14.5px;
  }
  .rule-filters {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-bottom: 14px;
  }
  .rule-filters button {
    height: 30px;
    padding: 0 12px;
    border: 1px solid var(--line);
    border-radius: 7px;
    background: var(--bg-side);
    color: var(--fg-soft);
    font-size: 12.5px;
    font-weight: 700;
  }
  .rule-filters button:hover {
    color: var(--fg);
    border-color: var(--ink);
  }
  .rule-filters button.on {
    background: var(--ink);
    border-color: var(--ink);
    color: var(--bg);
  }
  .rules-list {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .rule-card {
    padding: 12px 14px;
    border: 1px solid var(--line);
    border-radius: 10px;
    background: var(--bg-raise);
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .rule-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
    font-size: 14px;
  }
  .rule-tag {
    font-size: 11.5px;
    font-weight: 700;
    padding: 2px 8px;
    border-radius: 5px;
    border: 1px solid var(--line);
    background: var(--bg-side);
    color: var(--fg-soft);
    white-space: nowrap;
  }
  .rule-tag.btn-tag {
    border-color: color-mix(in srgb, var(--green) 45%, var(--line));
    color: var(--green);
  }
  .rule-tag.chat-tag {
    border-color: color-mix(in srgb, var(--blue) 45%, var(--line));
    color: var(--blue);
  }
  .rule-cols {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px;
  }
  .rule-avoid,
  .rule-do {
    margin: 0;
    font-size: 13px;
    line-height: 1.5;
    padding: 8px 10px;
    border-radius: 7px;
    background: var(--bg-side);
    color: var(--fg-soft);
  }
  .rule-do {
    color: var(--fg);
  }
  .entries {
    display: flex;
    flex-direction: column;
    gap: 16px;
  }
  .entry {
    padding: 14px 16px;
    border: 1px solid var(--line);
    border-radius: 10px;
    background: var(--bg-raise);
    display: flex;
    flex-direction: column;
    gap: 9px;
  }
  .entry-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
  }
  .entry h3 {
    margin: 0;
    font-size: 15px;
    font-weight: 750;
    color: var(--fg);
  }
  .go-btn {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 26px;
    padding: 0 9px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--bg-side);
    color: var(--fg);
    font-size: 12px;
    font-weight: 700;
    flex: none;
  }
  .go-btn:hover {
    background: var(--bg-hover);
    border-color: var(--ink);
  }
  .where-bar {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    font-size: 12px;
  }
  .where-lbl {
    font-weight: 700;
    color: var(--muted);
  }
  .crumbs {
    display: inline-flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 4px;
  }
  .crumb {
    padding: 1px 7px;
    border-radius: 5px;
    border: 1px solid var(--line);
    background: var(--bg-side);
    color: var(--fg);
    font-weight: 650;
  }
  .csep {
    color: var(--muted);
    font-weight: 700;
  }
  .analogy,
  .ebody,
  .etip {
    margin: 0;
    font-size: 13.8px;
    line-height: 1.6;
    color: var(--fg-soft);
    white-space: pre-line;
  }
  .analogy {
    color: var(--fg);
  }
  .klabel {
    font-weight: 750;
    color: var(--fg);
    margin-right: 4px;
  }
  .etip {
    padding-top: 6px;
    border-top: 1px solid var(--line);
    font-size: 13px;
  }
  .ui-demo {
    padding: 10px 12px;
    border-radius: 8px;
    border: 1px solid var(--line);
    background: var(--bg-side);
    display: flex;
    flex-direction: column;
    gap: 8px;
    font-size: 12px;
  }
  .demo-row {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }
  .demo-pill {
    padding: 2px 8px;
    border-radius: 5px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    font-weight: 700;
    color: var(--fg);
  }
  .demo-meter {
    flex: 1;
    min-width: 90px;
    max-width: 180px;
    height: 7px;
    border-radius: 99px;
    background: var(--bg-hover);
    overflow: hidden;
  }
  .demo-fill {
    display: block;
    height: 100%;
    background: var(--amber);
    border-radius: 99px;
  }
  .demo-num {
    font-weight: 750;
    color: var(--amber);
  }
  .demo-banner {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    flex-wrap: wrap;
    padding: 6px 10px;
    border-radius: 6px;
    background: color-mix(in srgb, var(--amber) 10%, var(--bg-raise));
    color: var(--fg);
  }
  .demo-btn {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 2px 8px;
    border-radius: 5px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    color: var(--fg);
    font-weight: 700;
    font-size: 11.5px;
  }
  .demo-btn.primary {
    background: var(--ink);
    border-color: var(--ink);
    color: var(--bg);
  }
  .demo-branches {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .demo-branch {
    flex: 1 1 150px;
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 6px 9px;
    border-radius: 6px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    color: var(--fg);
  }
  .demo-diff {
    display: flex;
    flex-direction: column;
    gap: 2px;
    font-family: var(--font-mono);
    font-size: 11.5px;
  }
  .dline {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 2px 6px;
    border-radius: 4px;
  }
  .dline.del {
    background: color-mix(in srgb, var(--red) 12%, transparent);
    color: var(--fg);
  }
  .dline.add {
    background: color-mix(in srgb, var(--green) 14%, transparent);
    color: var(--fg);
  }
  .dnum {
    color: var(--muted);
    min-width: 18px;
  }
  .dplus {
    display: inline-grid;
    place-items: center;
    width: 15px;
    height: 15px;
    border-radius: 4px;
    background: var(--ink);
    color: var(--bg);
    font-weight: 800;
  }
  .dnote {
    margin-top: 4px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    flex-wrap: wrap;
    padding: 6px 8px;
    border-radius: 6px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    font-family: var(--font-ui, inherit);
  }
  .demo-msg-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    flex-wrap: wrap;
    padding: 6px 9px;
    border-radius: 6px;
    background: var(--bg-raise);
    border: 1px solid var(--line);
  }
  .demo-msg {
    color: var(--fg);
    font-weight: 600;
  }
  .demo-stat {
    color: var(--fg-soft);
  }
  .demo-tree {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 6px;
  }
  .dt-line {
    width: 1px;
    height: 12px;
    background: var(--line-strong, var(--line));
  }
  .dt-kids {
    display: flex;
    gap: 10px;
    flex-wrap: wrap;
    justify-content: center;
    width: 100%;
  }
  .dt-node {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 1px;
    padding: 6px 12px;
    border-radius: 7px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    min-width: 150px;
  }
  .demo-modes {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px;
  }
  .dm-box {
    display: flex;
    flex-direction: column;
    gap: 3px;
    padding: 8px 10px;
    border-radius: 7px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    color: var(--fg-soft);
  }
  .dm-box strong {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--fg);
  }
  .prompt-compare {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px;
  }
  .pc-box {
    padding: 9px 11px;
    border-radius: 7px;
    border: 1px solid var(--line);
    background: var(--bg-side);
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .pc-box.good {
    border-color: color-mix(in srgb, var(--green) 42%, var(--line));
  }
  .pc-lbl {
    font-size: 11.5px;
    font-weight: 750;
    color: var(--fg);
  }
  .pc-box.good .pc-lbl {
    color: var(--green);
  }
  .pc-box.bad .pc-lbl {
    color: var(--muted);
  }
  .pc-box p {
    margin: 0;
    font-size: 12.8px;
    line-height: 1.45;
    color: var(--fg-soft);
  }
  .ecode {
    margin: 2px 0;
    padding: 10px 12px;
    border-radius: 7px;
    border: 1px solid var(--line);
    background: var(--bg-side);
    font-size: 12.5px;
    line-height: 1.5;
    color: var(--fg);
    white-space: pre-wrap;
    overflow-x: auto;
  }
  .checklist {
    margin-top: 16px;
    padding: 12px 16px;
    border-radius: 10px;
    background: var(--bg-side);
  }
  .chk-title {
    margin: 0 0 8px;
    font-size: 13px;
    font-weight: 750;
    color: var(--fg);
  }
  .checklist ul {
    margin: 0;
    padding-left: 18px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    font-size: 13.5px;
    color: var(--fg-soft);
  }
  .shortcuts-table {
    display: flex;
    flex-direction: column;
    border-top: 1px solid var(--line);
  }
  .sc-row {
    display: flex;
    align-items: center;
    gap: 16px;
    padding: 9px 4px;
    border-bottom: 1px solid var(--line);
    font-size: 13.5px;
    color: var(--fg-soft);
  }
  .sc-row kbd {
    min-width: 136px;
    flex: none;
    padding: 2px 8px;
    border-radius: 5px;
    border: 1px solid var(--line);
    background: var(--bg-side);
    color: var(--fg);
    font-size: 12px;
    font-weight: 650;
    text-align: center;
  }
  @media (max-width: 760px) {
    .content {
      padding: 14px 14px 44px;
    }
    .head-sub {
      display: none;
    }
    .goals-grid,
    .rule-cols,
    .prompt-compare,
    .demo-modes {
      grid-template-columns: 1fr;
    }
    .sc-row {
      flex-direction: column;
      align-items: flex-start;
      gap: 4px;
    }
    .sc-row kbd {
      min-width: 0;
    }
  }
</style>
