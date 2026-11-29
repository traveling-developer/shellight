// The list of the Proposals tab: pending policy proposals grouped by
// destination, the selection that follows them, and the decided ones.

import type { DashboardDecided, DashboardProposal } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";

// Sort orders of the list: by denied connections, or by the latest one.
export type Sort = "hits" | "newest";

// Group holds the proposals for one destination.
export type Group = {
  destination: string; // host:port, empty for proposals without an endpoint
  layers: string[]; // the layers of the proposals, each once
  blocked: boolean; // the gateway cannot apply one of them
  hits: number; // of all proposals
  proposals: DashboardProposal[];
};

// destination is the host:port of the proposal's first endpoint, as
// openshell term shows it; empty without an endpoint.
export function destination(p: DashboardProposal): string {
  return p.endpoints?.[0]?.hostPort ?? "";
}

// host is the destination without its port. A bare IPv6 address (several
// colons, no brackets) has no port.
export function host(destination: string): string {
  return destination.replace(/(\]|^[^:]*):\d+$/, "$1");
}

// seenAt is when the proposal's latest denied connection was seen, else
// when the proposal was created, in ms; 0 if unknown.
function seenAt(p: DashboardProposal): number {
  return Date.parse(p.lastSeen || p.created) || 0;
}

const byText = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0);

// groupProposals groups proposals by destination. "hits" puts the groups
// and their proposals with the most denied connections first, "newest"
// those seen last; ties go to the one seen last, then by destination or ID,
// so the order holds between poll rounds.
export function groupProposals(proposals: DashboardProposal[], sort: Sort): Group[] {
  const byDestination = new Map<string, DashboardProposal[]>();
  for (const p of proposals) {
    const d = destination(p);
    byDestination.set(d, [...(byDestination.get(d) ?? []), p]);
  }
  const newest = (g: Group) => Math.max(...g.proposals.map(seenAt));
  const groups = [...byDestination].map(([destination, ps]): Group => {
    ps.sort(
      (a, b) => (sort === "hits" ? b.hits - a.hits : 0) || seenAt(b) - seenAt(a) || byText(a.id, b.id),
    );
    return {
      destination,
      layers: [...new Set(ps.map((p) => p.endpoints?.[0]?.layer ?? "").filter(Boolean))],
      blocked: ps.some((p) => p.applicationError),
      hits: ps.reduce((sum, p) => sum + p.hits, 0),
      proposals: ps,
    };
  });
  return groups.sort(
    (a, b) =>
      (sort === "hits" ? b.hits - a.hits : 0) || newest(b) - newest(a) || byText(a.destination, b.destination),
  );
}

// moveSelection says which proposal is selected in the list now (the
// proposal IDs of each group): selected if it is still there, else its
// neighbour in the list before (the next of its group, else the previous
// one), else the first proposal; empty for an empty list.
export function moveSelection(before: string[][], now: string[][], selected: string): string {
  const left = new Set(now.flat());
  if (left.has(selected)) return selected;
  const group = before.find((ids) => ids.includes(selected));
  if (group) {
    const i = group.indexOf(selected);
    const neighbour = [...group.slice(i + 1), ...group.slice(0, i).reverse()].find((id) => left.has(id));
    if (neighbour) return neighbour;
  }
  return now[0]?.[0] ?? "";
}

// decidedFacts is what a decided proposal's row says after "approved" or
// "rejected": how an approved one passed the gateway's checks, and for a
// rejected one that the gateway cannot apply it and the note sent with the
// reject.
export function decidedFacts(d: DashboardDecided): string[] {
  if (d.approved) return d.label ? [d.label] : [];
  return [d.blocked ? "application blocked" : "", d.note ? `“${d.note}”` : ""].filter(Boolean);
}
