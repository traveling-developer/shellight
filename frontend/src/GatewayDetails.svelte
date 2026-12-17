<script lang="ts">
  import StatusShape from "./StatusShape.svelte";
  import type { DashboardGateway } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";

  // A gateway without a problem.
  let { gateway }: { gateway: DashboardGateway } = $props();

  const type = $derived([gateway.type, gateway.source && `source ${gateway.source}`].filter(Boolean).join(" · "));
  const version = $derived(
    [
      gateway.version || "unknown",
      gateway.sdkVersion && `SDK ${gateway.sdkVersion}`,
      gateway.untested && "⚠ untested version",
    ]
      .filter(Boolean)
      .join(" · "),
  );
</script>

<header>
  <h1>Gateway details</h1>
</header>

<section>
  <dl>
    <dt>Name</dt>
    <dd class="name">{gateway.name}</dd>
    <dt>Health</dt>
    <dd class="health {gateway.healthState}"><StatusShape state={gateway.healthState} />{gateway.health}</dd>
    <dt>Type</dt>
    <dd>{type || "-"}</dd>
    <dt>Auth</dt>
    <dd>{gateway.authMode}</dd>
    <dt>Version</dt>
    <dd>{version}</dd>
  </dl>
  <p class="hint">Switching gateways stays in the CLI.</p>
</section>

<style>
  h1 {
    margin: 0;
    font-size: 22px;
    font-weight: 700;
  }

  dl {
    display: grid;
    grid-template-columns: 80px minmax(0, 1fr);
    gap: 7px 10px;
    margin: 0;
    padding: 12px 14px;
    border: 1px solid var(--separator);
    border-radius: 10px;
    background: var(--tile-bg);
  }

  dt {
    color: var(--text-secondary);
  }

  dd {
    margin: 0;
    overflow-wrap: anywhere;
    user-select: text;
    -webkit-user-select: text;
  }

  .name {
    font-weight: 600;
  }

  .health {
    display: flex;
    gap: 6px;
    align-items: center;
    font-weight: 600;
    color: var(--text-secondary);
  }

  .health.ok {
    color: var(--ok);
  }

  .health.busy {
    color: var(--busy);
  }

  .health.error {
    color: var(--error);
  }

  .hint {
    margin: 0;
    font-size: 12px;
    color: var(--text-secondary);
  }
</style>
