<script lang="ts" module>
  // The tabs of a sandbox.
  const tabs = ["overview", "proposals", "logs", "policy"] as const;
  export type Tab = (typeof tabs)[number];

  // isTab says whether s names a tab of this build.
  export function isTab(s: string): s is Tab {
    return (tabs as readonly string[]).includes(s);
  }

  // Per sandbox (workspace/name), here and not in an instance, so it
  // outlasts the details while another view shows: busy while "Open shell"
  // runs, and the text of the last failed one until the next click.
  const shellBusy = $state<Record<string, boolean>>({});
  const shellFailed = $state<Record<string, string>>({});
  type Lifecycle = "Stop" | "Start" | "Restart";

  // Likewise the lifecycle action that runs. A restart runs until the
  // sandbox has stopped and its start is accepted. The action stays
  // after a successful call, with the last poll round started before it
  // returned, until a later round shows the new phase: the buttons still
  // follow the old phase until then. Go passes on the round it asks for
  // after the action even if nothing changed, so such a round always comes.
  const lifecycleBusy = $state<Record<string, { action: Lifecycle; round?: number }>>({});
  // The text of the last failed lifecycle action, until the next click or
  // until the sandbox changes: seen is the sandbox (seenAs) as the first
  // poll round after round shows it. A failed restart may have left it in
  // another phase than it had at the click, and may leave it in yet
  // another one later, e.g. Stopped after a wait that timed out in
  // Stopping: its text stays through any phase, until the sandbox is gone
  // or created anew.
  const lifecycleFailed = $state<
    Record<string, { text: string; round: number; anyPhase: boolean; seen?: string }>
  >({});

  // The effective policy of each sandbox (workspace/name) as last read,
  // here so that it outlasts the details, and the created time of the
  // sandbox it was read for: one created anew does not show the policy of
  // the one before. error says why the last read failed, or is empty;
  // policy is then the one read before it, undefined if there is none.
  const policies = $state<Record<string, { created: string; policy?: DashboardPolicy; error: string }>>({});

  // How long after an answer the policy is read again, as often as the
  // gateway is polled.
  const policyEvery = 5_000;

  // policyRead names what makes a new read of sb's policy due at once: the
  // sandbox is another one or created anew, loads another policy version,
  // gets other providers, or its policy proposals can be read again.
  const policyRead = (sb: DashboardSandbox) =>
    JSON.stringify([keyOf(sb), sb.created, sb.policyVersion, sb.providers ?? [], sb.proposalErr === ""]);

  const keyOf = (sb: DashboardSandbox) => `${sb.workspace}/${sb.name}`;

  // seenAs tells a sandbox in another phase, or a new one of the same
  // name, from sb; with anyPhase only the new one.
  const seenAs = (sb: DashboardSandbox, anyPhase = false) => (anyPhase ? sb.created : `${sb.phase} ${sb.created}`);
</script>

