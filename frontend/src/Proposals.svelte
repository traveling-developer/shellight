<script lang="ts" module>
  import type {
    DashboardProposal,
    DashboardSandbox,
  } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";

  // The state of approve and reject lives here, not in an instance, so it
  // outlasts the tab while another tab or view shows.

  // Per policy proposal ID (chunk IDs are unique on the gateway): busy while
  // an approve or reject runs, the text of the last failed one until the
  // next click on that row, and done after it succeeded, so the row leaves
  // the list before the next poll round confirms it.
  const busy = $state<Record<string, boolean>>({});
  const failed = $state<Record<string, string>>({});
  const done = $state<Record<string, boolean>>({});

  // pendingProposals are the pending policy proposals of sb without those
  // just decided here; every count of them in the dashboard uses this list.
  export function pendingProposals(sb: DashboardSandbox): DashboardProposal[] {
    return (sb.proposals ?? []).filter((p) => !done[p.id]);
  }

  // forgetProposals drops the state of proposals that are not in ids, the
  // IDs of the pending proposals of all sandboxes, so switching sandboxes
  // keeps the state; an undone proposal comes back under the same ID.
  export function forgetProposals(ids: Set<string>) {
    for (const state of [failed, done]) {
      for (const id of Object.keys(state)) {
        if (!ids.has(id)) delete state[id];
      }
    }
  }
</script>

<script lang="ts">
  import { Dashboard } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";

  // proposals are pendingProposals(sandbox); proposalErr is set if reading
  // the policy proposals failed.
  let {
    sandbox,
    proposals,
    proposalErr,
  }: { sandbox: DashboardSandbox; proposals: DashboardProposal[]; proposalErr: string } = $props();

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
</script>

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

<style>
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
