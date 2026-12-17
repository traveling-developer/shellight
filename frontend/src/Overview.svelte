<script lang="ts" module>
  // forwardKey identifies the port forward of port to the sandbox
  // workspace/name; JSON keeps names with any characters apart.
  export function forwardKey(workspace: string, name: string, port: number): string {
    return JSON.stringify([workspace, name, port]);
  }

  // Per port forward (forwardKey), here and not in an instance, so it
  // outlasts the tab: busy while "Stop" runs, the text of the last failed
  // one until the next click on that row, and the last poll round started
  // before a successful one returned. The row leaves the list until a later
  // round shows whether the forward still runs: the CLI also reports
  // success when it found no forward to stop. Go passes on the round it
  // asks for after a stop even if nothing changed, so such a round always
  // comes.
  const stopBusy = $state<Record<string, boolean>>({});
  const stopFailed = $state<Record<string, string>>({});
  const stopDone = $state<Record<string, number>>({});
</script>

<script lang="ts">
  import { Browser } from "@wailsio/runtime";
  import {
    Dashboard,
    type DashboardProposal,
    type DashboardProvider,
    type DashboardSandbox,
  } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";
  import { destination } from "./proposals";
  import { ago, created, providerStatus } from "./time";

  // proposals are the pending policy proposals shown (pendingProposals).
  // workspaceProviders are the providers of the sandbox's workspace.
  // forwardErr, serviceErr and providerErr are set if reading those
  // failed. forwardKeys holds the keys (forwardKey) of the running
  // port forwards of all sandboxes; round is the number of the poll round
  // shown. ruleCount is the number of network rules of its policy,
  // undefined if not known. onReview opens the Proposals tab, onWorkspace the workspace view.
  let {
    sandbox,
    proposals,
    workspaceProviders,
    forwardErr,
    serviceErr,
    providerErr,
    forwardKeys,
    round,
    ruleCount,
    onReview,
    onWorkspace,
  }: {
    sandbox: DashboardSandbox;
    proposals: DashboardProposal[];
    workspaceProviders: DashboardProvider[];
    forwardErr: string;
    serviceErr: string;
    providerErr: string;
    forwardKeys: Set<string>;
    round: number;
    ruleCount: number | undefined;
    onReview: () => void;
    onWorkspace: () => void;
  } = $props();

  // The clock the time texts follow between poll rounds.
  let now = $state(Date.now());
  $effect(() => {
    const timer = setInterval(() => (now = Date.now()), 30_000);
    return () => clearInterval(timer);
  });

  // The line below the card's title: destinations (host:port of each
  // proposal's first endpoint, as openshell term groups them), how many
  // the gateway cannot apply, and the age of the newest.
  const summary = $derived.by(() => {
    const parts: string[] = [];
    const destinations = new Set(proposals.map(destination).filter(Boolean)).size;
    if (destinations > 0) parts.push(`${destinations} destination${destinations === 1 ? "" : "s"}`);
    const blocked = proposals.filter((p) => p.applicationError).length;
    if (blocked > 0) parts.push(`${blocked} can't be applied right now`);
    // RFC 3339 in UTC sorts by time.
    const newest = proposals.map((p) => p.created).filter(Boolean).sort().at(-1);
    if (newest) parts.push(`newest ${ago(newest, now)}`);
    return parts.join(" · ");
  });

  // The sandbox's providers, each with the workspace's provider of that
  // name, if the workspace lists one.
  const providers = $derived(
    (sandbox.providers ?? []).map((name) => ({ name, provider: workspaceProviders.find((p) => p.name === name) })),
  );

  const services = $derived(sandbox.services ?? []);

  const forwards = $derived(
    (sandbox.forwards ?? []).filter((f) => !(forwardKey(sandbox.workspace, sandbox.name, f.port) in stopDone)),
  );

  // Forget stops a later poll round has answered, and failures of
  // forwards that have left the list, also of other sandboxes, so a
  // forward started again on the same port shows up. A round that could
  // not list the forwards says nothing about them and keeps the failures.
  $effect(() => {
    for (const [k, before] of Object.entries(stopDone)) {
      if (round > before) delete stopDone[k];
    }
    for (const k of Object.keys(stopFailed)) {
      if (!forwardErr && !forwardKeys.has(k)) delete stopFailed[k];
    }
  });

  // stopForward stops the forward of port; the Go side asks for a poll
  // round at once afterwards.
  async function stopForward(port: number) {
    const { workspace, name } = sandbox;
    const k = forwardKey(workspace, name, port);
    stopBusy[k] = true;
    delete stopFailed[k];
    try {
      const res = await Dashboard.StopForward(workspace, name, port);
      if (res.error) stopFailed[k] = res.error;
      else stopDone[k] = res.round;
    } catch (err) {
      stopFailed[k] = `Stop failed: ${err}. Try again.`;
    } finally {
      delete stopBusy[k];
    }
  }

  function open(url: string) {
    Browser.OpenURL(url).catch((err) => console.error(`open ${url}:`, err));
  }
