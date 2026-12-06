<script lang="ts" module>
  import type {
    DashboardDecided,
    DashboardProposal,
    DashboardSandbox,
  } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";

  import { decidedFacts, groupProposals, host, moveSelection, type Group, type Sort } from "./proposals";
  import { full, seen } from "./time";

  // The state of the tab lives here, not in an instance, so it outlasts
  // the tab while another tab or view shows.

  // The sort order, the same for every sandbox.
  const view = $state<{ sort: Sort }>({ sort: "hits" });

  // Per sandbox (sandboxKey): the proposal picked for the detail panel
  // (empty once it left the list without a decision here, no entry before
  // the list shows), the destinations whose groups start open (the first
  // two when the list first shows, so a new order does not open or close
  // groups), whether the destinations beyond the first five show, and the
  // proposal IDs of each group as last shown (no state: only read when the
  // list changes, to move the selection on). An empty list resets all but
  // allShown.
  const picked = $state<Record<string, string>>({});
  const openFirst = $state<Record<string, string[]>>({});
  const allShown = $state<Record<string, boolean>>({});
  const layouts: Record<string, string[][]> = {};

  // Per sandbox and destination (groupKey): open or closed, once the user
  // has toggled the group or the selection moved into it.
  const toggled = $state<Record<string, boolean>>({});

  // How many groups show before "+ N more destinations".
  const shownGroups = 5;

  // Per policy proposal ID (chunk IDs are unique on the gateway): busy while
  // an approve or reject runs, the text of the last failed one until the
  // next click on that row, and done after it succeeded, so the row leaves
  // the list before the next poll round confirms it.
  const busy = $state<Record<string, boolean>>({});
  const failed = $state<Record<string, string>>({});
  const done = $state<Record<string, boolean>>({});

  // Per sandbox (sandboxKey): whether the "Decided" section is open.
  const decidedOpen = $state<Record<string, boolean>>({});

  // Per decided proposal ID: busy while a revoke or an approve runs, the
  // text of the last failed one until the next click on that row, and after
  // a success the decision it replaced (decisionOf), so the row stays locked
  // until a poll round shows another decision.
  const redeciding = $state<Record<string, boolean>>({});
  const refused = $state<Record<string, string>>({});
  const replaced = $state<Record<string, string>>({});

  // Per proposal ID with state above: the sandbox (keyOf) it belongs to.
  const owners: Record<string, string> = {};

  const keyOf = (sb: DashboardSandbox) => JSON.stringify([sb.workspace, sb.name]);

  // pendingProposals are the pending policy proposals of sb without those
  // just decided here; every count of them in the dashboard uses this list.
  export function pendingProposals(sb: DashboardSandbox): DashboardProposal[] {
    return (sb.proposals ?? []).filter((p) => !done[p.id]);
  }

  // forgetProposals drops the state of proposals that are no longer
  // pending in any of sandboxes, all sandboxes of the gateway, so switching
  // sandboxes keeps the state; an undone proposal comes back under the same
  // ID. The same for decided proposals. A sandbox whose policy proposals
  // could not be read lists none, which says nothing about them: the state
  // of its proposals stays, that of the other sandboxes goes as usual.
  export function forgetProposals(sandboxes: DashboardSandbox[]) {
    const pending = new Set<string>();
    const decided = new Set<string>();
    const unread = new Set<string>();
    for (const sb of sandboxes) {
      if (sb.proposalErr) unread.add(keyOf(sb));
      for (const p of sb.proposals ?? []) pending.add(p.id);
      for (const d of sb.decided ?? []) decided.add(d.id);
    }
    const all = [failed, done, refused, replaced];
    for (const [records, known] of [
      [[failed, done], pending],
      [[refused, replaced], decided],
    ] as const) {
      for (const record of records) {
        for (const id of Object.keys(record)) {
          if (!known.has(id) && !unread.has(owners[id])) delete record[id];
        }
      }
    }
    for (const id of Object.keys(owners)) {
      if (!busy[id] && !redeciding[id] && all.every((record) => !(id in record))) delete owners[id];
    }
  }
