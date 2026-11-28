<script lang="ts">
  import { expiry } from "./time";
  import type { DashboardWorkspace } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";

  // providerErr is set if reading the providers failed.
  let { workspace, providerErr }: { workspace: DashboardWorkspace; providerErr: string } = $props();

  const providers = $derived(workspace.providers ?? []);

  // The clock the expiry texts and colours follow between poll rounds.
  let now = $state(Date.now());
  $effect(() => {
    const timer = setInterval(() => (now = Date.now()), 30_000);
    return () => clearInterval(timer);
  });
</script>

<header>
  <h1>{workspace.name}</h1>
  <p class="subtitle">workspace</p>
</header>

<section>
  <h2>
    Providers
    {#if !providerErr && providers.length === 0}
      <span class="count">none</span>
    {/if}
  </h2>
  {#if providerErr}
    <p class="error-box">{providerErr}</p>
  {:else if providers.length > 0}
    <ul class="framed">
      {#each providers as p (p.name)}
        {@const e = expiry(p.expiresAt, now)}
        <li>
          <span class="name">{p.name}</span>
          <span class="type">{p.type}</span>
          <span class="expiry {e.level}" title={e.title || undefined}>{e.text}</span>
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  header {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  h1 {
    margin: 0;
    font-size: 22px;
    font-weight: 700;
    overflow-wrap: anywhere;
  }

  .subtitle {
    margin: 0;
    color: var(--text-subtitle);
  }

  section {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  h2 {
    display: flex;
    align-items: baseline;
    gap: 8px;
    margin: 0;
    font-size: 15px;
    font-weight: 700;
  }

  .count {
    font-size: 13px;
    font-weight: 400;
    color: var(--text-secondary);
  }

  .framed {
    margin: 0;
    padding: 0;
    list-style: none;
    border: 1px solid var(--separator);
    border-radius: 10px;
    overflow: hidden;
  }

  .framed li {
    display: flex;
    flex-wrap: wrap;
    gap: 4px 10px;
    align-items: baseline;
    padding: 10px 14px;
    user-select: text;
    -webkit-user-select: text;
  }

  .framed li + li {
    border-top: 1px solid var(--separator);
  }

  .name {
    font: 600 13px "SF Mono", ui-monospace, monospace;
    overflow-wrap: anywhere;
  }

  .type {
    flex: 1 1 auto;
    font: 12px "SF Mono", ui-monospace, monospace;
    color: var(--text-secondary);
  }

  .expiry {
    margin-left: auto;
    color: var(--text-secondary);
  }

  .expiry.soon {
    color: var(--busy);
  }

  .expiry.expired {
    color: var(--error);
    font-weight: 600;
  }
</style>
