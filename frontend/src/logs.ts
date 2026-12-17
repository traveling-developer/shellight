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

const preciseClock = new Intl.DateTimeFormat("en-GB", {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  fractionalSecondDigits: 3,
  hourCycle: "h23",
});

// preciseTime is time with milliseconds, "15:29:36.412".
export function preciseTime(at: string): string {
  const t = Date.parse(at);
  return Number.isNaN(t) ? "--:--:--" : preciseClock.format(t);
}

// Details is what the panel below the list shows of a line. Event and
// severity are empty for a line that is not OCSF or does not parse.
export type Details = {
  event: string; // "NET:OPEN · Denied"
  severity: string; // "Medium"
  rows: { label: string; value: string }[]; // only those with a value
};

const severities: Record<string, string> = {
  INFO: "Informational",
  LOW: "Low",
  MED: "Medium",
  HIGH: "High",
  CRIT: "Critical",
  FATAL: "Fatal",
};

// details takes an OCSF line apart. The gateway sends only its shorthand
// (crates/openshell-ocsf/src/format/shorthand.rs in OpenShell); what does
// not have the expected form shows as the message.
export function details(l: DashboardLogLine): Details {
  const ocsf = l.level === "OCSF" ? /^(\S+) \[(INFO|LOW|MED|HIGH|CRIT|FATAL)\](?: (.*))?$/s.exec(l.message) : null;
  if (!ocsf) {
    const fields = (l.fields ?? []).map((f) => ({ label: f.key, value: f.value }));
    return { event: "", severity: "", rows: [...rows({ Source: l.source, Level: l.level, Target: l.target, Message: l.message }), ...fields] };
  }
  const [, name, severity, text = ""] = ocsf;
  const kind = name.split(":")[0];
  // Other kinds start with free text here.
  const action = /^(NET|HTTP|SSH|API|AUTH)$/.test(kind)
    ? (/^(ALLOWED|DENIED|OBSERVED|MODIFIED|UNKNOWN|OTHER)(?= |$)/.exec(text)?.[0] ?? "")
    : "";
  const rest = text.slice(action.length).trimStart();
  return {
    event: action ? `${name} · ${action[0]}${action.slice(1).toLowerCase()}` : name,
    severity: severities[severity],
    rows: rows((kind === "NET" || kind === "HTTP" ? connection(kind, rest) : null) ?? { Message: rest }),
  };
}

const rows = (r: Record<string, string>) =>
  Object.entries(r)
    .filter(([, value]) => value)
    .map(([label, value]) => ({ label, value }));

// connection reads what follows the action of a NET or HTTP event:
// "name(pid) -> destination [policy:X engine:Y] [k:v … reason:Z] [msg:M]",
// each part optional. Null if it has another form. An IPv6 address in
// brackets is part of the destination.
function connection(kind: "NET" | "HTTP", text: string): Record<string, string> | null {
  const m = /^(.*?)(?:(?:^| )\[policy:(.*?) engine:[^\]]*\])?(?:(?:^| )\[(?!msg:|[\da-f:.]+\])(.*?)\])?(?:(?:^| )\[msg:(.*)\])?$/s.exec(text);
  if (!m) return null;
  const [, ends, policy = "", context = "", msg = ""] = m;
  // A URL may end like a process, "/item(1)", but an HTTP event always has
  // a destination after the process.
  const process = (kind === "HTTP" ? /^(.+?)\((\d+)\) -> (.*)$/s : /^(.+?)\((\d+)\)(?: -> (.*))?$/s).exec(ends);
  const destination = process ? (process[3] ?? "") : ends;
  if (!(kind === "HTTP" ? /^(\S+ \S+)?$/ : /^\S*$/).test(destination)) return null;
  const reason = /(?:^| )reason:(.*)$/s.exec(context);
  const other = reason ? context.slice(0, reason.index) : context;
  return {
    Destination: destination,
    Process: process ? `${process[1]} (pid ${process[2]})` : "",
    Policy: policy === "-" ? "" : policy,
    Reason: reason?.[1] ?? "",
    Message: [other, msg].filter(Boolean).join(" "),
  };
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
