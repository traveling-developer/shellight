// Time texts of the dashboard. Go sends times as RFC 3339; the dashboard
// formats them against its own clock, so they keep up between poll rounds.

const minute = 60_000;
const hour = 60 * minute;
const day = 24 * hour;

// A full time in local time: "8 Nov 2026, 09:44".
const fullTime = new Intl.DateTimeFormat("en-GB", {
  day: "numeric",
  month: "short",
  year: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  hour12: false,
});

// span says how long ms is in its largest whole unit: "12 min", "5 h",
// "3 d"; at least 1 min. Hours run up to two days: "47 h".
export function span(ms: number): string {
  if (ms < hour) return `${Math.max(1, Math.floor(ms / minute))} min`;
  if (ms < 2 * day) return `${Math.floor(ms / hour)} h`;
  return `${Math.floor(ms / day)} d`;
}

// ago says how long before now (ms since the epoch) the time at (RFC 3339)
// was: "2 min ago", "19 d ago"; "just now" within the last minute or for a
// time ahead of the clock; empty if at is no time.
export function ago(at: string, now: number): string {
  const t = Date.parse(at);
  if (Number.isNaN(t)) return "";
  const since = now - t;
  return since < minute ? "just now" : `${span(since)} ago`;
}

// created is a sandbox's created time with its age:
// "8 Nov 2026, 09:44 · 19 d ago"; "-" if at is no time.
export function created(at: string, now: number): string {
  const t = Date.parse(at);
  if (Number.isNaN(t)) return "-";
  return `${fullTime.format(t)} · ${ago(at, now)}`;
}

export type Expiry = {
  text: string;
  // expired: past; soon: within 24 h; empty otherwise.
  level: "" | "soon" | "expired";
  title: string; // the full time, empty if none
};

// expiry describes the first credential expiry at (RFC 3339, empty for
// none) at the time now, in the short form of the workspace view's table:
// "never", "in 6 h", "2 d ago".
export function expiry(at: string, now: number): Expiry {
  if (!at) return { text: "never", level: "", title: "" };
  const t = Date.parse(at);
  if (Number.isNaN(t)) return { text: at, level: "", title: "" };
  const title = fullTime.format(t);
  const left = t - now;
  if (left <= 0) return { text: `${span(-left)} ago`, level: "expired", title };
  return { text: `in ${span(left)}`, level: left < day ? "soon" : "", title };
}

// providerStatus is a provider's status in a sandbox's Overview: "Ready",
// "Expires in 6 h" within 24 h, or "Expired".
export function providerStatus(at: string, now: number): Expiry {
  const e = expiry(at, now);
  if (e.level === "expired") return { ...e, text: "Expired" };
  if (e.level === "soon") return { ...e, text: `Expires in ${span(Date.parse(at) - now)}` };
  return { ...e, text: "Ready" };
}

const clockTime = new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit", hour12: false });
const dayOfYear = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short" });
const dayWithYear = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric" });

// seen says when a policy proposal's denied connection at (RFC 3339) was
// seen, in local time: "15:30" on the day of now, "yesterday" the day
// before, else the date, "12 Nov", with the year if it is another one (also
// for a time after today, from a gateway whose clock runs ahead); empty if
// at is no time.
export function seen(at: string, now: number): string {
  const t = Date.parse(at);
  if (Number.isNaN(t)) return "";
  const then = new Date(t);
  const today = new Date(now);
  const midnight = new Date(today.getFullYear(), today.getMonth(), today.getDate()).getTime();
  const dayBefore = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1).getTime();
  const tomorrow = new Date(today.getFullYear(), today.getMonth(), today.getDate() + 1).getTime();
  if (t >= midnight && t < tomorrow) return clockTime.format(then);
  if (t >= dayBefore && t < midnight) return "yesterday";
  return (then.getFullYear() === today.getFullYear() ? dayOfYear : dayWithYear).format(then);
}

// full is the full local time of at (RFC 3339), "8 Nov 2026, 09:44";
// empty if at is no time.
export function full(at: string): string {
  const t = Date.parse(at);
  return Number.isNaN(t) ? "" : fullTime.format(t);
}
