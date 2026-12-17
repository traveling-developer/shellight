<script lang="ts">
  import type {
    DashboardPolicy,
    DashboardPolicyRule,
    DashboardSandbox,
  } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";
  import { full, seen } from "./time";

  // policy is the sandbox's effective policy as last read; undefined if
  // none was read yet. error says why the last read failed, or is empty.
  let {
    sandbox,
    policy,
    error,
  }: { sandbox: DashboardSandbox; policy: DashboardPolicy | undefined; error: string } = $props();

  // The rules shown before "+ N more rules" expands the list.
  const firstRules = 4;

  // Expanded for the sandbox (workspace/name) it was clicked for.
  let expandedFor = $state("");
  const key = $derived(`${sandbox.workspace}/${sandbox.name}`);
  const rules = $derived(policy?.rules ?? []);
  const shown = $derived(expandedFor === key ? rules : rules.slice(0, firstRules));

  let now = $state(Date.now());
  $effect(() => {
    const timer = setInterval(() => (now = Date.now()), 30_000);
    return () => clearInterval(timer);
  });

  // origin words where a rule came from, and picks the colour of its chip.
  function origin(r: DashboardPolicyRule): { text: string; kind: string } {
    switch (r.origin) {
      case "provider":
        return { text: r.provider ? `from provider ${r.provider}` : "from a provider", kind: "provider" };
      case "proposal":
        return { text: "approved proposal", kind: "proposal" };
      case "initial":
        return { text: "initial policy", kind: "initial" };
    }
    return { text: "", kind: "" };
  }
</script>

{#if !policy}
  {#if error}
    <p class="error-box">{error}</p>
  {:else}
    <p class="muted">Reading the policy…</p>
  {/if}
{:else}
  <div class="policy">
    {#if error}
      <p class="error-box">{error} Below is the policy as last read.</p>
    {/if}
    <div class="summary">
      <span>
        {#if policy.version}<strong>v{policy.version}</strong> ·{/if}
        {policy.global ? "global policy" : "sandbox policy"}
        {#if policy.pending}
          · <span class="pending">pending, the sandbox runs v{sandbox.policyVersion}</span>
        {/if}
        {#if policy.lastChange}
          · last change <span title={full(policy.lastChange)}>{seen(policy.lastChange, now)}</span>
        {/if}
      </span>
      <span class="hint">Edit rules with the openshell CLI</span>
    </div>

    {#if policy.cedar}
      <p class="muted">
        This sandbox uses a Cedar policy; see <span class="mono">openshell policy get {sandbox.name} --workspace {sandbox.workspace}</span>.
      </p>
    {:else}
      <section class="box">
        <h2>Filesystem</h2>
        {#each [{ label: "Read-only", paths: policy.readOnly ?? [], rw: false }, { label: "Read-write", paths: policy.readWrite ?? [], rw: true }] as row (row.label)}
          <div class="paths">
            <span class="label">{row.label}</span>
            {#each row.paths as path, i (i)}
              <span class="path" class:rw={row.rw}>{path}</span>
            {:else}
              <span class="muted">none</span>
            {/each}
          </div>
        {/each}
      </section>

      <h2 class="rules-head">Network rules <span class="count">{rules.length}</span></h2>
      {#if rules.length === 0}
        <p class="muted">No network rules.</p>
      {:else}
        <div class="rules">
          {#each shown as r (r.name)}
            {@const o = origin(r)}
            <section class="box rule">
              <div class="rule-head">
                <span class="name">{r.name}</span>
                {#if o.text}
                  <span class="origin {o.kind}">{o.text}</span>
                {/if}
              </div>
              {#each r.endpoints ?? [] as ep, i (i)}
                <div class="endpoint">
                  <span class="mono">{ep.hostPort}</span>
                  <span class="layer" class:l7={ep.layer.startsWith("L7")}>{ep.layer}</span>
                </div>
              {/each}
              {#if r.binaries?.length}
                <div class="binaries">
                  {r.binaries.length === 1 ? "Binary" : "Binaries"}
                  {#each r.binaries as b, i (i)}
                    {#if i > 0},{/if}
                    <span class="mono">{b}</span>
                  {/each}
                </div>
              {/if}
            </section>
          {/each}
        </div>
        {#if rules.length > shown.length}
          <button class="more" onclick={() => (expandedFor = key)}>
            + {rules.length - shown.length} more {rules.length - shown.length === 1 ? "rule" : "rules"}
          </button>
        {/if}
      {/if}
    {/if}
  </div>
{/if}

<style>
  .policy {
    display: flex;
    flex-direction: column;
    gap: 16px;
  }

  .summary {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 16px;
    color: var(--text-subtitle);
  }

  .summary strong {
    color: var(--text);
  }

  .pending {
    color: var(--warning);
  }

  .hint {
    margin-left: auto;
    font-size: 12px;
    color: var(--text-secondary);
  }

  .muted {
    margin: 0;
    color: var(--text-secondary);
  }

  h2 {
    margin: 0;
    font-size: 15px;
    font-weight: 700;
  }

  .box {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 14px 16px;
    border: 1px solid var(--separator);
    border-radius: 10px;
  }

  .paths {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
  }

  .label {
    width: 86px;
    color: var(--text-secondary);
  }

  .path {
    padding: 2px 7px;
    border-radius: 4px;
    background: var(--chip-bg);
    font: 12px "SF Mono", ui-monospace, monospace;
    overflow-wrap: anywhere;
    user-select: text;
    -webkit-user-select: text;
  }

  .path.rw {
    background: var(--card-bg);
  }

  .rules-head {
    display: flex;
    align-items: baseline;
    gap: 8px;
  }

  .count {
    font-size: 13px;
    font-weight: 400;
    color: var(--text-secondary);
  }

  .rules {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(300px, 1fr));
    gap: 12px;
  }

  .rule {
    gap: 8px;
    padding: 12px 14px;
  }

  .rule-head,
  .endpoint {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }

  .name {
    font: 700 13px "SF Mono", ui-monospace, monospace;
    overflow-wrap: anywhere;
    user-select: text;
    -webkit-user-select: text;
  }

  .origin {
    margin-left: auto;
    padding: 1px 6px;
    border-radius: 4px;
    font-size: 11px;
    background: var(--chip-bg);
    color: var(--text-subtitle);
  }

  .origin.provider {
    background: var(--chip-provider-bg);
    color: var(--chip-provider-text);
  }

  .origin.proposal {
    background: var(--card-bg);
    color: var(--chip-card-text);
  }

  .mono {
    font: 12px "SF Mono", ui-monospace, monospace;
    overflow-wrap: anywhere;
    user-select: text;
    -webkit-user-select: text;
  }

  .layer {
    padding: 0 5px;
    border: 1px solid var(--button-border);
    border-radius: 4px;
    font-size: 11px;
    font-weight: 600;
    color: var(--text-subtitle);
    overflow-wrap: anywhere;
  }

  .layer.l7 {
    border-color: var(--ok);
    color: var(--ok);
  }

  .binaries {
    font-size: 12px;
    color: var(--text-secondary);
  }

  .binaries .mono {
    color: var(--text);
  }

  .more {
    align-self: flex-start;
    padding: 0;
    border: 0;
    background: none;
    color: var(--link);
    font: inherit;
  }

  .more:hover {
    color: var(--link-hover);
  }
</style>
