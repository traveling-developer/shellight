<script lang="ts" module>
  const minute = 60_000;
  const hour = 60 * minute;
  const day = 24 * hour;

  // The full expiry time in the tooltip, like the sandbox's created time:
  // "24 Nov 2026, 14:00".
  const fullTime = new Intl.DateTimeFormat("en-GB", {
    day: "numeric",
    month: "short",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  });

  // span says how long ms is in its largest whole unit: "12 min", "5 h",
  // "3 d"; at least 1 min.
  function span(ms: number): string {
    if (ms < hour) return `${Math.max(1, Math.floor(ms / minute))} min`;
    if (ms < 2 * day) return `${Math.floor(ms / hour)} h`;
    return `${Math.floor(ms / day)} d`;
  }

  export type Expiry = {
    text: string;
    // expired: past; soon: within 24 h; empty otherwise.
    level: "" | "soon" | "expired";
    title: string; // the full time, empty if none
  };

  // expiry describes the first credential expiry at (RFC 3339, empty for
  // none) at the time now (ms since the epoch).
  export function expiry(at: string, now: number): Expiry {
    if (!at) return { text: "no expiry", level: "", title: "" };
    const t = Date.parse(at);
    if (Number.isNaN(t)) return { text: at, level: "", title: "" };
    const title = fullTime.format(t);
    const left = t - now;
    if (left <= 0) return { text: `expired ${span(-left)} ago`, level: "expired", title };
    return { text: `expires in ${span(left)}`, level: left < day ? "soon" : "", title };
  }
</script>

<script lang="ts">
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
