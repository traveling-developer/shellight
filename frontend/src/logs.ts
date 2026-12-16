// The log lines of the Logs tab: filters, the cap and the text for Copy.

import type { DashboardLogLine } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";

// The lines kept, as many as the gateway buffers per sandbox.
export const maxLines = 2000;

// Line is a log line with an ID that is unique within its tab.
export type Line = DashboardLogLine & { id: number };

export type Source = "all" | "gateway" | "sandbox";

export type Filter = {
  source: Source;
  denials: boolean; // only connections and requests that were denied
  search: string;
};

// append adds the lines added to lines and drops the oldest above the cap.
export function append(lines: Line[], added: DashboardLogLine[]): Line[] {
  let id = (lines.at(-1)?.id ?? 0) + 1;
  return [...lines, ...added.map((l) => ({ ...l, id: id++ }))].slice(-maxLines);
}

// verdict splits the message of an OCSF line after its action:
// "NET:OPEN [MED] DENIED" and " bash(61) -> example.com:80 …". Without an
// allowed or denied action, kind and head are empty.
export function verdict(l: DashboardLogLine): { kind: "" | "allowed" | "denied"; head: string; rest: string } {
  const m = l.level === "OCSF" ? /^\S+ \[\w+\] (ALLOWED|DENIED)(?=\s|$)/.exec(l.message) : null;
  if (!m) return { kind: "", head: "", rest: l.message };
  return { kind: m[1] === "DENIED" ? "denied" : "allowed", head: m[0], rest: l.message.slice(m[0].length) };
}

const fieldsText = (l: DashboardLogLine) => (l.fields ?? []).map((f) => `${f.key}=${f.value}`).join(" ");

// filterLines returns the lines f lets through. The search looks for its
// text in the message and the fields, in any case. Notices always show:
// they say where lines may be missing.
export function filterLines(lines: Line[], f: Filter): Line[] {
  const search = f.search.trim().toLowerCase();
  return lines.filter(
    (l) =>
      l.notice ||
      ((f.source === "all" || l.source === f.source) &&
        (!f.denials || verdict(l).kind === "denied") &&
        (!search || `${l.message} ${fieldsText(l)}`.toLowerCase().includes(search))),
  );
}

const clock = new Intl.DateTimeFormat("en-GB", {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hourCycle: "h23",
});

// time is the local time of at (RFC 3339), "15:29:36"; "--:--:--" if at is
// no time, as in openshell term.
export function time(at: string): string {
  const t = Date.parse(at);
  return Number.isNaN(t) ? "--:--:--" : clock.format(t);
}

// plain is the text of lines for the clipboard, one per line in the layout
// of openshell term: "15:29:36 sandbox INFO  Flushed proposals=2".
export function plain(lines: DashboardLogLine[]): string {
  return lines
    .map((l) => {
      if (l.notice) return `--- ${l.message}`;
      const fields = fieldsText(l);
      return `${time(l.time)} ${l.source.padEnd(7)} ${l.level.padEnd(5)} ${l.message}${fields && ` ${fields}`}`;
    })
    .join("\n");
}
