<script lang="ts">
  import { Events } from "@wailsio/runtime";
  import {
    DashboardSelect as selectEvent,
    DashboardStatus as statusEvent,
  } from "../bindings/events/index.js";
  import {
    Dashboard,
    type DashboardSandbox,
    type DashboardStatus,
    type Selection,
  } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";
  import GatewayDetails from "./GatewayDetails.svelte";
  import { lifecycleGateway, settleLifecycle } from "./lifecycle.svelte";
  import { forwardKey } from "./Overview.svelte";
  import { forgetProposals, pendingProposals } from "./Proposals.svelte";
  import SandboxDetails, { isTab, type Tab } from "./SandboxDetails.svelte";
  import StatusShape from "./StatusShape.svelte";
  import WorkspaceDetails from "./WorkspaceDetails.svelte";

  // A sandbox: its workspace and name.
  type SandboxKey = Pick<Selection, "workspace" | "name">;

  // null until the first answer from Go.
  let status = $state<DashboardStatus | null>(null);
  // The last status without a problem, as long as its gateway is active. The
  // details are built from it, so they outlast a problem of the gateway,
  // hidden, with e.g. the lines and filters of the Logs tab.
  let good = $state<DashboardStatus | null>(null);
  let selected = $state<SandboxKey | null>(null);
  // The workspace whose view shows instead of a sandbox, or null.
  let selectedWorkspace = $state<string | null>(null);
  // Whether the gateway view shows instead of a sandbox or a workspace. It
  // stays on a gateway switch and then shows the new gateway.
  let gatewaySelected = $state(false);
  // The tab of the selected sandbox. It is not remembered: every selection
  // opens Overview, unless it names a tab (a clicked notification).
  let tab = $state<Tab>("overview");
  // The first sandbox is selected once, when the first sandboxes arrive,
  // unless the menu or a notification asked for a sandbox.
  let autoSelected = false;

  const sandboxes = $derived((good?.workspaces ?? []).flatMap((ws) => ws.sandboxes ?? []));
  const selectedSandbox = $derived(sandboxes.find((sb) => isSelected(sb)) ?? null);
  // The providers of the selected sandbox's workspace.
  const workspaceProviders = $derived(
    (good?.workspaces ?? []).find((ws) => ws.name === selectedSandbox?.workspace)?.providers ?? [],
  );
  // The sidebar head's line below the gateway name; empty while the gateway
  // has a problem. It wraps after a "·", never before one.
  const gatewayLine = $derived.by(() => {
    if (!status || status.problem) return "";
    const gw = status.gateway;
    return [gw.health, gw.version && `v${gw.version}`, gw.type, gw.authMode].filter(Boolean).join("\u00a0· ");
  });
  const shownWorkspace = $derived(
    selectedWorkspace === null ? null : ((status?.workspaces ?? []).find((ws) => ws.name === selectedWorkspace) ?? null),
  );
  // The keys of all running port forwards, of every sandbox.
  const forwardKeys = $derived(
    new Set(sandboxes.flatMap((sb) => (sb.forwards ?? []).map((f) => forwardKey(sb.workspace, sb.name, f.port)))),
  );

  // Here and not in a view: the actions are started from several, and the
  // counts of policy proposals show in all of them.
  $effect(() => settleLifecycle(sandboxes, good?.round ?? 0));
  $effect(() => forgetProposals(sandboxes));

  function isSelected(sb: DashboardSandbox): boolean {
    return sb.workspace === selected?.workspace && sb.name === selected?.name;
  }

  function select(sb: DashboardSandbox) {
    tab = "overview";
    gatewaySelected = false;
    selectedWorkspace = null;
    selected = { workspace: sb.workspace, name: sb.name };
  }

  function selectWorkspace(name: string) {
    autoSelected = true;
    tab = "overview";
    gatewaySelected = false;
    selected = null;
    selectedWorkspace = name;
  }

  function selectGateway() {
    autoSelected = true;
    tab = "overview";
    selected = null;
    selectedWorkspace = null;
    gatewaySelected = true;
  }

  // The gateway of the last status that named one, as name and endpoint;
  // the selection belongs to it. A sandbox clicked in the menu belongs to
  // it too: Go sends the status of a round before the menu shows it.
  let shownGateway: string | null = null;

  // apply shows s. The selection is kept while its sandbox is missing, so a
  // sandbox that is gone shows no details, and one that comes back (e.g.
  // after a gateway outage) is selected again. A switch to another gateway
  // (name or endpoint, as in Poll) selects as at the start; the lifecycle
  // actions and failures follow the gateway shown.
  function apply(s: DashboardStatus) {
    status = s;
    // The name is empty while the config cannot be read: that is no switch.
    const gw = s.gateway.name ? `${s.gateway.name} ${s.endpoint}` : null;
    if (gw !== null && shownGateway !== null && gw !== shownGateway) {
      good = null;
      // The gateway view stays: it always shows the active gateway.
      autoSelected = gatewaySelected;
      tab = "overview";
      selected = null;
      selectedWorkspace = null;
    }
    if (gw !== null) {
      shownGateway = gw;
      lifecycleGateway(gw);
    }
    if (!s.problem) good = s;
    if (!autoSelected && sandboxes.length > 0) {
      autoSelected = true;
      select(sandboxes[0]);
    }
  }

  // Follow the poll rounds first, then ask for the current status, so no
  // update in between is lost; a pushed status is newer than the answer.
  let pushed = false;
  Events.On(statusEvent, (ev) => {
    pushed = true;
    apply(ev.data);
  });
  Dashboard.Status().then((s) => {
    if (!pushed) apply(s);
  });

  // A sandbox clicked in the menu or a notification, on the tab it names;
  // Overview for a tab this build does not know. The same order as for the
  // status.
  function selectKey(sel: Selection) {
    autoSelected = true;
    tab = isTab(sel.tab) ? sel.tab : "overview";
    gatewaySelected = false;
    selectedWorkspace = null;
    selected = { workspace: sel.workspace, name: sel.name };
  }
  let selectPushed = false;
  Events.On(selectEvent, (ev) => {
    selectPushed = true;
    selectKey(ev.data);
  });
  Dashboard.Selection().then((sel) => {
    if (sel && !selectPushed) selectKey(sel);
  });
