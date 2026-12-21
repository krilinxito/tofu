<script lang="ts">
  import { kindLabel } from '../sessions'

  let {
    kind,
    size = 15,
    title,
    busy = false,
  }: {
    kind: string
    size?: number
    title?: string
    busy?: boolean
  } = $props()

  const uid = $props.id()
  const gradId = $derived(`agy-${uid}`)
  const label = $derived(title ?? kindLabel[kind] ?? kind)
</script>

<span class="agent-icon" class:busy style:width="{size}px" style:height="{size}px" title={title} aria-hidden={!title ? 'true' : undefined} aria-label={title ? label : undefined}>
  {#if kind === 'claude'}
    <!-- Claude Code mascot ("Clawd") -->
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <rect x="4" y="4" width="16" height="12" fill="#D97757" />
      <rect x="1.5" y="9" width="2.5" height="3.5" fill="#D97757" />
      <rect x="20" y="9" width="2.5" height="3.5" fill="#D97757" />
      <rect x="4.8" y="16" width="2" height="4" fill="#D97757" />
      <rect x="8.2" y="16" width="2" height="4" fill="#D97757" />
      <rect x="13.8" y="16" width="2" height="4" fill="#D97757" />
      <rect x="17.2" y="16" width="2" height="4" fill="#D97757" />
      <rect x="7.2" y="8" width="2.4" height="3.2" fill="#1B1918" />
      <rect x="14.4" y="8" width="2.4" height="3.2" fill="#1B1918" />
    </svg>
  {:else if kind === 'agy'}
    <!-- Google Antigravity arch mark -->
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <defs>
        <linearGradient id={gradId} x1="10%" y1="92%" x2="90%" y2="8%">
          <stop offset="0%" stop-color="#FC413D" />
          <stop offset="32%" stop-color="#FBBC05" />
          <stop offset="65%" stop-color="#00B95C" />
          <stop offset="100%" stop-color="#3186FF" />
        </linearGradient>
      </defs>
      <path
        d="M3.2 20C5.8 14.6 8.6 2.8 12 2.8C15.4 2.8 18.2 14.6 20.8 20C21.3 21.1 20.1 21.8 19 20.9C16.5 18.8 14.5 10.4 12 10.4C9.5 10.4 7.5 18.8 5 20.9C3.9 21.8 2.7 21.1 3.2 20Z"
        fill={`url(#${gradId})`}
      />
    </svg>
  {:else if kind === 'opencode'}
    <!-- OpenCode geometric block mark -->
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path fill-rule="evenodd" clip-rule="evenodd" d="M4 2.5H20V21.5H4V2.5ZM8 6.5V17.5H16V6.5H8Z" fill="currentColor" />
      <rect x="8" y="12.5" width="8" height="5" fill="currentColor" opacity="0.32" />
    </svg>
  {:else if kind === 'codex'}
    <!-- OpenAI Codex blossom mark -->
    <svg width={size} height={size} viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
      <path d="M22.2819 9.8211a5.9847 5.9847 0 0 0-.5157-4.9108 6.0462 6.0462 0 0 0-6.5098-2.9A6.0651 6.0651 0 0 0 4.9807 4.1818a5.9847 5.9847 0 0 0-3.9977 2.9 6.0462 6.0462 0 0 0 .7427 7.0966 5.98 5.98 0 0 0 .511 4.9107 6.051 6.051 0 0 0 6.5146 2.9001A5.9847 5.9847 0 0 0 13.2599 24a6.0557 6.0557 0 0 0 5.7718-4.2058 5.9894 5.9894 0 0 0 3.9977-2.9001 6.0557 6.0557 0 0 0-.7475-7.0729zm-9.022 12.6081a4.4755 4.4755 0 0 1-2.8764-1.0408l.1419-.0804 4.7783-2.7582a.7948.7948 0 0 0 .3927-.6813v-6.7369l2.02 1.1686a.071.071 0 0 1 .038.052v5.5826a4.504 4.504 0 0 1-4.4945 4.4944zm-9.6607-4.1254a4.4708 4.4708 0 0 1-.5346-3.0137l.142.0852 4.783 2.7582a.7712.7712 0 0 0 .7806 0l5.8428-3.3685v2.3324a.0804.0804 0 0 1-.0332.0615L9.74 19.9502a4.4992 4.4992 0 0 1-6.1408-1.6464zM2.3408 7.8956a4.485 4.485 0 0 1 2.3655-1.9728V11.6a.7664.7664 0 0 0 .3879.6765l5.8144 3.3543-2.0201 1.1685a.0757.757 0 0 1-.071 0l-4.8303-2.7865A4.504 4.504 0 0 1 2.3408 7.872zm16.5963 3.8558L13.1038 8.364 15.1192 7.2a.0757.0757 0 0 1 .071 0l4.8303 2.7913a4.4944 4.4944 0 0 1-.6765 8.1042v-5.6772a.79.79 0 0 0-.407-.667zm2.0107-3.0231l-.142-.0852-4.7735-2.7818a.7759.7759 0 0 0-.7854 0L9.409 9.2297V6.8974a.0662.0662 0 0 1 .0284-.0615l4.8303-2.7866a4.4992 4.4992 0 0 1 6.6802 4.66zM8.3065 12.863l-2.02-1.1638a.0804.0804 0 0 1-.038-.0567V6.0742a4.4992 4.4992 0 0 1 7.3757-3.4537l-.142.0805L8.704 5.459a.7948.7948 0 0 0-.3927.6813zm1.0976-2.3654l2.602-1.4998 2.6069 1.4998v2.9994l-2.5974 1.4997-2.6067-1.4997Z" />
    </svg>
  {:else if kind === 'shell'}
    <!-- Shell terminal prompt -->
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
      <path d="M12 19h8" />
      <path d="m4 17 6-6-6-6" />
    </svg>
  {:else}
    <!-- Generic fallback agent -->
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
      <path d="M12 8V4H8" />
      <rect x="4" y="8" width="16" height="12" rx="2" />
      <path d="M2 14h2" />
      <path d="M20 14h2" />
      <path d="M15 13v2" />
      <path d="M9 13v2" />
    </svg>
  {/if}
</span>

<style>
  .agent-icon {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: none;
    line-height: 0;
  }
  .agent-icon svg {
    display: block;
    flex: none;
  }
  .agent-icon.busy {
    animation: agent-pulse 1.6s ease-in-out infinite;
  }
  @keyframes agent-pulse {
    0%, 100% {
      opacity: 1;
      transform: scale(1);
    }
    50% {
      opacity: 0.72;
      transform: scale(0.92);
    }
  }
</style>
