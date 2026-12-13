<script lang="ts">
  // Tofu: a white cat shaped like a tofu cube (docs/brand/tofu-cat.png).
  let { size = 28 }: { size?: number } = $props()
</script>

<img src="/logo.png" width={size} height={size} alt="Tofu" draggable="false" />

<style>
  img {
    flex: none;
    display: block;
    user-select: none;
  }
</style>
