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
  import { append, details, filterLines, plain, preciseTime, time, verdict, type Filter, type Line, type Source } from "./logs";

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

  // The line whose details show below the list. It stays when the cap drops
  // it from the list, and closes when a filter hides it.
  let selected = $state.raw<Line | null>(null);
  const detail = $derived(selected && details(selected));
  // The focus stays on the list, so this tells a screen reader the line.
  const activeId = $derived(shown.some((l) => l.id === selected?.id) ? `log-line-${selected?.id}` : undefined);
  $effect(() => {
    if (selected && filterLines([selected], filter).length === 0) selected = null;
  });

  // select shows the details of l and stops following, so l stays in view.
  async function select(l: Line) {
    clearTimeout(clickTimer);
    selected = l;
    following = false;
    await tick(); // the details take room from the list
    list.querySelector(`[data-id="${l.id}"]`)?.scrollIntoView({ block: "nearest" });
  }

  // toggle selects l, or closes its details.
  function toggle(l: Line) {
    if (l.id === selected?.id) selected = null;
    else void select(l);
  }

  // A click toggles a line; marking text does not. The details move the
  // list, so a click waits until it can no longer become a double click,
  // which marks a word.
  let clickTimer: ReturnType<typeof setTimeout> | undefined;
  $effect(() => () => clearTimeout(clickTimer));
  function onclick(ev: MouseEvent) {
    clearTimeout(clickTimer);
    if (ev.detail > 1 || !(ev.target instanceof Element) || !getSelection()?.isCollapsed) return;
    const id = Number(ev.target.closest<HTMLElement>(".line")?.dataset.id);
    const l = shown.find((l) => l.id === id);
    if (!l) return;
    clickTimer = setTimeout(() => {
      if (getSelection()?.isCollapsed) toggle(l);
    }, 300);
  }

  // lowestInView is the lowest line in view, also if only a part of it is.
  function lowestInView(): Line | undefined {
    const bottom = list.scrollTop + list.clientHeight;
    const el = [...list.querySelectorAll<HTMLElement>(".line")].filter((el) => el.offsetTop < bottom).at(-1);
    return shown.find((l) => l.id === Number(el?.dataset.id));
  }

  // The arrow keys go to the next line once one is selected; before that
  // they scroll. Enter and Space select the lowest line in view, or close
  // the details. With a modifier the keys keep their usual meaning.
  function onkeydown(ev: KeyboardEvent) {
    if (ev.metaKey || ev.altKey || ev.ctrlKey || ev.shiftKey) return;
    if (ev.key === "Enter" || ev.key === " ") {
      ev.preventDefault();
      const l = selected ?? lowestInView();
      if (l && !ev.repeat) toggle(l);
      return;
    }
    if (!selected || (ev.key !== "ArrowDown" && ev.key !== "ArrowUp")) return;
    ev.preventDefault();
    const id = selected.id;
    const next =
      ev.key === "ArrowDown"
        ? shown.find((l) => !l.notice && l.id > id)
        : shown.filter((l) => !l.notice && l.id < id).at(-1);
    if (next) void select(next);
  }

  // Escape in the search field clears the search.
  function onescape(ev: KeyboardEvent) {
    if (ev.key === "Escape" && !(ev.target instanceof HTMLInputElement && ev.target.type === "search")) selected = null;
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

<svelte:window onkeydown={onescape} />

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
    <div
      class="list"
      role="listbox"
      aria-label="Log lines"
      aria-activedescendant={activeId}
      tabindex="0"
      bind:this={list}
      bind:clientHeight={height}
      {onscroll}
      {onclick}
      {onkeydown}
    >
      {#each shown as l (l.id)}
        {#if l.notice}
          <p class="notice" data-id={l.id}>{l.message}</p>
        {:else}
          {@const v = verdict(l)}
          <div
            id="log-line-{l.id}"
            class="line"
            class:warn={l.level === "WARN"}
            class:selected={l.id === selected?.id}
            role="option"
            aria-selected={l.id === selected?.id}
            data-id={l.id}
          >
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

  {#if selected && detail}
    <section class="details" aria-label="Log line details">
      <p class="head">
        {#if detail.event}<span class="event">{detail.event}</span>{/if}
        <span class="when">{preciseTime(selected.time)}{detail.severity && ` · severity ${detail.severity}`}</span>
      </p>
      {#if detail.rows.length > 0}
        <dl>
          {#each detail.rows as r, i (i)}
            <div class:wide={r.label === "Message"}>
              <dt>{r.label}</dt>
              <dd>{r.value}</dd>
            </div>
          {/each}
        </dl>
      {/if}
    </section>
  {/if}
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

  .line.selected {
    background: var(--row-selected-bg);
  }

  .list:focus-visible {
    outline-offset: -2px;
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

  .details {
    flex: none;
    max-height: 40%;
    box-sizing: border-box;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 14px 16px;
    border: 1px solid var(--separator);
    border-radius: 10px;
    background: var(--tile-bg);
    user-select: text;
    -webkit-user-select: text;
  }

  .head {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    margin: 0;
  }

  .event {
    font-weight: 700;
  }

  .when,
  dt {
    color: var(--text-secondary);
  }

  dl {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
    gap: 6px 20px;
    margin: 0;
    font-size: 12px;
  }

  .wide {
    grid-column: 1 / -1;
  }

  dd {
    margin: 0;
    font-family: "SF Mono", ui-monospace, monospace;
    overflow-wrap: anywhere;
  }
</style>
