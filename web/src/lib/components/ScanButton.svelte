<script lang="ts">
  // Pairs the Android app by reading the QR code shown on a computer (ADR 0014).
  import { parseLink } from '../pairing'
  import { phone } from '../native'
  import { app } from '../state.svelte'
  import Icon from './Icon.svelte'

  let { big = false }: { big?: boolean } = $props()
  let error = $state('')

  async function scan() {
    error = ''
    try {
      const text = await phone.scan()
      if (!text) return
      const p = parseLink(text)
      if (!p) error = 'That code isn’t a Tofu pairing link.'
      else app.pair(p)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }
</script>

<button class="btn primary" class:big onclick={scan}><Icon name="scan-qr-code" size={16} />Scan the code</button>
{#if error}<p class="error">{error}</p>{/if}

<style>
  .big {
    height: 42px;
    padding: 0 22px;
    font-size: 15px;
  }
  .error {
    margin: 0;
    color: var(--red);
    font-size: 13px;
  }
</style>
