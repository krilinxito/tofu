<script lang="ts">
  // Tofu: a chibi white cat with blue eyes, shaped like a tofu cube (DESIGN §13.0).
  let { size = 28 }: { size?: number } = $props()
</script>

<svg width={size} height={size} viewBox="0 0 64 64" role="img" aria-label="Tofu">
  <g stroke="#3b342c" stroke-width="2" stroke-linejoin="round" stroke-linecap="round">
    <!-- cube: top, side, front -->
    <path d="M9 22 L17 14 L55 14 L47 22 Z" fill="#f3efe7" />
    <path d="M47 22 L55 14 L55 48 L47 56 Z" fill="#e2dccf" />
    <!-- ears, standing on the top face -->
    <path d="M14 22 L17 6.5 L28 18 Z" fill="#fff" />
    <path d="M36 18 L47 6.5 L50 22 Z" fill="#fff" />
    <rect x="9" y="22" width="38" height="34" rx="4" fill="#fff" />
  </g>
  <!-- inner ears -->
  <path d="M18 18.6 L19.2 11.4 L24.4 17 Z" fill="#f4b9c1" />
  <path d="M39.6 17 L44.8 11.4 L46 18.6 Z" fill="#f4b9c1" />
  <!-- eyes -->
  <g>
    <ellipse cx="19.5" cy="36.5" rx="4.2" ry="5" fill="#3f86d1" />
    <ellipse cx="36.5" cy="36.5" rx="4.2" ry="5" fill="#3f86d1" />
    <ellipse cx="19.5" cy="37.6" rx="2.2" ry="2.9" fill="#1e3f66" />
    <ellipse cx="36.5" cy="37.6" rx="2.2" ry="2.9" fill="#1e3f66" />
    <circle cx="18" cy="34.4" r="1.5" fill="#fff" />
    <circle cx="35" cy="34.4" r="1.5" fill="#fff" />
    <circle cx="21" cy="39.4" r="0.7" fill="#fff" opacity=".8" />
    <circle cx="38" cy="39.4" r="0.7" fill="#fff" opacity=".8" />
  </g>
  <!-- blush -->
  <ellipse cx="14.5" cy="44" rx="3" ry="1.6" fill="#f4b9c1" opacity=".7" />
  <ellipse cx="41.5" cy="44" rx="3" ry="1.6" fill="#f4b9c1" opacity=".7" />
  <!-- nose and mouth -->
  <path d="M26.8 42.4 L29.2 42.4 L28 43.7 Z" fill="#e48f9c" />
  <path
    d="M24.8 45 Q26.4 47 28 45 Q29.6 47 31.2 45"
    fill="none"
    stroke="#3b342c"
    stroke-width="1.4"
    stroke-linecap="round"
  />
</svg>

<style>
  svg {
    flex: none;
    display: block;
  }
</style>
