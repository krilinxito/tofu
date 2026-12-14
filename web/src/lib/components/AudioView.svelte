<script lang="ts">
  import type WaveSurfer from 'wavesurfer.js'
  import type { Daemon } from '../api'
  import { clock, drawsWave } from '../preview'
  import Icon from './Icon.svelte'

  // One per version of a file: the parent remounts it when it changes.
  let { api, project, path, size, onfail }: {
    api: Daemon
    project: string
    path: string
    size: number
    onfail: (why: string) => void
  } = $props()

  let box = $state<HTMLElement>()
  let audio = $state<HTMLAudioElement>()
  let url = $state('')
  let drawn = $state(false)
  let playing = $state(false)
  let at = $state(0)
  let length = $state(0)

  const name = $derived(path.split('/').pop()!)

  $effect(() => {
    if (!audio || !box) return
    const [el, into] = [audio, box]
    let live = true
    let made = ''
    let wave: WaveSurfer | undefined
    ;(async () => {
      if (!drawsWave(path, size)) {
        const link = await api.fileLink(project, path)
        if (live) url = link
        return
      }
      const [{ default: WS }, blob] = await Promise.all([import('wavesurfer.js'), api.file(project, path).then((r) => r.blob())])
      if (!live) return
      const css = getComputedStyle(into)
      wave = WS.create({
        container: into,
        media: el,
        height: 110,
        barWidth: 3,
        barGap: 2,
        barRadius: 3,
        normalize: true,
        dragToSeek: true,
        waveColor: css.getPropertyValue('--muted'),
        progressColor: css.getPropertyValue('--ink'),
        cursorColor: css.getPropertyValue('--ink'),
      })
      wave.on('ready', () => (drawn = true))
      url = made = URL.createObjectURL(blob)
      // If it can't be decoded it may still play, without its picture.
      await wave.load(made).catch(() => {})
    })().catch((e) => live && onfail(e instanceof Error ? e.message : String(e)))
    return () => {
      live = false
      wave?.destroy()
      if (made) URL.revokeObjectURL(made)
    }
  })

  function toggle() {
    if (audio!.paused) audio!.play().catch(() => {})
    else audio!.pause()
  }
</script>

<div class="audio">
  <p class="name">{name}</p>
  <div class="wave" class:empty={!drawn} bind:this={box}></div>
  {#if !drawn}
    <input type="range" aria-label="Position" min="0" max={length || 1} step="0.1" value={at} oninput={(e) => (audio!.currentTime = +e.currentTarget.value)} />
  {/if}
  <div class="controls">
    <span>{clock(at)}</span>
    <button class="btn primary play" title={playing ? 'Pause' : 'Play'} disabled={!url} onclick={toggle}>
      <Icon name={playing ? 'pause' : 'play'} size={18} />
    </button>
    <span>{clock(length)}</span>
  </div>
  <audio
    bind:this={audio}
    src={url || undefined}
    preload="metadata"
    onplay={() => (playing = true)}
    onpause={() => (playing = false)}
    ontimeupdate={(e) => (at = e.currentTarget.currentTime)}
    ondurationchange={(e) => (length = e.currentTarget.duration)}
    onerror={() => url && onfail('This browser can’t play it. You can download it.')}
  ></audio>
</div>

<style>
  .audio {
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: 14px;
    height: 100%;
    max-width: 760px;
    margin: 0 auto;
    padding: 20px;
  }
  .name {
    margin: 0;
    text-align: center;
    font-weight: 650;
    overflow-wrap: anywhere;
  }
  .wave.empty {
    height: 0;
    overflow: hidden;
  }
  input {
    width: 100%;
    accent-color: var(--ink);
  }
  .controls {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 18px;
    font-size: 13px;
    font-variant-numeric: tabular-nums;
    color: var(--muted);
  }
  .play {
    width: 46px;
    height: 46px;
    padding: 0;
    justify-content: center;
  }
</style>
