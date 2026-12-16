<script lang="ts" module>
  import { Dashboard } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";

  // The calls that start and stop streams, one after the other: Go may run
  // calls made at the same time in any order, and a stop must not overtake
  // its start.
  let calls: Promise<unknown> = Promise.resolve();
  function call(what: string, f: () => Promise<unknown>) {
    calls = calls.then(f).catch((err) => console.error(`${what}:`, err));
  }
</script>

<script lang="ts">
  import { Clipboard, Events } from "@wailsio/runtime";
  import { tick } from "svelte";
  import { DashboardLogs as logsEvent } from "../bindings/events/index.js";
  import { append, filterLines, plain, time, verdict, type Filter, type Line, type Source } from "./logs";

  // The sandbox whose logs show. They are followed as long as this
  // component lives, but not while paused: then the stream stops, and it
  // goes on after the last line when paused ends. Make a new component for
  // another sandbox.
  let { workspace, name, paused }: { workspace: string; name: string; paused: boolean } = $props();

  let lines = $state.raw<Line[]>([]);
  let answered = $state(false); // the stream runs, maybe without lines yet
  let error = $state("");
  let filter = $state<Filter>({ source: "all", denials: false, search: "" });
  let following = $state(true);

  const shown = $derived(filterLines(lines, filter));
  // Notices are no log lines.
  const count = $derived(shown.reduce((n, l) => n + (l.notice ? 0 : 1), 0));

  const sources: { value: Source; label: string }[] = [
    { value: "all", label: "All" },
    { value: "gateway", label: "Gateway" },
    { value: "sandbox", label: "Sandbox" },
  ];

  let list: HTMLDivElement;
  let height = $state(0);
  let lastTop = 0;
  let cursor = ""; // where the stream goes on after lines

  $effect(() => {
    if (paused) return;
    const [ws, sb] = [workspace, name];
    const stream = `${Date.now()}-${Math.random()}`;
    const off = Events.On(logsEvent, (ev) => {
      if (ev.data.stream !== stream) return;
      error = ev.data.error;
      if (error) return;
      answered = true;
      cursor = ev.data.cursor;
      if (ev.data.lines?.length) void add(append(lines, ev.data.lines));
    });
    call("FollowLogs", () => Dashboard.FollowLogs(ws, sb, stream, cursor));
    return () => {
      off();
      call("StopLogs", () => Dashboard.StopLogs(stream));
    };
  });

  // add shows next. While not following, the lines in view stay in place
  // when the cap drops older ones above them.
  async function add(next: Line[]) {
    const first = filterLines(next, filter)[0]?.id;
    const kept = following || first === shown[0]?.id ? null : list.querySelector<HTMLElement>(`[data-id="${first}"]`);
    const before = kept?.offsetTop ?? 0;
    lines = next;
    if (!kept) return;
    await tick();
    list.scrollTop -= before - kept.offsetTop;
  }

  // Keep the newest line in view, also after a filter or the size changed.
  $effect(() => {
    void shown;
    void height;
    if (following) list.scrollTop = list.scrollHeight;
  });

  // Scrolling up stops following. A list that got shorter also moves up,
  // but stays at its end.
  function onscroll() {
    const atEnd = list.scrollHeight - list.scrollTop - list.clientHeight < 4;
    if (list.scrollTop < lastTop && !atEnd) following = false;
    lastTop = list.scrollTop;
  }

  let copied = $state("");
  let copiedTimer: ReturnType<typeof setTimeout> | undefined;
  $effect(() => () => clearTimeout(copiedTimer));
  async function copy() {
    try {
      await Clipboard.SetText(plain(shown));
      copied = "Copied";
    } catch (err) {
      console.error("Copy logs:", err);
      copied = "Copy failed";
    }
    clearTimeout(copiedTimer);
    copiedTimer = setTimeout(() => (copied = ""), 1500);
  }
</script>

