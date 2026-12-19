<script lang="ts">
  import { keyOf, lifecycle, lifecycleBusy, lifecycleFailed } from "./lifecycle.svelte";
  import { pendingProposals } from "./Proposals.svelte";
  import StatusShape from "./StatusShape.svelte";
  import { expiry } from "./time";
  import type {
    DashboardSandbox,
    DashboardWorkspace,
  } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";

  // providerErr is set if reading the providers failed. round is the number
  // of the poll round shown. onSandbox opens the view of a sandbox.
  let {
    workspace,
    providerErr,
    round,
    onSandbox,
  }: {
    workspace: DashboardWorkspace;
    providerErr: string;
    round: number;
    onSandbox: (sb: DashboardSandbox) => void;
  } = $props();

  const providers = $derived(workspace.providers ?? []);
  const sandboxes = $derived(workspace.sandboxes ?? []);
  const profileErrs = $derived([...new Set(providers.map((p) => p.profileErr).filter(Boolean))]);

  const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
  // Not known while reading them fails for a sandbox: 0 would say that
  // there is nothing to review.
  const proposalCount = $derived(
    sandboxes.some((sb) => sb.proposalErr)
      ? "proposals unknown"
      : `${count(
          sandboxes.reduce((n, sb) => n + pendingProposals(sb).length, 0),
          "proposal",
          "proposals",
        )} waiting`,
  );
  const summary = $derived(
    [
      count(sandboxes.length, "sandbox", "sandboxes"),
      // Not known while reading them fails.
      !providerErr && count(providers.length, "provider", "providers"),
      proposalCount,
    ]
      .filter(Boolean)
      .join(" · "),
  );

  const usedBy = (provider: string) => sandboxes.filter((sb) => sb.providers?.includes(provider));

  // "Ready", "Stopped · exit 0", "Error · image pull failed": the reason
  // says more than the exit code.
  function phaseLine(sb: DashboardSandbox): string {
    if (sb.reason) return `${sb.phase} · ${sb.reason}`;
    return sb.exitCode == null ? sb.phase : `${sb.phase} · exit ${sb.exitCode}`;
  }

  // The clock the expiry texts and colours follow between poll rounds.
  let now = $state(Date.now());
  $effect(() => {
    const timer = setInterval(() => (now = Date.now()), 30_000);
    return () => clearInterval(timer);
  });
</script>