<script lang="ts">
  import { untrack } from "svelte";
  import {
    Dashboard,
    type DashboardPolicy,
    type DashboardProvider,
    type DashboardSandbox,
  } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";
  import Logs from "./Logs.svelte";
  import Overview from "./Overview.svelte";
  import Policy from "./Policy.svelte";
  import Proposals, { forgetProposals, pendingProposals } from "./Proposals.svelte";
  import StatusShape from "./StatusShape.svelte";

  // tab is the tab shown. workspaceProviders are the providers of the
  // sandbox's workspace. forwardErr is set if listing the port forwards
  // failed, serviceErr and providerErr if reading the services or the
  // providers failed. sandboxes are all sandboxes of the gateway.
  // forwardKeys holds the keys (forwardKey) of the running
  // port forwards of all sandboxes. round is the number of the poll round
  // shown. paused says that the gateway has a problem and the details are
  // hidden. onWorkspace opens the view of the sandbox's workspace.
  let {
    sandbox,
    tab = $bindable(),
    workspaceProviders,
    forwardErr,
    serviceErr,
    providerErr,
    sandboxes,
    forwardKeys,
    round,
    paused,
    onWorkspace,
  }: {
    sandbox: DashboardSandbox;
    tab: Tab;
    workspaceProviders: DashboardProvider[];
    forwardErr: string;
    serviceErr: string;
    providerErr: string;
    sandboxes: DashboardSandbox[];
    forwardKeys: Set<string>;
    round: number;
    paused: boolean;
    onWorkspace: () => void;
  } = $props();

  const proposals = $derived(pendingProposals(sandbox));

  $effect(() => forgetProposals(sandboxes));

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

  const key = $derived(keyOf(sandbox));

  // The policy is read while the details show, on any tab: the Overview
  // shows its number of network rules. It is read at once when policyRead
  // changes, and again policyEvery after each answer, also after a failed
  // one: a newer version the sandbox has not loaded and a global policy
  // change nothing in the poll rounds. The policy shown stays until the
  // next one is in; a failed read only adds its error. While the gateway
  // has a problem nothing is read.
  const read = $derived(policyRead(sandbox));
  $effect(() => {
    void read;
    if (paused) return;
    const { workspace, name, created } = untrack(() => sandbox);
    const k = `${workspace}/${name}`;
    let stopped = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const load = async () => {
      let policy: DashboardPolicy | undefined;
      let error: string;
      try {
        policy = await Dashboard.SandboxPolicy(workspace, name);
        error = policy.error;
      } catch (err) {
        error = `Reading the policy failed: ${err}.`;
      }
      // A later read has started meanwhile, or the details are hidden or
      // gone.
      if (stopped) return;
      if (error) policy = policies[k]?.created === created ? policies[k].policy : undefined;
      policies[k] = { created, policy, error };
      timer = setTimeout(load, policyEvery);
    };
    void load();
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  });
  const lastRead = $derived(policies[key]?.created === sandbox.created ? policies[key] : undefined);
  const policy = $derived(lastRead?.policy);
  // Only for the version the Overview names: not for a pending or a
  // global policy, nor for an older one kept after a failed read.
  const ruleCount = $derived(
    policy && policy.version === sandbox.policyVersion && !policy.cedar && !policy.pending && !policy.global
      ? (policy.rules ?? []).length
      : undefined,
  );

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

  const lifecycleCalls = {
    Stop: Dashboard.StopSandbox,
    Start: Dashboard.StartSandbox,
    Restart: Dashboard.RestartSandbox,
  };

  // Busy until a poll round after the call shows the new phase; after a
  // failed call the buttons come back at once.
  async function lifecycle(action: Lifecycle) {
    const { workspace, name } = sandbox;
    const k = key;
    const anyPhase = action === "Restart";
    lifecycleBusy[k] = { action };
    delete lifecycleFailed[k];
    try {
      const res = await lifecycleCalls[action](workspace, name);
      if (res.error) {
        lifecycleFailed[k] = { text: res.error, round: res.round, anyPhase };
        delete lifecycleBusy[k];
      } else {
        lifecycleBusy[k] = { action, round: res.round };
      }
    } catch (err) {
      lifecycleFailed[k] = { text: `${action} failed: ${err}.`, round, anyPhase };
      delete lifecycleBusy[k];
    }
  }

  // Forget, also for other sandboxes, the actions a later poll round has
  // answered, and the failures of sandboxes that have changed phase (but
  // for a failed restart), are gone or were created anew: the text is about the sandbox as it was. A
  // round without sandboxes, e.g. of an unreachable gateway, says nothing
  // about them and keeps the failures.
  $effect(() => {
    for (const [k, busy] of Object.entries(lifecycleBusy)) {
      if (busy.round !== undefined && round > busy.round) delete lifecycleBusy[k];
    }
    if (sandboxes.length === 0) return;
    const shown = new Map(sandboxes.map((sb) => [keyOf(sb), sb]));
    for (const [k, failed] of Object.entries(lifecycleFailed)) {
      const sb = shown.get(k);
      const seen = sb && seenAs(sb, failed.anyPhase);
      if (failed.seen === undefined) {
        if (round > failed.round && seen) failed.seen = seen;
        else if (round > failed.round) delete lifecycleFailed[k];
      } else if (seen !== failed.seen) {
        delete lifecycleFailed[k];
      }
    }
  });

  const ready = $derived(sandbox.phase === "Ready");
