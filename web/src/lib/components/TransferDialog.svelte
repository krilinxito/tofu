<script lang="ts">
  import { untrack } from 'svelte'
  import { app, type Dev } from '../state.svelte'
  import type { ImportProjectResult, Project } from '../types'
  import Icon from './Icon.svelte'

  // Transfers a project directly to another paired device or downloads a safe,
  // scrubbed .tar.gz archive locally (ADR 0027).
  let {
    sourceDev,
    project,
    onclose,
    ontransferred,
  }: {
    sourceDev: Dev
    project: Project
    onclose: () => void
    ontransferred?: (targetDev: Dev, newProject: Project) => void
  } = $props()

  const targets = $derived(app.devices.filter((d) => d.url !== sourceDev.url && d.online === true))

  let targetUrl = $state('')
  let folder = $state(untrack(() => project.id))
  let displayName = $state(untrack(() => project.name))

  let busy = $state(false)
  let status = $state('')
  let error = $state('')

  interface TransferSummary {
    targetDev: Dev
    imported: ImportProjectResult
    exportedFiles: number
    skippedSecrets: number
    hasGitBundle: boolean
    bytes: number
  }

  interface DownloadSummary {
    filename: string
    files: number
    skippedSecrets: number
    bytes: number
  }

  let transferResult = $state<TransferSummary | null>(null)
  let downloadSummary = $state<DownloadSummary | null>(null)

  $effect(() => {
    if (targets.length === 0) {
      targetUrl = ''
      return
    }
    if (!targets.some((d) => d.url === targetUrl)) {
      targetUrl = targets[0].url
    }
  })

  const targetDev = $derived(targets.find((d) => d.url === targetUrl) ?? null)
  const canSend = $derived(!busy && !!targetDev && folder.trim().length > 0)

  function formatSize(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
  }

  function deviceOptionLabel(d: Dev): string {
    const tags = d.info?.tags?.filter(Boolean) ?? []
    return tags.length > 0 ? `${d.name} (${tags.join(', ')})` : d.name
  }

  function targetPathPreview(d: Dev | null, rel: string): string {
    const clean = rel.trim().replace(/^[/\\]+/, '')
    if (!clean) return ''
    const isWin = d?.info?.os === 'windows'
    const sep = isWin ? '\\' : '/'
    const normalized = clean.replace(/[/\\]+/g, sep)
    return `~${sep}${normalized}`
  }

  async function sendToDevice() {
    const dest = targetDev
    const destFolder = folder.trim()
    const destName = displayName.trim() || project.name
    if (!dest || !destFolder || busy) return

    busy = true
    error = ''
    downloadSummary = null
    status = `Packing ${project.name} on ${sourceDev.name}…`
    try {
      const bundle = await sourceDev.api.exportProjectBundle(project.id)
      status = `Sending ${formatSize(bundle.blob.size)} to ${dest.name}…`
      const imported = await dest.api.importProjectBundle(destFolder, destName, bundle.blob)
      status = `Refreshing projects on ${dest.name}…`
      try {
        await app.loadProjects(dest, true)
      } catch {
        /* non-fatal: import already succeeded */
      }
      transferResult = {
        targetDev: dest,
        imported,
        exportedFiles: bundle.files,
        skippedSecrets: bundle.skippedSecrets,
        hasGitBundle: bundle.hasGitBundle,
        bytes: bundle.blob.size,
      }
      app.notify(`Sent ${imported.project.name} to ${dest.name}`, 'happy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
      status = ''
    }
  }

  async function downloadArchive() {
    if (busy) return
    busy = true
    error = ''
    status = `Packing ${project.name} archive…`
    try {
      const bundle = await sourceDev.api.exportProjectBundle(project.id)
      const filename = `${project.id}.tar.gz`
      const url = URL.createObjectURL(bundle.blob)
      try {
        const a = document.createElement('a')
        a.href = url
        a.download = filename
        document.body.appendChild(a)
        a.click()
        a.remove()
      } finally {
        setTimeout(() => URL.revokeObjectURL(url), 1000)
      }
      downloadSummary = {
        filename,
        files: bundle.files,
        skippedSecrets: bundle.skippedSecrets,
        bytes: bundle.blob.size,
      }
      app.notify(`Downloaded ${filename}`, 'happy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
      status = ''
    }
  }

  function openTransferred() {
    if (!transferResult) return
    const { targetDev: dest, imported } = transferResult
    if (ontransferred) {
      ontransferred(dest, imported.project)
    } else {
      app.route = { name: 'projects', device: dest.url, project: imported.project.id }
    }
    onclose()
  }

  function onkey(e: KeyboardEvent) {
    if (e.defaultPrevented) return
    if (e.key === 'Escape' && !busy) onclose()
  }
</script>

<svelte:window onkeydown={onkey} />

<div class="scrim" role="presentation" onclick={() => !busy && onclose()}></div>
<div class="sheet surface" role="dialog" aria-label="Transfer {project.name}">
  <header>
    <div class="head">
      <Icon name="share-2" size={18} />
      <div class="head-text">
        <span class="name">Transfer {project.name}</span>
        <span class="muted small">from {sourceDev.name}</span>
      </div>
    </div>
    <button class="btn icon" title="Close" disabled={busy} onclick={onclose}><Icon name="x" /></button>
  </header>

  <div class="body">
    {#if transferResult}
      {@const res = transferResult}
      <div class="summary-box">
        <div class="summary-head">
          <span class="check-badge"><Icon name="check" size={14} stroke={2.4} /></span>
          <div>
            <strong>Transferred to {res.targetDev.name}</strong>
            <p class="muted small mono">{res.imported.project.root}</p>
          </div>
        </div>
        <dl class="stats">
          <div>
            <dt>Files copied</dt>
            <dd>{res.imported.files}</dd>
          </div>
          <div>
            <dt>Secrets skipped</dt>
            <dd>{res.skippedSecrets}</dd>
          </div>
          <div>
            <dt>Git history</dt>
            <dd>{res.imported.restored_git ? 'Restored' : res.hasGitBundle ? 'Not restored' : 'None'}</dd>
          </div>
          <div>
            <dt>Archive size</dt>
            <dd>{formatSize(res.bytes)}</dd>
          </div>
        </dl>
      </div>
    {:else}
      {#if targets.length > 0}
        <div class="section">
          <div class="section-title">
            <Icon name="send" size={15} />
            <span>Send to another device</span>
          </div>

          <label class="row-field">
            <span class="label">Target device</span>
            <select class="field" bind:value={targetUrl} disabled={busy}>
              {#each targets as d (d.url)}
                <option value={d.url}>{deviceOptionLabel(d)}</option>
              {/each}
            </select>
          </label>

          <label class="row-field">
            <span class="label">Destination folder inside $HOME</span>
            <input
              class="field mono"
              placeholder="e.g. code/my-app"
              bind:value={folder}
              disabled={busy}
              onkeydown={(e) => e.key === 'Enter' && canSend && sendToDevice()}
            />
            {#if targetPathPreview(targetDev, folder)}
              <span class="muted small mono preview">{targetPathPreview(targetDev, folder)}</span>
            {/if}
          </label>

          <label class="row-field">
            <span class="label">Display name</span>
            <input
              class="field"
              placeholder={project.name}
              bind:value={displayName}
              disabled={busy}
              onkeydown={(e) => e.key === 'Enter' && canSend && sendToDevice()}
            />
          </label>
        </div>
      {:else}
        <div class="info-box">
          <Icon name="laptop" size={16} />
          <div>
            <strong>No other online devices</strong>
            <p class="small">
              Pair and bring another computer online to send projects directly, or download a safe archive below.
            </p>
          </div>
        </div>
      {/if}

      <div class="security-note">
        <Icon name="lock" size={14} />
        <p class="small">
          Transfers directly between your paired devices over Tailscale. Secret files (.env, keys, certificates) and build caches (node_modules, target) are automatically excluded.
        </p>
      </div>

      {#if status}
        <div class="status-bar" role="status">
          <Icon name="refresh-cw" size={14} />
          <span class="small">{status}</span>
        </div>
      {/if}

      {#if downloadSummary}
        <div class="download-ok small">
          <Icon name="check" size={14} stroke={2.2} />
          <span>
            Saved <span class="mono">{downloadSummary.filename}</span> ({formatSize(downloadSummary.bytes)}, {downloadSummary.files} file{downloadSummary.files === 1 ? '' : 's'}, {downloadSummary.skippedSecrets} secret{downloadSummary.skippedSecrets === 1 ? '' : 's'} skipped).
          </span>
        </div>
      {/if}
    {/if}

    {#if error}
      <p class="error">{error}</p>
    {/if}
  </div>

  <footer>
    {#if transferResult}
      <span class="grow"></span>
      <button class="btn" onclick={onclose}>Close</button>
      <button class="btn primary" onclick={openTransferred}>
        <Icon name="folder-open" size={15} />
        Open on {transferResult.targetDev.name}
      </button>
    {:else if targets.length > 0}
      <button class="btn outline" disabled={busy} onclick={downloadArchive}>
        <Icon name="download" size={15} />
        Download .tar.gz
      </button>
      <span class="grow"></span>
      <button class="btn" disabled={busy} onclick={onclose}>Cancel</button>
      <button class="btn primary" disabled={!canSend} onclick={sendToDevice}>
        <Icon name="send" size={15} />
        {busy ? 'Transferring…' : `Send to ${targetDev?.name ?? 'device'}`}
      </button>
    {:else}
      <span class="grow"></span>
      <button class="btn" disabled={busy} onclick={onclose}>Cancel</button>
      <button class="btn primary" disabled={busy} onclick={downloadArchive}>
        <Icon name="download" size={15} />
        {busy ? 'Packing…' : 'Download archive (.tar.gz)'}
      </button>
    {/if}
  </footer>
</div>

<style>
  .scrim {
    position: fixed;
    inset: 0;
    background: #2623222e;
    backdrop-filter: blur(1.5px);
    z-index: var(--z-sheet, 120);
  }
  .sheet {
    position: fixed;
    z-index: calc(var(--z-sheet, 120) + 1);
    top: 10vh;
    left: 50%;
    transform: translateX(-50%);
    width: min(520px, calc(100vw - 24px));
    max-height: 84vh;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
  }
  @media (max-width: 760px) {
    .sheet {
      top: auto;
      bottom: 0;
      width: 100vw;
      max-height: 94dvh;
      border-radius: var(--r-lg) var(--r-lg) 0 0;
      border-bottom: 0;
      padding-bottom: env(safe-area-inset-bottom);
    }
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 14px 12px 6px 18px;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
  }
  .head-text {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .name {
    font-weight: 700;
    font-size: 15px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .body {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 8px 20px 4px;
  }
  p {
    margin: 0;
    line-height: 1.45;
  }
  .small {
    font-size: 12.5px;
  }
  .section {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .section-title {
    display: flex;
    align-items: center;
    gap: 8px;
    font-weight: 700;
    font-size: 13.5px;
  }
  .row-field {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .row-field .field {
    height: 36px;
  }
  .preview {
    padding-left: 2px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .info-box {
    display: flex;
    gap: 10px;
    align-items: flex-start;
    padding: 10px 12px;
    border-radius: 10px;
    border: 1px solid var(--line);
    background: var(--bg-hover);
    color: var(--fg-soft);
  }
  .info-box :global(svg) {
    flex: none;
    margin-top: 2px;
  }
  .info-box strong {
    display: block;
    color: var(--fg);
    font-size: 13px;
    margin-bottom: 2px;
  }
  .security-note {
    display: flex;
    gap: 8px;
    align-items: flex-start;
    padding: 10px 12px;
    border-radius: 10px;
    background: var(--bg-side);
    color: var(--fg-soft);
  }
  .security-note :global(svg) {
    flex: none;
    margin-top: 2px;
    color: var(--green);
  }
  .status-bar {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 12px;
    border-radius: 10px;
    background: var(--bg-hover);
    color: var(--fg-soft);
  }
  .status-bar :global(svg) {
    animation: spin 1.1s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
  .download-ok {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 8px 12px;
    border-radius: 10px;
    background: color-mix(in srgb, var(--green) 14%, transparent);
    color: var(--fg);
  }
  .download-ok :global(svg) {
    flex: none;
    margin-top: 2px;
    color: var(--green);
  }
  .summary-box {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 14px;
    border-radius: 12px;
    border: 1px solid var(--line);
    background: var(--bg-side);
  }
  .summary-head {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    min-width: 0;
  }
  .summary-head > div {
    min-width: 0;
  }
  .summary-head p {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .check-badge {
    display: grid;
    place-items: center;
    flex: none;
    width: 24px;
    height: 24px;
    border-radius: 4px;
    background: var(--green);
    color: #fff;
  }
  .stats {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px 14px;
    margin: 0;
    padding-top: 10px;
    border-top: 1px solid var(--line);
  }
  .stats dt {
    font-size: 11.5px;
    font-weight: 700;
    color: var(--muted);
  }
  .stats dd {
    margin: 0;
    font-size: 14px;
    font-weight: 700;
    color: var(--fg);
  }
  .error {
    color: var(--red);
    font-size: 13px;
  }
  footer {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    padding: 12px 20px 18px;
  }
  footer .btn {
    height: 38px;
  }
  .grow {
    flex: 1;
  }
</style>