</script>

<dl class="tiles">
  <div>
    <dt>Image</dt>
    <dd class="mono">{sandbox.image || "-"}</dd>
  </div>
  <div>
    <dt>Created</dt>
    <dd>{created(sandbox.created, now)}</dd>
  </div>
  <div>
    <dt>Policy</dt>
    <dd>
      v{sandbox.policyVersion}{#if ruleCount !== undefined}
        · {ruleCount} network {ruleCount === 1 ? "rule" : "rules"}{/if}
    </dd>
  </div>
</dl>

{#if proposals.length > 0}
  <button class="card" onclick={onReview}>
    <span class="card-text">
      <span class="card-title">
        {proposals.length} policy {proposals.length === 1 ? "proposal" : "proposals"} waiting
      </span>
      {#if summary}
        <span class="card-summary">{summary}</span>
      {/if}
    </span>
    <span class="review">Review proposals</span>
  </button>
{/if}

<div class="columns">
  <section>
    <h2>
      Providers
      {#if !providerErr && providers.length === 0}
        <span class="count">none</span>
      {/if}
      <button class="to-workspace" onclick={onWorkspace}>In workspace {sandbox.workspace} ›</button>
    </h2>
    {#if providerErr}
      <p class="error-box">{providerErr}</p>
    {:else if providers.length > 0}
      <ul class="framed">
        {#each providers as { name, provider }}
          {@const st = provider ? providerStatus(provider.expiresAt, now) : null}
          <li class:soon={st?.level === "soon"}>
            <div class="provider">
              <span class="provider-name">{name}</span>
              {#if provider?.profile}
                <span class="provider-profile">{provider.profile}</span>
              {/if}
            </div>
            {#if st}
              <span class="status {st.level || 'ready'}" title={st.title || undefined}>
                {#if !st.level}
                  <svg width="9" height="9" viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="7" /></svg>
                {/if}
                {st.text}
              </span>
            {:else}
              <span class="status missing">Not found</span>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </section>

  <div class="column">
    <section>
      <h2>
        Port forwards
        {#if !forwardErr && forwards.length === 0}
          <span class="count">none</span>
        {/if}
      </h2>
      {#if forwardErr}
        <p class="error-box">{forwardErr}</p>
      {:else if forwards.length > 0}
        <ul class="framed">
          {#each forwards as f (f.url)}
            {@const k = forwardKey(sandbox.workspace, sandbox.name, f.port)}
            <li class:failed={stopFailed[k]}>
              <button class="link" onclick={() => open(f.url)}>{f.hostPort} ↗</button>
              <button class="stop" disabled={stopBusy[k]} onclick={() => stopForward(f.port)}>Stop</button>
              {#if stopFailed[k]}
                <span class="row-error">{stopFailed[k]}</span>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
    </section>

    <section>
      <h2>
        Services
        {#if !serviceErr && services.length === 0}
          <span class="count">none</span>
        {/if}
      </h2>
      {#if serviceErr}
        <p class="error-box">{serviceErr}</p>
      {:else if services.length > 0}
        <ul class="framed">
          {#each services as svc (svc.name)}
            <li>
              <span class="service">{svc.name}</span>
              {#if svc.url}
                <button class="link url" onclick={() => open(svc.url)}>{svc.url} ↗</button>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
    </section>
  </div>
</div>

<style>
  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
    gap: 1px;
    margin: 0;
    background: var(--separator);
    border: 1px solid var(--separator);
    border-radius: 10px;
    overflow: hidden;
  }

  .tiles div {
    padding: 10px 14px;
    background: var(--tile-bg);
  }

  dt {
    font-size: 11px;
    color: var(--text-secondary);
  }

  dd {
    margin: 0;
    font-weight: 500;
  }

  dd.mono {
    font: 500 12px "SF Mono", ui-monospace, monospace;
    overflow-wrap: anywhere;
    user-select: text;
    -webkit-user-select: text;
  }

  /* Pending policy proposals; the whole card opens the Proposals tab. */
  .card {
    display: flex;
    flex-wrap: wrap;
    gap: 12px 20px;
    align-items: center;
    padding: 14px 16px;
    border: 1px solid var(--card-border);
    border-radius: 10px;
    background: var(--card-bg);
    color: var(--text);
    font: inherit;
    text-align: left;
  }

  .card-text {
    flex: 1 1 260px;
    display: flex;
    flex-direction: column;
  }

  .card-title {
    font-size: 15px;
    font-weight: 700;
  }

  .card-summary {
    color: var(--text-subtitle);
  }

  /* Chartreuse in both themes, like "Approve". */
  .review {
    padding: 7px 14px;
    border-radius: 6px;
    background: #b8e62a;
    color: #161a12;
    font-weight: 600;
  }

  .columns {
    display: flex;
    flex-wrap: wrap;
    gap: 20px;
  }

  .columns > * {
    flex: 1 1 300px;
    min-width: 0;
  }

  .column {
    display: flex;
    flex-direction: column;
    gap: 20px;
  }

  .to-workspace {
    margin-left: auto;
    padding: 0;
    border: 0;
    background: none;
    font: 12px -apple-system, BlinkMacSystemFont, system-ui, sans-serif;
    color: var(--link);
    text-decoration: underline;
    cursor: pointer;
  }

  .to-workspace:hover {
    color: var(--link-hover);
  }

  .framed li.soon {
    background: var(--busy-box-bg);
  }

  .framed li.failed {
    background: var(--error-box-bg);
  }

  .provider {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    overflow-wrap: anywhere;
  }

  .provider-name,
  .service {
    font-weight: 600;
  }

  .provider-profile {
    font-size: 12px;
    color: var(--text-secondary);
  }

  .status {
    display: inline-flex;
    gap: 6px;
    align-items: center;
    font-weight: 600;
  }

  .status.ready {
    color: var(--ok);
    fill: var(--ok);
  }

  .status.soon {
    color: var(--busy);
  }

  .status.expired {
    color: var(--error);
  }

  .status.missing {
    color: var(--text-secondary);
    font-weight: 400;
  }

  .link {
    flex: 1 1 140px;
    padding: 0;
    border: 0;
    background: none;
    text-align: left;
    font: 600 13px "SF Mono", ui-monospace, monospace;
    color: var(--link);
    text-decoration: underline;
    cursor: pointer;
  }

  .link:hover {
    color: var(--link-hover);
  }

  .link.url {
    flex: 0 1 auto;
    margin-left: auto;
    font-weight: 400;
    font-size: 12px;
    overflow-wrap: anywhere;
  }

  .stop {
    padding: 5px 12px;
    border: 1px solid var(--button-border);
    border-radius: 6px;
    background: var(--button-bg);
    color: var(--button-text);
    font: 500 13px -apple-system, BlinkMacSystemFont, system-ui, sans-serif;
  }

  .stop:disabled {
    opacity: 0.5;
  }

  /* A failed stop below the forward, across the whole row. */
  .row-error {
    flex: 1 0 100%;
    font-size: 12px;
    color: var(--error-box-text);
    overflow-wrap: anywhere;
    user-select: text;
    -webkit-user-select: text;
  }
</style>
