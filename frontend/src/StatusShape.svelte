<script lang="ts">
  // A sandbox's state as shape and colour (docs/design/README.md): filled
  // circle = ok, dashed ring = busy, triangle = error, rounded square =
  // stopped, two pause bars = suspended. A gateway's health uses the first
  // three, and none = grey dashed ring while it is unknown. internal/trayicon draws the same
  // shapes for the menu.
  let { state }: { state: string } = $props();
</script>

<svg class={state} width="10" height="10" viewBox="0 0 16 16" aria-hidden="true">
  {#if state === "error"}
    <path d="M8 1.8L14.6 13.6H1.4Z" />
  {:else if state === "busy" || state === "none"}
    <circle cx="8" cy="8" r="5.5" />
  {:else if state === "stopped"}
    <rect x="3" y="3" width="10" height="10" rx="2" />
  {:else if state === "suspended"}
    <rect x="3" y="2.5" width="3.5" height="11" rx="1" />
    <rect x="9.5" y="2.5" width="3.5" height="11" rx="1" />
  {:else}
    <circle cx="8" cy="8" r="6" />
  {/if}
</svg>

<style>
  svg {
    flex: none;
    fill: var(--ok);
  }

  .busy,
  .none {
    fill: none;
    stroke: var(--busy);
    stroke-width: 2.4;
    stroke-dasharray: 4 2.6;
  }

  .none {
    stroke: var(--stopped);
  }

  .error {
    fill: var(--error);
  }

  .stopped {
    fill: var(--stopped);
  }

  .suspended {
    fill: var(--suspended);
  }
</style>