<header>
  <p class="kind">Workspace</p>
  <h1>{workspace.name}</h1>
  <p class="subtitle">{summary}</p>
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
    {#each profileErrs as err (err)}
      <p class="error-box">{err}</p>
    {/each}
    <div class="table">
      <table>
        <thead>
          <tr>
            <th class="w-name">Name</th>
            <th class="w-profile">Profile</th>
            <th class="w-credentials">Credentials</th>
            <th class="w-expiry">Expiry</th>
            <th class="w-policy">Policy</th>
            <th class="w-used">Used by</th>
          </tr>
        </thead>
        <tbody>
          {#each providers as p (p.name)}
            {@const e = expiry(p.expiresAt, now)}
            <tr class={e.level}>
              <td class="name">{p.name}</td>
              <td>
                {p.profile}
                {#if p.category}<span class="sub">{p.category}</span>{/if}
              </td>
              <td title={p.credentialErr || undefined}>
                {#if p.credentialErr}
                  -
                {:else if p.credentials}
                  {p.credentials}
                  <span class="sub">{p.credentialKeys}</span>
                {:else}
                  {p.credentialKeys}
                {/if}
              </td>
              <td class="expiry {e.level}" title={e.title || undefined}>{e.text}</td>
              <td>
                {p.endpoints || (p.profileErr ? "-" : "no profile")}
                {#if p.binaries}<span class="sub">{p.binaries}</span>{/if}
              </td>
              <td>
                {#each usedBy(p.name) as sb, i (sb.name)}{i > 0 ? ", " : ""}<button
                    class="link"
                    onclick={() => onSandbox(sb)}>{sb.name}</button
                  >{:else}-{/each}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    <p class="hint">
      Expired and soon-expiring credentials (under 24 h) are marked here only, no notification. Create, update and
      rotate in the CLI.
    </p>
  {/if}
</section>

<section>
  <h2>
    Sandboxes
    {#if sandboxes.length === 0}
      <span class="count">none</span>
    {/if}
  </h2>
  {#if sandboxes.length > 0}
    <ul class="framed">
      {#each sandboxes as sb (sb.name)}
        {@const key = keyOf(sb)}
        {@const pending = pendingProposals(sb).length}
        <li>
          <StatusShape state={sb.state} />
          <button class="sandbox" onclick={() => onSandbox(sb)}>{sb.name}</button>
          <span class="phase" class:error={sb.state === "error"}>{phaseLine(sb)}</span>
          {#if pending > 0}
            <span class="badge" title="Pending policy proposals">{pending}</span>
          {/if}
          <!-- Only where it can start, unlike in the sandbox's header: a
               disabled button in every row would be noise. -->
          {#if sb.canStart}
            <button class="start" disabled={!!lifecycleBusy[key]} onclick={() => lifecycle("Start", sb, round)}>
              {lifecycleBusy[key]?.action === "Start" ? "Starting…" : "Start"}
            </button>
          {/if}
          {#if lifecycleFailed[key]}
            <p class="error-box failed">{lifecycleFailed[key].text}</p>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  header {
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  h1 {
    margin: 0;
    font-size: 22px;
    font-weight: 700;
    overflow-wrap: anywhere;
  }

  .kind,
  .subtitle,
  .hint {
    margin: 0;
  }

  .kind {
    font-size: 11px;
    color: var(--text-secondary);
  }

  .subtitle {
    color: var(--text-subtitle);
  }

  .hint {
    font-size: 12px;
    color: var(--text-secondary);
  }

  .table {
    border: 1px solid var(--separator);
    border-radius: 10px;
    overflow-x: auto;
  }

  table {
    width: 100%;
    /* Fits beside the sidebar in the window's default width (900 px); it
       scrolls sideways only in a narrower window. */
    min-width: 560px;
    table-layout: fixed;
    border-collapse: collapse;
  }

  th {
    padding: 8px 6px;
    background: var(--tile-bg);
    font-size: 11px;
    font-weight: 600;
    text-align: left;
    color: var(--text-secondary);
  }

  /* Every column has its width, so that at the table's narrowest a word
     like "endpoints" or "required" still fits on its line. Expiry holds
     only short forms: "never", "in 6 h", "2 d ago". */
  .w-name {
    width: 14%;
  }

  .w-profile {
    width: 16%;
  }

  .w-credentials {
    width: 17%;
  }

  .w-expiry {
    width: 11%;
  }

  .w-policy {
    width: 20%;
  }

  .w-used {
    width: 22%;
  }

  td {
    padding: 11px 6px;
    border-top: 1px solid var(--separator);
    overflow-wrap: anywhere;
    user-select: text;
    -webkit-user-select: text;
  }

  th:first-child,
  td:first-child {
    padding-left: 14px;
  }

  th:last-child,
  td:last-child {
    padding-right: 14px;
  }

  tr.soon {
    background: var(--busy-box-bg);
  }

  tr.expired {
    background: var(--error-box-bg);
  }

  .name {
    font-weight: 600;
  }

  .sub {
    display: block;
    font-size: 12px;
    color: var(--text-secondary);
  }

  .expiry {
    color: var(--text-subtitle);
  }

  .expiry.soon {
    color: var(--busy);
    font-weight: 600;
  }

  .expiry.expired {
    color: var(--error);
    font-weight: 600;
  }

  .link,
  .sandbox {
    padding: 0;
    border: 0;
    background: none;
    font: inherit;
    text-align: left;
    overflow-wrap: anywhere;
  }

  .link {
    color: var(--link);
  }

  .link:hover {
    color: var(--link-hover);
    text-decoration: underline;
  }

  .sandbox {
    color: inherit;
    font-weight: 600;
  }

  .sandbox:hover {
    text-decoration: underline;
  }

  .phase {
    flex: 1;
    min-width: 0;
    color: var(--text-secondary);
    overflow-wrap: anywhere;
  }

  .phase.error {
    color: var(--error-box-text);
  }

  .badge {
    padding: 1px 7px;
    border-radius: 9px;
    background: #b8e62a;
    color: #161a12;
    font-size: 11px;
    font-weight: 700;
  }

  .start {
    padding: 3px 10px;
    border: 1px solid var(--button-border);
    border-radius: 6px;
    background: var(--button-bg);
    color: var(--button-text);
    font: 500 12px -apple-system, BlinkMacSystemFont, system-ui, sans-serif;
  }

  .start:disabled {
    opacity: 0.5;
  }

  .failed {
    flex-basis: 100%;
  }
</style>