<div class="logs">
  <div class="toolbar">
    <button class="following" aria-pressed={following} onclick={() => (following = !following)}>
      <svg width="8" height="8" viewBox="0 0 8 8" aria-hidden="true"><circle cx="4" cy="4" r="3.2"></circle></svg>
      Following
    </button>
    <div class="sources" role="radiogroup" aria-label="Source">
      {#each sources as s (s.value)}
        <label class:checked={filter.source === s.value}>
          <input type="radio" name="log-source" value={s.value} bind:group={filter.source} />{s.label}
        </label>
      {/each}
    </div>
    <label class="denials"><input type="checkbox" bind:checked={filter.denials} />Denials only</label>
    <input class="search" type="search" aria-label="Search logs" placeholder="Search" bind:value={filter.search} />
    <button class="copy" disabled={count === 0} onclick={copy}>{copied || "Copy"}</button>
  </div>

  {#if error}
    <p class="error-box">{error}</p>
  {/if}

  <div class="frame">
    <div class="list" bind:this={list} bind:clientHeight={height} {onscroll}>
      {#each shown as l (l.id)}
        {#if l.notice}
          <p class="notice" data-id={l.id}>{l.message}</p>
        {:else}
          {@const v = verdict(l)}
          <div class="line" class:warn={l.level === "WARN"} data-id={l.id}>
            <span class="time">{time(l.time)}</span>
            <span class={l.source === "sandbox" ? "sandbox" : "gateway"}>{l.source}</span>
            <span class="level {l.level.toLowerCase()}">{l.level}</span>
            <span class="message">
              {#if v.kind}<span class={v.kind}>{v.head}</span>{/if}{v.rest}
              {#each l.fields ?? [] as f (f.key)}
                <span class="field">{f.key}={f.value}{" "}</span>
              {/each}
            </span>
          </div>
        {/if}
      {/each}
      {#if count === 0}
        <p class="empty">
          {#if lines.length > 0}
            No matching lines
          {:else if answered}
            No logs yet
          {:else if !error}
            Loading…
          {/if}
        </p>
      {/if}
    </div>
    <div class="footer">
      <span>{count} {count === 1 ? "line" : "lines"}</span>
      <span>Newest at the bottom</span>
    </div>
  </div>
</div>

<style>
  /* Fills the pane below the tabs, so the list scrolls and not the pane. */
  .logs {
    flex: 1 1 0;
    min-height: 240px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
    font-size: 12px;
  }

  .following,
  .copy {
    border: 1px solid var(--button-border);
    background: var(--button-bg);
    color: var(--button-text);
    font: 500 12px -apple-system, BlinkMacSystemFont, system-ui, sans-serif;
  }

  .following {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 4px 11px;
    border-radius: 999px;
  }

  .following circle {
    fill: none;
    stroke: currentColor;
    stroke-width: 1.4;
  }

  /* Chartreuse in both themes, like the badge. */
  .following[aria-pressed="true"] {
    border-color: #b8e62a;
    background: #b8e62a;
    color: #161a12;
    font-weight: 600;
  }

  .following[aria-pressed="true"] circle {
    fill: currentColor;
  }

  .sources {
    display: flex;
    border: 1px solid var(--button-border);
    border-radius: 7px;
    overflow: hidden;
  }

  .toolbar label {
    display: flex;
    align-items: center;
    gap: 5px;
  }

  .sources label {
    padding: 4px 10px;
  }

  .sources label + label {
    border-left: 1px solid var(--button-border);
  }

  .sources label.checked {
    background: var(--card-bg);
    font-weight: 600;
  }

  .toolbar input[type="radio"],
  .toolbar input[type="checkbox"] {
    margin: 0;
    accent-color: var(--ok);
  }

  .search {
    flex: 0 1 180px;
    min-width: 100px;
    margin-left: auto;
    padding: 5px 10px;
    border: 1px solid var(--button-border);
    border-radius: 6px;
    background: var(--content-bg);
    color: var(--text);
    font: inherit;
    font-size: 13px;
  }

  .copy {
    padding: 5px 10px;
    border-radius: 6px;
  }

  .copy:disabled {
    opacity: 0.5;
  }

  .frame {
    flex: 1 1 0;
    min-height: 0;
    display: flex;
    flex-direction: column;
    border: 1px solid var(--separator);
    border-radius: 10px;
    overflow: hidden;
  }

  .list {
    position: relative;
    flex: 1 1 0;
    min-height: 0;
    overflow-y: auto;
    /* add keeps the lines in place itself. */
    overflow-anchor: none;
    font: 12px "SF Mono", ui-monospace, monospace;
    user-select: text;
    -webkit-user-select: text;
  }

  .line {
    display: grid;
    grid-template-columns: 62px 56px 42px minmax(0, 1fr);
    gap: 10px;
    padding: 5px 12px;
  }

  .line.warn {
    background: var(--busy-box-bg);
  }

  .message {
    overflow-wrap: anywhere;
  }

  .time,
  .field {
    color: var(--text-secondary);
  }

  .gateway {
    color: var(--suspended);
  }

  .sandbox {
    color: var(--log-sandbox);
  }

  .level {
    color: var(--text-subtitle);
  }

  .level.info {
    color: var(--ok);
  }

  .level.warn {
    color: var(--busy-box-text);
    font-weight: 600;
  }

  .level.error {
    color: var(--error);
    font-weight: 600;
  }

  .allowed {
    color: var(--ok);
    font-weight: 600;
  }

  .denied {
    color: var(--error-box-text);
    font-weight: 600;
  }

  .notice,
  .empty {
    margin: 0;
    padding: 5px 12px;
    font-family: -apple-system, BlinkMacSystemFont, system-ui, sans-serif;
    color: var(--text-secondary);
  }

  .notice {
    background: var(--tile-bg);
    text-align: center;
  }

  .footer {
    display: flex;
    justify-content: space-between;
    padding: 6px 12px;
    border-top: 1px solid var(--separator);
    background: var(--tile-bg);
    font-size: 12px;
    color: var(--text-secondary);
  }
</style>
