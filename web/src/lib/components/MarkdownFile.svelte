<script lang="ts">
  // A project's markdown file: like an agent's message, plus links to other
  // files and images that are in the project.
  import type { Daemon } from '../api'
  import { markdown } from '../markdown'
  import { previewKind } from '../preview'
  import { projectPath } from '../text'

  let { api, project, path, text, onopen }: {
    api: Daemon
    project: string
    path: string
    text: string
    onopen: (path: string) => void
  } = $props()

  const MAX_IMAGES = 60
  const html = $derived(markdown(text, true))
  let box: HTMLElement

  $effect(() => {
    html
    let live = true
    const urls: string[] = []
    for (const el of [...box.querySelectorAll<HTMLElement>('[data-src]')].slice(0, MAX_IMAGES)) {
      const at = projectPath(path, el.dataset.src!)
      if (!at || previewKind(at, 0) !== 'image') continue
      api
        .file(project, at)
        .then((r) => r.blob())
        .then((b) => {
          if (!live) return
          const img = new Image()
          img.alt = el.textContent ?? ''
          urls.push((img.src = URL.createObjectURL(b)))
          el.replaceChildren(img)
        })
        .catch(() => {}) // its name stays
    }
    return () => {
      live = false
      urls.forEach((u) => URL.revokeObjectURL(u))
    }
  })

  function follow(e: MouseEvent) {
    const ref = (e.target as Element).closest<HTMLElement>('[data-href]')?.dataset.href
    const at = ref && projectPath(path, ref)
    if (at) onopen(at)
  }
</script>

<!-- markdown() escapes HTML and only links to web addresses. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="page scroll" onclick={follow}><div class="md" bind:this={box}>{@html html}</div></div>

<style>
  .page {
    height: 100%;
    padding: 18px 22px 40px;
  }
  .md {
    max-width: 760px;
    margin: 0 auto;
    overflow-wrap: anywhere;
    line-height: 1.6;
  }
  .page :global([data-href]) {
    text-decoration: underline;
    text-decoration-color: var(--muted);
    text-underline-offset: 3px;
    cursor: pointer;
  }
  .page :global(img) {
    max-width: 100%;
    border-radius: var(--r);
  }
</style>
