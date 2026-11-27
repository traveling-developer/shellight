<script lang="ts" module>
  // forwardKey identifies the port forward of port to the sandbox
  // workspace/name; JSON keeps names with any characters apart.
  export function forwardKey(workspace: string, name: string, port: number): string {
    return JSON.stringify([workspace, name, port]);
  }

  // The state of actions lives here, not in an instance, so it outlasts
  // the details while another view shows; all keys name their sandbox.

  // Per policy proposal ID (chunk IDs are unique on the gateway): busy while
  // an approve or reject runs, the text of the last failed one until the
  // next click on that row, and done after it succeeded, so the row leaves
  // the list before the next poll round confirms it.
  const busy = $state<Record<string, boolean>>({});
  const failed = $state<Record<string, string>>({});
  const done = $state<Record<string, boolean>>({});

  // Per sandbox (workspace/name): busy while "Open shell" runs, and the
  // text of the last failed one until the next click.
  const shellBusy = $state<Record<string, boolean>>({});
  const shellFailed = $state<Record<string, string>>({});

  // Per port forward (forwardKey): busy while "Stop" runs, the text of
  // the last failed one until the next click on that row, and the last
  // poll round started before a successful one returned. The row leaves
  // the list until a later round shows whether the forward still runs:
  // the CLI also reports success when it found no forward to stop. Go
  // passes on the round it asks for after a stop even if nothing changed,
  // so such a round always comes.
  const stopBusy = $state<Record<string, boolean>>({});
  const stopFailed = $state<Record<string, string>>({});
  const stopDone = $state<Record<string, number>>({});
</script>

<script lang="ts">
  import { Browser } from "@wailsio/runtime";
  import {
    Dashboard,
    type DashboardProposal,
    type DashboardSandbox,
  } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";
  import StatusShape from "./StatusShape.svelte";

  // forwardErr is set if listing the port forwards failed, proposalErr if
  // reading the policy proposals failed, serviceErr if reading the
  // services failed. proposalIds holds the IDs of the pending policy
  // proposals of all sandboxes, forwardKeys the keys (forwardKey) of the
  // running port forwards of all sandboxes. round is the number of the
  // poll round shown.
  let {
    sandbox,
    forwardErr,
    proposalErr,
    serviceErr,
    proposalIds,
    forwardKeys,
    round,
  }: {
    sandbox: DashboardSandbox;
    forwardErr: string;
    proposalErr: string;
    serviceErr: string;
    proposalIds: Set<string>;
    forwardKeys: Set<string>;
    round: number;
  } = $props();

  const services = $derived(sandbox.services ?? []);

  const proposals = $derived((sandbox.proposals ?? []).filter((p) => !done[p.id]));

  // Forget proposals that have left the list, also of other sandboxes, so
  // switching sandboxes keeps the state; an undone proposal comes back
  // under the same ID.
  $effect(() => {
    for (const state of [failed, done]) {
      for (const id of Object.keys(state)) {
        if (!proposalIds.has(id)) delete state[id];
      }
    }
  });

  // decide approves or rejects p; the Go side asks for a poll round at once
  // afterwards.
  async function decide(p: DashboardProposal, approve: boolean) {
    const { workspace, name } = sandbox;
    busy[p.id] = true;
    delete failed[p.id];
    try {
      const err = approve
        ? await Dashboard.ApproveProposal(workspace, name, p.id, p.reviewToken)
        : await Dashboard.RejectProposal(workspace, name, p.id);
      if (err) failed[p.id] = err;
      else done[p.id] = true;
    } catch (err) {
      failed[p.id] = `${approve ? "Approve" : "Reject"} failed: ${err}. Try again.`;
    } finally {
      delete busy[p.id];
    }
  }

  // shellProblem says why "Open shell" is unavailable (no Ghostty 1.3 or
  // later), else it is empty. Asked when the dashboard loads and whenever
  // it gets the focus, e.g. after Ghostty was installed.
  let shellProblem = $state("");
  $effect(() => {
    const check = () => {
      Dashboard.ShellProblem()
        .then((p) => (shellProblem = p))
        .catch((err) => console.error("ShellProblem:", err));
    };
    check();
    window.addEventListener("focus", check);
    return () => window.removeEventListener("focus", check);
  });

  const key = $derived(`${sandbox.workspace}/${sandbox.name}`);

  async function openShell() {
    const { workspace, name } = sandbox;
    const k = key;
    shellBusy[k] = true;
    delete shellFailed[k];
    try {
      const err = await Dashboard.OpenShell(workspace, name);
      if (err) shellFailed[k] = err;
    } catch (err) {
      shellFailed[k] = `Open shell failed: ${err}.`;
    } finally {
      delete shellBusy[k];
    }
  }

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

  const ready = $derived(sandbox.phase === "Ready");

  function open(url: string) {
    Browser.OpenURL(url).catch((err) => console.error(`open ${url}:`, err));
  }