</script>

<div class="layout">
  <aside class="sidebar">
    <!-- Room for the traffic lights; the window is dragged by it. -->
    <div class="titlebar"></div>
    <!-- The active gateway: its name, or "-" while it is not known; the
         dot takes the colour of its health. A click opens the gateway
         view. -->
    <button class="gateway" class:selected={gatewaySelected} onclick={selectGateway}>
      <svg width="26" height="26" viewBox="0 0 31 30" aria-hidden="true">
        <rect x="2" y="3" width="26" height="24" rx="7" />
        <path d="M12.5 11.5l4 3.5-4 3.5" />
        <circle class={status?.gateway.healthState || "none"} cx="23.3" cy="22.3" r="5" />
      </svg>
      <span class="gateway-text">
        <span class="gateway-name">{status?.gateway.name || "-"}</span>
        {#if gatewayLine}
          <span class="gateway-line">{gatewayLine}</span>
        {/if}
      </span>
    </button>
    <nav>
      {#if status && !status.problem}
        {#each status.workspaces ?? [] as ws (ws.name)}
          <h2>
            <button class:selected={ws.name === selectedWorkspace} onclick={() => selectWorkspace(ws.name)}>
              <span class="ws-name">{ws.name}</span>
              <span class="chevron" aria-hidden="true">›</span>
            </button>
          </h2>
          <ul>
            {#each ws.sandboxes ?? [] as sb (sb.name)}
              <li>
                <button class:selected={isSelected(sb)} onclick={() => select(sb)}>
                  <StatusShape state={sb.state} />
                  <span class="name">{sb.name}</span>
                  <span class="phase" class:error={sb.state === "error"}>{sb.phase}</span>
                  {#if pendingProposals(sb).length}
                    <span class="badge" title="Pending policy proposals">{pendingProposals(sb).length}</span>
                  {/if}
                </button>
              </li>
            {/each}
          </ul>
        {:else}
          <p class="empty">No sandboxes</p>
        {/each}
      {/if}
    </nav>
  </aside>

  <main class="content">
    {#if status?.versionHint && !status.problem}
      <p class="busy-box">{status.versionHint}</p>
    {/if}
    {#if status?.problem}
      <header>
        <h1>{status.problem}</h1>
        {#if status.hint}
          <p class="subtitle">{status.hint}</p>
        {/if}
      </header>
      {#if status.endpoint}
        <dl class="tiles">
          <div>
            <dt>Endpoint</dt>
            <dd>{status.endpoint}</dd>
          </div>
        </dl>
      {/if}
      {#if status.detail}
        <p class="error-box">{status.detail}</p>
      {/if}
    {:else if status && gatewaySelected}
      <GatewayDetails gateway={status.gateway} />
    {:else if selectedWorkspace !== null}
      {#if shownWorkspace}
        <WorkspaceDetails
          workspace={shownWorkspace}
          providerErr={status?.providerErr ?? ""}
          round={status?.round ?? 0}
          onSandbox={select}
        />
      {:else if status?.providerErr}
        <!-- A workspace with providers only is gone from the list while
             reading the providers fails; say why instead of "not selected". -->
        <WorkspaceDetails
          workspace={{ name: selectedWorkspace, sandboxes: null, providers: null }}
          providerErr={status.providerErr}
          round={status.round}
          onSandbox={select}
        />
      {:else if status}
        <!-- The selection is kept, like that of a sandbox that is gone, so
             the view is back when the workspace is. -->
        <p class="placeholder">Workspace {selectedWorkspace} no longer exists</p>
      {/if}
    {:else if status && selected && !selectedSandbox}
      <!-- The selection is kept while its sandbox is gone, e.g. after a
           click on the notification of a deleted sandbox, so the view is
           back when the sandbox is. -->
      <p class="placeholder">Sandbox {selected.name} no longer exists</p>
    {:else if status && !selectedSandbox}
      <!-- Like the empty detail pane of Mail or Notes, also when the
           sidebar is empty. -->
      <p class="placeholder">No sandbox selected</p>
    {/if}
    <!-- Outside the branches above: hidden, not gone, while the gateway has
         a problem. -->
    {#if selectedWorkspace === null && selectedSandbox}
      <div class="details" class:hidden={!!status?.problem}>
        <SandboxDetails
          sandbox={selectedSandbox}
          bind:tab
          {workspaceProviders}
          forwardErr={good?.forwardErr ?? ""}
          providerErr={good?.providerErr ?? ""}
          {forwardKeys}
          round={good?.round ?? 0}
          paused={!!status?.problem}
          onWorkspace={() => selectWorkspace(selectedSandbox.workspace)}
        />
      </div>
    {/if}
  </main>
</div>

<style>
  .layout {
    display: flex;
    height: 100%;
  }

  .sidebar {
    flex: 0 0 220px;
    display: flex;
    flex-direction: column;
    background: var(--sidebar-bg);
    border-right: 1px solid var(--separator);
  }

  .titlebar {
    flex: none;
    height: 40px;
    --wails-draggable: drag;
  }

  .gateway {
    flex: none;
    display: flex;
    gap: 10px;
    align-items: center;
    margin: 0 10px 8px;
    padding: 8px;
    border: 0;
    border-radius: 6px;
    background: none;
    color: inherit;
    font: inherit;
    text-align: left;
  }

  /* Every sidebar entry opens a view: a hover tint shows it can be
     clicked; the selection wins over it. */
  .gateway:hover,
  h2 button:hover,
  li button:hover {
    background: var(--hover-bg);
  }

  .gateway.selected {
    background: var(--selected-bg);
  }

  .gateway svg {
    flex: none;
    fill: none;
    stroke: var(--text);
    stroke-width: 2.6;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  /* The tray icon's dot colours (docs/design/README.md). */
  .gateway circle {
    stroke: none;
    fill: var(--health-none);
  }

  .gateway circle.ok {
    fill: var(--health-ok);
  }

  .gateway circle.busy {
    fill: var(--busy);
  }

  .gateway circle.error {
    fill: var(--error);
  }

  .gateway-text {
    min-width: 0;
    display: flex;
    flex-direction: column;
  }

  .gateway-name {
    font-weight: 700;
  }

  .gateway-line {
    font-size: 11px;
    color: var(--text-secondary);
  }

  .gateway-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  nav {
    flex: 1;
    overflow-y: auto;
    padding: 0 10px 14px;
  }

  h2 {
    margin: 0;
    padding: 10px 0 0;
    font-size: 12px;
    font-weight: 600;
    color: var(--text-secondary);
  }

  h2:first-child {
    padding-top: 2px;
  }

  /* A workspace heading opens the workspace view; the chevron shows it
     leads somewhere. */
  h2 button {
    display: flex;
    align-items: center;
    gap: 6px;
    width: 100%;
    padding: 6px 8px;
    border: 0;
    border-radius: 6px;
    background: none;
    color: inherit;
    font: inherit;
    text-align: left;
  }

  .ws-name {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .chevron {
    flex: none;
    font-size: 14px;
    line-height: 1;
  }

  h2 button.selected {
    background: var(--selected-bg);
    color: var(--text);
  }

  ul {
    display: flex;
    flex-direction: column;
    gap: 2px;
    margin: 0;
    padding: 0;
    list-style: none;
  }

  li button {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 7px 8px;
    border: 0;
    border-radius: 6px;
    background: none;
    color: inherit;
    font: inherit;
    text-align: left;
  }

  li button.selected {
    background: var(--selected-bg);
  }

  .selected .name {
    font-weight: 600;
  }

  .name {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .phase,
  .empty {
    color: var(--text-secondary);
  }

  .phase.error {
    color: var(--error);
  }

  .empty {
    margin: 6px 8px;
  }

  /* Pending policy proposals, chartreuse in both themes. */
  .badge {
    flex: none;
    padding: 1px 7px;
    border-radius: 9px;
    background: #b8e62a;
    color: #161a12;
    font-size: 11px;
    font-weight: 700;
  }

  .content {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 20px;
    overflow-y: auto;
    padding: 20px 28px 28px;
  }

  /* No box of its own: the details lay out in .content. */
  .details {
    display: contents;
  }

  .details.hidden {
    display: none;
  }

  .placeholder {
    margin: auto;
    font-size: 15px;
    color: var(--text-secondary);
  }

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

  .tiles {
    /* A flex item of the scrolling .content: overflow: hidden would let it
       shrink to nothing once the view is taller than the window. */
    flex: none;
    margin: 0;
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
    font: 500 13px "SF Mono", ui-monospace, monospace;
    overflow-wrap: anywhere;
    user-select: text;
    -webkit-user-select: text;
  }
</style>
