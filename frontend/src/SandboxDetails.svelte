<script lang="ts" module>
  // The tabs of a sandbox.
  export type Tab = "overview" | "proposals" | "logs" | "policy";

  // Per sandbox (workspace/name), here and not in an instance, so it
  // outlasts the details while another view shows: busy while "Open shell"
  // runs, and the text of the last failed one until the next click.
  const shellBusy = $state<Record<string, boolean>>({});
  const shellFailed = $state<Record<string, string>>({});
</script>

<script lang="ts">
  import {
    Dashboard,
    type DashboardProvider,
    type DashboardSandbox,
  } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";
  import Overview from "./Overview.svelte";
  import Proposals, { forgetProposals, pendingProposals } from "./Proposals.svelte";
  import StatusShape from "./StatusShape.svelte";

  // tab is the tab shown. workspaceProviders are the providers of the
  // sandbox's workspace. forwardErr is set if listing the port forwards
  // failed, proposalErr, serviceErr and providerErr if reading the policy
  // proposals, the services or the providers failed. proposalIds holds the
  // IDs of the pending policy proposals of all sandboxes, decidedIds those
  // of the decided ones, forwardKeys the keys (forwardKey) of the running
  // port forwards of all sandboxes. round is the number of the poll round
  // shown. onWorkspace opens the view of the sandbox's workspace.
  let {
    sandbox,
    tab = $bindable(),
    workspaceProviders,
    forwardErr,
    proposalErr,
    serviceErr,
    providerErr,
    proposalIds,
    decidedIds,
    forwardKeys,
    round,
    onWorkspace,
  }: {
    sandbox: DashboardSandbox;
    tab: Tab;
    workspaceProviders: DashboardProvider[];
    forwardErr: string;
    proposalErr: string;
    serviceErr: string;
    providerErr: string;
    proposalIds: Set<string>;
    decidedIds: Set<string>;
    forwardKeys: Set<string>;
    round: number;
    onWorkspace: () => void;
  } = $props();

  const proposals = $derived(pendingProposals(sandbox));

  // A failed read of the policy proposals lists none, which says nothing
  // about the ones known so far.
  $effect(() => {
    if (!proposalErr) forgetProposals(proposalIds, decidedIds);
  });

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

  const ready = $derived(sandbox.phase === "Ready");
</script>

<div class="head">
  <header>
    <div class="title">
      <h1>{sandbox.name}</h1>
      <p class="subtitle">
        <StatusShape state={sandbox.state} />
        <span>{sandbox.phase} · {sandbox.workspace}{sandbox.image ? " ·" : ""}</span>
        {#if sandbox.image}
          <span class="image">{sandbox.image}</span>
        {/if}
      </p>
    </div>
    <!-- Lifecycle actions follow here. -->
    <div class="actions">
      <!-- A disabled button shows no tooltip, so its wrapper carries it. -->
      <span title={ready ? undefined : "The sandbox is not Ready."}>
        <button class="action" disabled={!ready || !!shellProblem || shellBusy[key]} onclick={openShell}>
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

  <!-- Above the tabs, so every tab shows them. -->
  {#if shellFailed[key]}
    <p class="error-box">{shellFailed[key]}</p>
  {/if}
  {#if sandbox.reason}
    <!-- Why it failed (error), or what holds it up (busy). -->
    <p class={sandbox.state === "error" ? "error-box" : "note-box"}>{sandbox.reason}</p>
  {/if}

  <div class="tabs" role="tablist">
    <button role="tab" aria-selected={tab === "overview"} onclick={() => (tab = "overview")}>Overview</button>
    <button role="tab" aria-selected={tab === "proposals"} onclick={() => (tab = "proposals")}>
      Proposals
      {#if proposals.length > 0}
        <span class="badge" title="Pending policy proposals">{proposals.length}</span>
      {/if}
    </button>
    <button role="tab" aria-selected={tab === "logs"} onclick={() => (tab = "logs")}>Logs</button>
    <button role="tab" aria-selected={tab === "policy"} onclick={() => (tab = "policy")}>
      Policy <span class="version">v{sandbox.policyVersion}</span>
    </button>
  </div>
</div>

{#if tab === "proposals"}
  <Proposals {sandbox} {proposals} {proposalErr} />
{:else if tab === "logs"}
  <p class="later">Logs are not available here yet.</p>
{:else if tab === "policy"}
  <p class="later">The policy is not available here yet.</p>
{:else}
  <Overview
    {sandbox}
    {proposals}
    {workspaceProviders}
    {forwardErr}
    {proposalErr}
    {serviceErr}
    {providerErr}
    {forwardKeys}
    {round}
    onReview={() => (tab = "proposals")}
    {onWorkspace}
  />
{/if}

<style>
  .head {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 12px;
  }

  .title {
    flex: 1 1 200px;
    min-width: 0;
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

  .subtitle {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    margin: 0;
    color: var(--text-subtitle);
  }

  .image {
    font: 12px "SF Mono", ui-monospace, monospace;
    overflow-wrap: anywhere;
    user-select: text;
    -webkit-user-select: text;
  }

  .actions {
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: 4px;
    margin-left: auto;
  }

  .action {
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

  .action:disabled {
    opacity: 0.5;
  }

  .hint {
    max-width: 240px;
    font-size: 11px;
    text-align: right;
    color: var(--text-secondary);
  }

  .tabs {
    display: flex;
    gap: 22px;
    border-bottom: 1px solid var(--separator);
  }

  .tabs button {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-bottom: -1px;
    padding: 8px 0 9px;
    border: 0;
    border-bottom: 3px solid transparent;
    background: none;
    color: var(--text-subtitle);
    font: inherit;
  }

  /* The line is chartreuse in both themes, like the badge. */
  .tabs button[aria-selected="true"] {
    border-bottom-color: #b8e62a;
    color: var(--text);
    font-weight: 700;
  }

  .badge {
    padding: 1px 7px;
    border-radius: 9px;
    background: #b8e62a;
    color: #161a12;
    font-size: 11px;
    font-weight: 700;
  }

  .version {
    font-weight: 400;
    color: var(--text-secondary);
  }

  /* A tab that follows in a later version. */
  .later {
    margin: 0;
    color: var(--text-secondary);
  }
</style>