</script>

<script lang="ts">
  import { Dashboard } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";

  // proposals are pendingProposals(sandbox).
  let { sandbox, proposals }: { sandbox: DashboardSandbox; proposals: DashboardProposal[] } = $props();

  // Set if reading the policy proposals of the sandbox failed.
  const proposalErr = $derived(sandbox.proposalErr);

  // The clock the time texts follow between poll rounds.
  let now = $state(Date.now());
  $effect(() => {
    const timer = setInterval(() => (now = Date.now()), 30_000);
    return () => clearInterval(timer);
  });

  const sandboxKey = $derived(keyOf(sandbox));
  const groupKey = (g: Group) => JSON.stringify([sandbox.workspace, sandbox.name, g.destination]);

  const groups = $derived(groupProposals(proposals, view.sort));

  // The selection stays on its proposal through poll rounds and sort
  // orders. When the user decides the proposal here, it moves to a
  // neighbour; when the proposal leaves the list otherwise (decided
  // elsewhere, superseded), nothing is selected until the user picks a row,
  // so Approve and Reject never change their proposal under the cursor.
  const layout = $derived(groups.map((g) => g.proposals.map((p) => p.id)));
  const selectedId = $derived.by(() => {
    const was = picked[sandboxKey];
    // A failed read says nothing about the list: the selection stays, and
    // with it the note typed for it.
    if (proposalErr) return was ?? "";
    if (was === undefined) return layout[0]?.[0] ?? "";
    if (was === "" || layout.some((ids) => ids.includes(was))) return was;
    if (!done[was] && !busy[was]) return "";
    return moveSelection(layouts[sandboxKey] ?? [], layout, was);
  });
  const selected = $derived(proposals.find((p) => p.id === selectedId));
  const holdsSelected = (g: Group) => g.proposals.some((p) => p.id === selectedId);

  // The group of the selected proposal shows even beyond the first five.
  const visible = $derived(
    allShown[sandboxKey] ? groups : groups.filter((g, i) => i < shownGroups || holdsSelected(g)),
  );
  const more = $derived(groups.filter((g) => !visible.includes(g)));

  const startOpen = $derived(openFirst[sandboxKey] ?? groups.slice(0, 2).map((g) => g.destination));
  const isOpen = (g: Group) => toggled[groupKey(g)] ?? startOpen.includes(g.destination);

  $effect(() => {
    if (proposalErr) return; // a failed read says nothing about the list
    const key = sandboxKey;
    if (layout.length === 0) {
      delete picked[key];
      delete openFirst[key];
      delete layouts[key];
      return;
    }
    const id = selectedId; // read before the layout it was derived from is replaced
    openFirst[key] ??= startOpen;
    // A selection that moved by itself opens its group.
    const group = groups.find(holdsSelected);
    if (group && id !== picked[key] && !isOpen(group)) toggled[groupKey(group)] = true;
    layouts[key] = layout;
    picked[key] = id;
  });

  const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`;

  // The decided policy proposals, the latest decision first.
  const decided = $derived(sandbox.decided ?? []);

  // decisionOf names the decision d shows: its state and its time, which the
  // gateway sets anew with every decision.
  const decisionOf = (d: DashboardDecided) => `${d.approved} ${d.decidedAt}`;

  // locked says that a revoke or an approve of d runs, or that it went
  // through and the poll round showing it is still to come.
  const locked = (d: DashboardDecided) => redeciding[d.id] || replaced[d.id] === decisionOf(d);

  // redecide revokes the approved proposal d or approves the rejected one;
  // the Go side asks for a poll round at once afterwards.
  async function redecide(d: DashboardDecided) {
    const { workspace, name } = sandbox;
    const action = d.approved ? "Revoke" : "Approve";
    owners[d.id] = sandboxKey;
    redeciding[d.id] = true;
    delete refused[d.id];
    try {
      const err = d.approved
        ? await Dashboard.RevokeProposal(workspace, name, d.id)
        : await Dashboard.ApproveProposal(workspace, name, d.id, d.reviewToken);
      if (err) refused[d.id] = err;
      else replaced[d.id] = decisionOf(d);
    } catch (err) {
      refused[d.id] = `${action} failed: ${err}. Try again.`;
    } finally {
      delete redeciding[d.id];
    }
  }

  // rowFacts is the line below a row's binary: "144 hits · last 15:30".
  function rowFacts(p: DashboardProposal): string {
    const parts: string[] = [];
    if (p.hits > 0) parts.push(plural(p.hits, "hit"));
    const last = seen(p.lastSeen, now);
    if (last) parts.push(`last ${last}`);
    return parts.join(" · ");
  }

  // The note to the agent that a reject of the selected proposal sends, from
  // the detail panel or from its row: a new selection clears it, also the one
  // that follows a reject; after a failed reject it stays.
  let note = $state("");
  $effect(() => {
    void selectedId;
    note = "";
  });

  // decide approves or rejects p, a reject with rejectNote; the Go side asks
  // for a poll round at once afterwards.
  async function decide(p: DashboardProposal, approve: boolean, rejectNote = "") {
    const { workspace, name } = sandbox;
    owners[p.id] = sandboxKey;
    busy[p.id] = true;
    delete failed[p.id];
    try {
      const err = approve
        ? await Dashboard.ApproveProposal(workspace, name, p.id, p.reviewToken)
        : await Dashboard.RejectProposal(workspace, name, p.id, rejectNote);
      if (err) failed[p.id] = err;
      else done[p.id] = true;
    } catch (err) {
      failed[p.id] = `${approve ? "Approve" : "Reject"} failed: ${err}. Try again.`;
    } finally {
      delete busy[p.id];
    }
  }
</script>

<!-- The note belongs to the selected proposal, so its row sends it too; any
     other row rejects without one. -->
{#snippet actions(p: DashboardProposal)}
  <!-- The gateway refuses to approve a proposal it cannot apply. -->
  {#if !p.applicationError}
    <button class="approve" disabled={busy[p.id]} onclick={() => decide(p, true)}>Approve</button>
  {/if}
  <button class="reject" disabled={busy[p.id]} onclick={() => decide(p, false, p.id === selectedId ? note : "")}
    >Reject</button
  >
{/snippet}

<!-- The decided proposals, below the pending ones; closed until the user
     opens it. -->
{#snippet decidedSection()}
  {@const open = decidedOpen[sandboxKey] ?? false}
  <div class="groups">
    <div class="group" class:open>
      <button class="group-head" aria-expanded={open} onclick={() => (decidedOpen[sandboxKey] = !open)}>
        <span class="chevron" aria-hidden="true">{open ? "▾" : "▸"}</span>
        <span class="decided-title">Decided</span>
        <span class="count">{decided.length}</span>
      </button>
      {#if open}
        <ul>
          {#each decided as d (d.id)}
            <li class:failed={refused[d.id]}>
              <span class="pick">
                <span class="destination">{d.destination || "no destination"}</span>
                <span class="binary">{d.binary || "unknown binary"}</span>
                <span class="facts">
                  <span class={d.approved ? "approved" : "rejected"} title={full(d.decidedAt)}
                    >{d.approved ? "approved" : "rejected"}</span
                  >{#each decidedFacts(d) as fact (fact)}{" · "}{fact}{/each}
                </span>
                {#if refused[d.id]}
                  <span class="failure">{refused[d.id]}</span>
                {/if}
              </span>
              <!-- The gateway refuses to approve a proposal it cannot apply. -->
              {#if d.approved || !d.blocked}
                <button class="reject" disabled={locked(d)} onclick={() => redecide(d)}
                  >{d.approved ? "Revoke" : "Approve"}</button
                >
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  </div>
{/snippet}

{#if proposalErr}
  <p class="error-box">{proposalErr}</p>
{:else if proposals.length === 0}
  <div class="list">
    <p class="none">No pending policy proposals.</p>
    {#if decided.length > 0}
      {@render decidedSection()}
    {/if}
  </div>
{:else}
  <div class="proposals">
    <div class="list">
      <div class="summary">
        <span class="pending">{proposals.length} pending</span>
        <span class="in">in {plural(groups.length, "destination")}</span>
        <div class="sort" role="radiogroup" aria-label="Sort">
          <label><input type="radio" name="proposal-sort" bind:group={view.sort} value="hits" />Most hits</label>
          <label><input type="radio" name="proposal-sort" bind:group={view.sort} value="newest" />Newest</label>
        </div>
      </div>

      <div class="groups">
        {#each visible as g (g.destination)}
          {@const open = isOpen(g)}
          <div class="group" class:open class:blocked={g.blocked}>
            <button class="group-head" aria-expanded={open} onclick={() => (toggled[groupKey(g)] = !open)}>
              <span class="chevron" aria-hidden="true">{open ? "▾" : "▸"}</span>
              <span class="destination">{g.destination || "no destination"}</span>
              {#each g.layers as l (l)}
                <span class="layer" class:l7={l.startsWith("L7")}>{l}</span>
              {/each}
              {#if g.blocked}
                <span class="blocked-label">application blocked</span>
              {/if}
              <span class="totals">
                {plural(g.proposals.length, "proposal")}{g.hits > 0 ? ` · ${plural(g.hits, "hit")}` : ""}
              </span>
            </button>
            {#if open}
              <ul>
                {#each g.proposals as p (p.id)}
                  {@const facts = rowFacts(p)}
                  <li class:selected={p.id === selectedId} class:failed={failed[p.id]}>
                    <button
                      class="pick"
                      aria-current={p.id === selectedId}
                      onclick={() => (picked[sandboxKey] = p.id)}
                    >
                      <span class="binary">{p.binary || "unknown binary"}</span>
                      <span class="facts">
                        {facts}{#if facts && p.reviewLabel}{" · "}{/if}{#if p.reviewLabel}<span
                            class="review"
                            class:app-blocked={p.applicationError}>{p.reviewLabel}</span
                          >{/if}
                      </span>
                      {#if failed[p.id]}
                        <span class="failure">{failed[p.id]}</span>
                      {/if}
                    </button>
                    {@render actions(p)}
                  </li>
                {/each}
              </ul>
            {/if}
          </div>
        {/each}
        {#if more.length > 0}
          <button class="more" onclick={() => (allShown[sandboxKey] = true)}>
            <span>+ {plural(more.length, "more destination")}</span>
            <span class="hosts">{more.map((g) => host(g.destination) || "no destination").join(", ")}</span>
          </button>
        {/if}
      </div>
      {#if decided.length > 0}
        {@render decidedSection()}
      {/if}
    </div>

    {#if selected}
      {@const first = seen(selected.firstSeen, now)}
      {@const last = seen(selected.lastSeen, now)}
      <aside class="detail" aria-label="Proposal">
        <div class="detail-head">
          <span class="kicker">Proposal</span>
          <span class="rule-name">{selected.ruleName || selected.id}</span>
          <span class="status-line">
            <span class="status">pending</span>
            {#if selected.applicationError}
              <span class="review app-blocked">{selected.reviewLabel}</span>
            {:else if selected.reviewDetail}
              <span>{selected.reviewDetail}</span>
            {/if}
          </span>
        </div>

        <dl>
          {#each selected.endpoints ?? [] as ep, i (i)}
            <dt>{i === 0 ? "Endpoint" : ""}</dt>
            <dd>
              <span class="mono">{ep.hostPort} · {ep.layer}</span>
              {#if ep.transportOnly}
                <span class="l7-rule">no HTTP method/path filter</span>
              {/if}
              {#if ep.path}
                <span class="l7-rule">path scope <span class="mono">{ep.path}</span></span>
              {/if}
              {#each ep.allow ?? [] as rule, n (n)}
                <span class="l7-rule">allow <span class="mono">{rule}</span></span>
              {/each}
              {#each ep.deny ?? [] as rule, n (n)}
                <span class="l7-rule">deny <span class="mono">{rule}</span></span>
              {/each}
            </dd>
          {/each}
          {#if selected.binary}
            <dt>Binary</dt>
            <dd class="mono">{selected.binary}</dd>
          {/if}
          {#if selected.hits > 0 || first || last}
            <dt>Denied</dt>
            <dd class="denied">
              {#if selected.hits > 0}<strong>{plural(selected.hits, "connection")}</strong>{/if}
              {#if first}<span title={full(selected.firstSeen)}>first {first}</span>{/if}
              {#if last}<span title={full(selected.lastSeen)}>last {last}</span>{/if}
            </dd>
          {/if}
          {#if selected.confidence > 0}
            <dt>Confidence</dt>
            <dd>{selected.confidence} %</dd>
          {/if}
        </dl>

        {#if selected.rationale}
          <div class="rationale">
            <span class="label">Rationale</span>
            <p>{selected.rationale}</p>
          </div>
        {/if}
        {#if selected.securityNotes}
          <p class="busy-box security">
            <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
              <path d="M8 1.8L14.6 13.6H1.4Z" fill="currentColor" />
            </svg>
            <span>{selected.securityNotes}</span>
          </p>
        {/if}
        {#if selected.applicationError}
          <p class="error-box">{selected.reviewDetail}</p>
        {/if}
        {#if failed[selected.id]}
          <p class="error-box">{failed[selected.id]}</p>
        {/if}
        <label class="note">
          <span class="label">Note to the agent (optional, sent with Reject)</span>
          <input
            type="text"
            maxlength="200"
            placeholder="e.g. use the read-only L7 rule instead"
            autocomplete="off"
            spellcheck="false"
            disabled={busy[selected.id]}
            bind:value={note}
          />
        </label>
        <div class="detail-actions">
          {@render actions(selected)}
        </div>
      </aside>
    {:else if selectedId === ""}
      <aside class="detail" aria-label="Proposal">
        <p class="none">The selected policy proposal is no longer pending. Pick another one from the list.</p>
      </aside>
    {/if}
  </div>
{/if}

<style>
  .none {
    margin: 0;
    color: var(--text-secondary);
  }

  /* The list, and beside it the detail panel; in a narrow window the panel
     wraps below the list. */
  .proposals {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: 16px 20px;
  }

  .list {
    flex: 999 1 440px;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .summary {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 10px;
  }

  .pending {
    font-weight: 600;
  }

  .in,
  .count,
  .totals,
  .hosts,
  .kicker,
  dt,
  .label {
    color: var(--text-secondary);
  }

  .sort {
    display: flex;
    margin-left: auto;
    border: 1px solid var(--button-border);
    border-radius: 7px;
    overflow: hidden;
    font-size: 12px;
  }

  .sort label {
    display: flex;
    align-items: center;
    gap: 5px;
    padding: 4px 10px;
  }

  .sort label + label {
    border-left: 1px solid var(--button-border);
  }

  .sort label:has(:checked) {
    background: var(--card-bg);
    font-weight: 600;
  }

  .sort input {
    margin: 0;
    accent-color: var(--ok);
  }

  .groups {
    border: 1px solid var(--separator);
    border-radius: 10px;
    overflow: hidden;
  }

  .group + .group,
  .more {
    border-top: 1px solid var(--separator);
  }

  .group-head,
  .more {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 12px;
    width: 100%;
    padding: 10px 14px;
    border: 0;
    background: none;
    color: var(--text);
    font: inherit;
    text-align: left;
  }

  .more:first-child {
    border-top: 0;
  }

  .group.open .group-head {
    background: var(--tile-bg);
  }

  .group.blocked .group-head {
    background: var(--error-box-bg);
  }

  .chevron {
    font-size: 12px;
    color: var(--text-subtitle);
  }

  .destination {
    font: 700 13px "SF Mono", ui-monospace, monospace;
    overflow-wrap: anywhere;
  }

  .layer {
    padding: 0 5px;
    border: 1px solid var(--button-border);
    border-radius: 4px;
    font-size: 11px;
    font-weight: 600;
    color: var(--text-subtitle);
  }

  .layer.l7 {
    border-color: var(--ok);
    color: var(--ok);
  }

  .blocked-label,
  .review.app-blocked {
    font-size: 12px;
    font-weight: 600;
    color: var(--error-box-text);
  }

  .totals {
    margin-left: auto;
  }

  .decided-title {
    font-weight: 600;
  }

  .approved,
  .rejected {
    font-weight: 600;
  }

  .approved {
    color: var(--ok);
  }

  .rejected {
    color: var(--error-box-text);
  }

  .more > :first-child {
    color: var(--text-subtitle);
  }

  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  li {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 12px;
    padding: 10px 14px 10px 23px;
    border-top: 1px solid var(--separator);
    border-left: 3px solid transparent;
  }

  /* The bar is chartreuse in both themes, like the tab line. */
  li.selected {
    border-left-color: #b8e62a;
    background: var(--row-selected-bg);
  }

  li.failed {
    background: var(--error-box-bg);
  }

  /* The row's text; a click selects the proposal for the detail panel. */
  .pick {
    flex: 1 1 240px;
    min-width: 0;
    display: flex;
    flex-direction: column;
    padding: 0;
    border: 0;
    background: none;
    color: var(--text);
    font: inherit;
    text-align: left;
    overflow-wrap: anywhere;
  }

  .binary,
  .mono {
    font: 12px "SF Mono", ui-monospace, monospace;
  }

  li.selected .binary {
    font-weight: 600;
  }

  .facts {
    font-size: 12px;
    color: var(--text-secondary);
  }

  li.selected .facts {
    color: var(--text-subtitle);
  }

  .review {
    font-weight: 600;
    color: var(--busy-box-text);
  }

  .failure {
    margin-top: 2px;
    font-size: 12px;
    color: var(--error-box-text);
  }

  .approve,
  .reject {
    padding: 5px 12px;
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

  /* The texts of the panel can be selected and copied. */
  .detail {
    flex: 1 1 320px;
    min-width: 0;
    box-sizing: border-box;
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding: 18px 22px 22px;
    border: 1px solid var(--separator);
    border-radius: 10px;
    background: var(--tile-bg);
    overflow-wrap: anywhere;
    user-select: text;
    -webkit-user-select: text;
  }

  .detail-head {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .kicker,
  .label {
    font-size: 11px;
  }

  .label {
    font-weight: 600;
  }

  .rule-name {
    font: 700 14px "SF Mono", ui-monospace, monospace;
  }

  .status-line {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 6px;
    font-size: 12px;
    color: var(--text-subtitle);
  }

  .status {
    padding: 1px 7px;
    border-radius: 4px;
    background: var(--busy-box-bg);
    color: var(--busy-box-text);
    font-weight: 600;
  }

  dl {
    display: grid;
    grid-template-columns: 92px minmax(0, 1fr);
    gap: 7px 10px;
    margin: 0;
    font-size: 12px;
  }

  dd {
    margin: 0;
  }

  dd:has(.l7-rule) {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .l7-rule {
    color: var(--text-subtitle);
  }

  .denied {
    display: flex;
    flex-wrap: wrap;
    gap: 0 6px;
  }

  .denied > * + *::before {
    content: "· ";
  }

  .rationale {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .rationale p {
    margin: 0;
    line-height: 1.5;
    white-space: pre-line;
  }

  .security {
    display: flex;
    gap: 8px;
    padding: 10px 12px;
    border-radius: 8px;
    line-height: 1.45;
  }

  .security svg {
    flex: 0 0 auto;
    margin-top: 1px;
    color: var(--busy);
  }

  .note {
    display: flex;
    flex-direction: column;
    gap: 5px;
  }

  .note input {
    box-sizing: border-box;
    width: 100%;
    padding: 7px 8px;
    border: 1px solid var(--button-border);
    border-radius: 6px;
    background: var(--button-bg);
    color: var(--button-text);
    font: 13px -apple-system, BlinkMacSystemFont, system-ui, sans-serif;
  }

  .note input:disabled {
    opacity: 0.5;
  }

  .detail-actions {
    display: flex;
    gap: 8px;
  }

  .detail-actions :global(button) {
    flex: 1;
    padding: 8px 12px;
  }
</style>