</script>

<div class="head">
  <header>
    <div class="title">
      <h1>{sandbox.name}</h1>
      <p class="subtitle">
        <StatusShape state={sandbox.state} />
        <span>
          {sandbox.phase}{sandbox.exitCode == null ? "" : ` · exit ${sandbox.exitCode}`} · {sandbox.workspace}{sandbox.image
            ? " ·"
            : ""}
        </span>
        {#if sandbox.image}
          <span class="image">{sandbox.image}</span>
        {/if}
      </p>
    </div>
    <div class="actions">
      <!-- What the phase does not allow is disabled, not hidden. A disabled
           button shows no tooltip, so its wrapper carries it. -->
      <div class="buttons">
        <span title={ready ? undefined : "The sandbox is not Ready."}>
          <button class="action" disabled={!ready || !!shellProblem || shellBusy[key]} onclick={openShell}>
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true">
              <path d="M5 8l4 4-4 4M12 17h7"></path>
            </svg>
            Open shell
          </button>
        </span>
        <span title={sandbox.canStop ? undefined : "Restart needs a sandbox that is Ready, Completed or in Error."}>
          <button class="action" disabled={!sandbox.canStop || !!lifecycleBusy[key]} onclick={() => lifecycle("Restart")}>
            <svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <path d="M13.5 8a5.5 5.5 0 1 1-1.6-3.9"></path>
              <path d="M13.5 2.5v3h-3"></path>
            </svg>
            {lifecycleBusy[key]?.action === "Restart" ? "Restarting…" : "Restart"}
          </button>
        </span>
        <span title={sandbox.canStart ? undefined : "Start needs a sandbox that is Stopped, Completed, or failed with an exit code."}>
          <button class="action" disabled={!sandbox.canStart || !!lifecycleBusy[key]} onclick={() => lifecycle("Start")}>
            <svg width="12" height="12" viewBox="0 0 16 16" aria-hidden="true">
              <path d="M4.5 2.8v10.4a.6.6 0 0 0 .9.5l8.4-5.2a.6.6 0 0 0 0-1L5.4 2.3a.6.6 0 0 0-.9.5z" fill="currentColor"></path>
            </svg>
            {lifecycleBusy[key]?.action === "Start" ? "Starting…" : "Start"}
          </button>
        </span>
        <span title={sandbox.canStop ? undefined : "Stop needs a sandbox that is Ready, Completed or in Error."}>
          <button class="action" disabled={!sandbox.canStop || !!lifecycleBusy[key]} onclick={() => lifecycle("Stop")}>
            <svg width="12" height="12" viewBox="0 0 16 16" aria-hidden="true">
              <rect x="3" y="3" width="10" height="10" rx="2" fill="currentColor"></rect>
            </svg>
            {lifecycleBusy[key]?.action === "Stop" ? "Stopping…" : "Stop"}
          </button>
        </span>
      </div>
      {#if shellProblem}
        <span class="hint">{shellProblem}</span>
      {/if}
    </div>
  </header>

  <!-- Above the tabs, so every tab shows them. -->
  {#if shellFailed[key]}
    <p class="error-box">{shellFailed[key]}</p>
  {/if}
  {#if lifecycleFailed[key]}
    <p class="error-box">{lifecycleFailed[key].text}</p>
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
  <Proposals {sandbox} {proposals} />
{:else if tab === "logs"}
  <!-- Anew for another sandbox, also one created anew under the same name
       or on another gateway: with its own stream and without filters. -->
  {#key `${key} ${sandbox.created}`}
    <Logs workspace={sandbox.workspace} name={sandbox.name} {paused} />
  {/key}
{:else if tab === "policy"}
  <Policy {sandbox} {policy} error={lastRead?.error ?? ""} />
{:else}
  <Overview
    {sandbox}
    {proposals}
    {workspaceProviders}
    {forwardErr}
    {serviceErr}
    {providerErr}
    {forwardKeys}
    {round}
    {ruleCount}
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

  .buttons {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 8px;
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
</style>