</script>

<header>
  <div class="title">
    <h1>{sandbox.name}</h1>
    <p class="subtitle">
      <StatusShape state={sandbox.state} />
      {sandbox.phase} · workspace {sandbox.workspace}
    </p>
  </div>
  <div class="actions">
    <!-- A disabled button shows no tooltip, so its wrapper carries it. -->
    <span title={ready ? undefined : "The sandbox is not Ready."}>
      <button class="shell" disabled={!ready || !!shellProblem || shellBusy[key]} onclick={openShell}>
        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true">
          <path d="M5 8l4 4-4 4M12 17h7"></path>
        </svg>
        Open shell
      </button>
    </span>
    {#if shellProblem}
      <span class="hint">{shellProblem}</span>
    {/if}
  </div>
</header>

{#if shellFailed[key]}
  <p class="error-box">{shellFailed[key]}</p>
{/if}

{#if sandbox.reason}
  <!-- Why it failed (error), or what holds it up (busy). -->
  <p class={sandbox.state === "error" ? "error-box" : "note-box"}>{sandbox.reason}</p>
{/if}

<dl class="tiles">
  <div>
    <dt>Created</dt>
    <dd>{sandbox.created}</dd>
  </div>
  <div>
    <dt>Policy version</dt>
    <dd>v{sandbox.policyVersion}</dd>
  </div>
  <div>
    <dt>Services</dt>
    <dd>
      {#if serviceErr}
        unavailable
      {:else if services.length === 0}
        none
      {:else}
        {#each services as svc, i (svc.name)}
          {#if i > 0},{" "}{/if}
          {#if svc.url}
            <button class="service" title={svc.url} onclick={() => open(svc.url)}>{svc.name}</button>
          {:else}
            {svc.name}
          {/if}
        {/each}
      {/if}
    </dd>
  </div>
  <div>
    <dt>Providers</dt>
    <dd>{sandbox.providers?.length ? sandbox.providers.join(", ") : "none"}</dd>
  </div>
</dl>

{#if serviceErr}
  <p class="error-box">{serviceErr}</p>
{/if}

<section>
  <h2>
    Policy proposals
    {#if !proposalErr}
      <span class="count">{proposals.length > 0 ? `${proposals.length} pending` : "none pending"}</span>
    {/if}
  </h2>
  {#if proposalErr}
    <p class="error-box">{proposalErr}</p>
  {:else if proposals.length > 0}
    <ul class="framed">
      {#each proposals as p (p.id)}
        <li class:failed={failed[p.id]}>
          <div class="rule">
            {#each p.endpoints ?? [] as ep (ep)}
              <span class="endpoint">{ep}</span>
            {/each}
            {#if p.binary}
              <span class="binary">{p.binary}</span>
            {/if}
            {#if p.securityNotes}
              <span class="notes">⚠ {p.securityNotes}</span>
            {/if}
            {#if p.applicationError}
              <span class="app-error">Cannot be applied: {p.applicationError}</span>
            {/if}
            {#if failed[p.id]}
              <span class="app-error">{failed[p.id]}</span>
            {/if}
          </div>
          <!-- The gateway refuses to approve a proposal it cannot apply. -->
          {#if !p.applicationError}
            <button class="approve" disabled={busy[p.id]} onclick={() => decide(p, true)}>Approve</button>
          {/if}
          <button class="reject" disabled={busy[p.id]} onclick={() => decide(p, false)}>Reject</button>
        </li>
      {/each}
    </ul>
  {/if}
</section>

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
          <span class="target">→ sandbox :{f.port}</span>
          <button class="stop" disabled={stopBusy[k]} onclick={() => stopForward(f.port)}>Stop</button>
          {#if stopFailed[k]}
            <span class="app-error row-error">{stopFailed[k]}</span>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  header {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: 8px 16px;
  }

  .title {
    flex: 1 1 200px;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .actions {
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: 4px;
    margin-left: auto;
  }

  .shell {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 6px 12px;
    border: 1px solid var(--button-border);
    border-radius: 6px;
    background: var(--button-bg);
    color: var(--button-text);
    font: 500 13px -apple-system, BlinkMacSystemFont, system-ui, sans-serif;
  }

  .shell:disabled {
    opacity: 0.5;
  }

  .hint {
    max-width: 240px;
    font-size: 11px;
    text-align: right;
    color: var(--text-secondary);
  }

  h1 {
    margin: 0;
    font-size: 22px;
    font-weight: 700;
    overflow-wrap: anywhere;
  }

  .subtitle {
    display: flex;
    align-items: center;
    gap: 6px;
    margin: 0;
    color: var(--text-subtitle);
  }

  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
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
    gap: 10px;
    align-items: center;
    padding: 10px 14px;
  }

  .framed li + li {
    border-top: 1px solid var(--separator);
  }

  .link {
    flex: 1 1 200px;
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

  /* A service name in its tile: a link in the tile's text style. */
  .service {
    padding: 0;
    border: 0;
    background: none;
    font: inherit;
    color: var(--link);
    text-decoration: underline;
    cursor: pointer;
  }

  .service:hover {
    color: var(--link-hover);
  }

  .target {
    color: var(--text-secondary);
  }

  .framed li.failed {
    background: var(--error-box-bg);
  }

  /* One line each; endpoint, binary and the notes can be copied. */
  .rule {
    flex: 1 1 260px;
    min-width: 0;
    display: flex;
    flex-direction: column;
    overflow-wrap: anywhere;
    user-select: text;
    -webkit-user-select: text;
  }

  .approve,
  .reject,
  .stop {
    padding: 6px 14px;
    border-radius: 6px;
    font: 600 13px -apple-system, BlinkMacSystemFont, system-ui, sans-serif;
  }

  /* Chartreuse in both themes, like the sidebar badge. */
  .approve {
    border: 0;
    background: #b8e62a;
    color: #161a12;
  }

  .reject,
  .stop {
    border: 1px solid var(--button-border);
    background: var(--button-bg);
    color: var(--button-text);
    font-weight: 500;
  }

  .approve:disabled,
  .reject:disabled,
  .stop:disabled {
    opacity: 0.5;
  }

  .endpoint {
    font: 600 13px "SF Mono", ui-monospace, monospace;
  }

  .binary {
    font: 12px "SF Mono", ui-monospace, monospace;
    color: var(--text-secondary);
  }

  .notes,
  .app-error {
    margin-top: 2px;
    font-size: 12px;
  }

  .notes {
    color: var(--warning);
  }

  /* A failed stop below the forward, across the whole row. */
  .row-error {
    flex: 1 0 100%;
    margin-top: 0;
    overflow-wrap: anywhere;
    user-select: text;
    -webkit-user-select: text;
  }

  .app-error {
    color: var(--error-box-text);
  }
</style>
