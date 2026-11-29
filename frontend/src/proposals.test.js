// Run by `npm test`; Node strips the types of proposals.ts.
import assert from "node:assert/strict";
import test from "node:test";

import { decidedFacts, destination, groupProposals, host, moveSelection } from "./proposals.ts";

// p is a proposal for hostPort with hits denied connections, the last one
// seen at minute of 27 Nov 2026, 15:00 UTC.
const p = (id, hostPort, hits, minute, more = {}) => ({
  id,
  endpoints: hostPort ? [{ hostPort, layer: "L4" }] : [],
  hits,
  lastSeen: new Date(Date.UTC(2026, 10, 27, 15, minute)).toISOString(),
  created: "2026-11-27T12:00:00Z",
  applicationError: "",
  ...more,
});

const layout = (groups) => groups.map((g) => [g.destination, ...g.proposals.map((q) => q.id)]);

const proposals = [
  p("a", "api.github.com:443", 22, 29),
  p("b", "logs.example.com:443", 144, 30),
  p("c", "api.github.com:443", 5, 41, { endpoints: [{ hostPort: "api.github.com:443", layer: "L7 REST · read-only" }] }),
  p("d", "logs.example.com:443", 14, 4),
  p("e", "play.google.com:443", 1, 50, { applicationError: "policy version changed" }),
  p("f", "", 1, 2),
  p("g", "api.github.com:443", 5, 41),
];

test("groupProposals by hits", () => {
  const groups = groupProposals([...proposals], "hits");
  assert.deepEqual(layout(groups), [
    ["logs.example.com:443", "b", "d"],
    ["api.github.com:443", "a", "c", "g"], // c and g tie: by ID
    ["play.google.com:443", "e"], // 1 hit like the next, but seen later
    ["", "f"],
  ]);
  assert.deepEqual(
    groups.map((g) => g.hits),
    [158, 32, 1, 1],
  );
  assert.deepEqual(
    groups.map((g) => g.blocked),
    [false, false, true, false],
  );
  assert.deepEqual(groups[1].layers, ["L4", "L7 REST · read-only"]);
  assert.deepEqual(groups[3].layers, []);
});

test("groupProposals by newest", () => {
  assert.deepEqual(layout(groupProposals([...proposals], "newest")), [
    ["play.google.com:443", "e"],
    ["api.github.com:443", "c", "g", "a"],
    ["logs.example.com:443", "b", "d"],
    ["", "f"],
  ]);
});

test("groupProposals falls back to the created time", () => {
  const old = p("old", "a.example:80", 0, 0, { lastSeen: "", created: "2026-11-27T10:00:00Z" });
  const young = p("young", "b.example:80", 0, 0, { lastSeen: "", created: "2026-11-27T11:00:00Z" });
  assert.deepEqual(layout(groupProposals([old, young], "newest")), [
    ["b.example:80", "young"],
    ["a.example:80", "old"],
  ]);
  assert.deepEqual(groupProposals([], "hits"), []);
});

test("destination and host", () => {
  assert.equal(destination(p("a", "api.github.com:443", 1, 0)), "api.github.com:443");
  assert.equal(destination(p("a", "", 1, 0)), "");
  assert.equal(destination({ id: "a", endpoints: null }), "");
  assert.equal(host("api.github.com:443"), "api.github.com");
  assert.equal(host("[::1]:80"), "[::1]");
  assert.equal(host("example.com"), "example.com");
  assert.equal(host("2001:db8::1"), "2001:db8::1"); // no port
  assert.equal(host("[2001:db8::1]:443"), "[2001:db8::1]");
});

test("moveSelection", () => {
  const before = [
    ["a", "b", "c"],
    ["d", "e"],
  ];
  assert.equal(moveSelection(before, before, "b"), "b");
  assert.equal(moveSelection(before, [["e"], ["c", "b"]], "b"), "b"); // sorted anew
  assert.equal(moveSelection(before, [["a", "c"], ["d", "e"]], "b"), "c"); // the next of its group
  assert.equal(moveSelection(before, [["a", "b"], ["d", "e"]], "c"), "b"); // else the previous
  assert.equal(moveSelection(before, [["a"], ["d", "e"]], "c"), "a");
  assert.equal(moveSelection(before, [["a", "b", "c"]], "d"), "a"); // its group is gone
  assert.equal(moveSelection([], before, ""), "a"); // nothing selected yet
  assert.equal(moveSelection(before, before, "unknown"), "a");
  assert.equal(moveSelection(before, [], "a"), "");
});

test("decidedFacts", () => {
  const d = (more) => ({ approved: false, label: "", note: "", blocked: false, ...more });
  assert.deepEqual(decidedFacts(d({ approved: true })), []);
  assert.deepEqual(decidedFacts(d({ approved: true, label: "auto-approved" })), ["auto-approved"]);
  assert.deepEqual(decidedFacts(d({})), []);
  assert.deepEqual(decidedFacts(d({ note: "too broad" })), ["“too broad”"]);
  assert.deepEqual(decidedFacts(d({ note: "too broad", blocked: true })), ["application blocked", "“too broad”"]);
});
