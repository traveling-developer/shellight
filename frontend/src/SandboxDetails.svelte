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
  // proposals of all sandboxes.
  let {
    sandbox,
    forwardErr,
    proposalErr,
    serviceErr,
    proposalIds,
  }: {
    sandbox: DashboardSandbox;
    forwardErr: string;
    proposalErr: string;
    serviceErr: string;
    proposalIds: Set<string>;
  } = $props();

  const forwards = $derived(sandbox.forwards ?? []);
  const services = $derived(sandbox.services ?? []);

  // Per policy proposal ID (chunk IDs are unique on the gateway): busy while
  // an approve or reject runs, the text of the last failed one until the
  // next click on that row, and done after it succeeded, so the row leaves
  // the list before the next poll round confirms it.
  let busy = $state<Record<string, boolean>>({});
  let failed = $state<Record<string, string>>({});
  let done = $state<Record<string, boolean>>({});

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

  function open(url: string) {
    Browser.OpenURL(url).catch((err) => console.error(`open ${url}:`, err));
  }
</script>

<header>
  <h1>{sandbox.name}</h1>
  <p class="subtitle">
    <StatusShape state={sandbox.state} />
    {sandbox.phase} · workspace {sandbox.workspace}
  </p>
</header>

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
        <li>
          <button class="link" onclick={() => open(f.url)}>{f.hostPort} ↗</button>
          <span class="target">→ sandbox :{f.port}</span>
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
  .reject {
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

  .reject {
    border: 1px solid var(--button-border);
    background: var(--button-bg);
    color: var(--button-text);
    font-weight: 500;
  }

  .approve:disabled,
  .reject:disabled {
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

  .app-error {
    color: var(--error-box-text);
  }
</style>
