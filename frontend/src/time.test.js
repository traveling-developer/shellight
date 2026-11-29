// Run by `npm test` with TZ=UTC; Node strips the types of time.ts.
import assert from "node:assert/strict";
import test from "node:test";

import { ago, created, expiry, full, providerStatus, seen, span } from "./time.ts";

const now = Date.parse("2026-11-27T16:30:00Z");
const before = (ms) => new Date(now - ms).toISOString();
const min = 60_000;
const h = 60 * min;
const d = 24 * h;

test("span uses the largest whole unit", () => {
  assert.equal(span(0), "1 min");
  assert.equal(span(59 * min), "59 min");
  assert.equal(span(h), "1 h");
  assert.equal(span(2 * d - 1), "47 h");
  assert.equal(span(2 * d), "2 d");
});

test("ago", () => {
  assert.equal(ago(before(30_000), now), "just now");
  assert.equal(ago(before(-5 * min), now), "just now"); // ahead of the clock
  assert.equal(ago(before(2 * min), now), "2 min ago");
  assert.equal(ago(before(6 * h + 59 * min), now), "6 h ago");
  assert.equal(ago(before(19 * d + 7 * h), now), "19 d ago");
  assert.equal(ago("", now), "");
});

test("created shows the local time and the age", () => {
  assert.equal(created("2026-11-08T09:44:10Z", now), "8 Nov 2026, 09:44 · 19 d ago");
  assert.equal(created("2026-11-27T16:29:40Z", now), "27 Nov 2026, 16:29 · just now");
  assert.equal(created("", now), "-");
});

test("expiry, as the workspace view words it", () => {
  assert.deepEqual(expiry("", now), { text: "no expiry", level: "", title: "" });
  assert.deepEqual(expiry(before(-6 * h), now), { text: "expires in 6 h", level: "soon", title: "27 Nov 2026, 22:30" });
  assert.equal(expiry(before(-3 * d), now).level, "");
  assert.equal(expiry(before(2 * d), now).text, "expired 2 d ago");
});

test("providerStatus, as the Overview words it", () => {
  assert.equal(providerStatus("", now).text, "Ready");
  assert.equal(providerStatus(before(-3 * d), now).text, "Ready");
  assert.deepEqual(providerStatus(before(-6 * h), now), { text: "Expires in 6 h", level: "soon", title: "27 Nov 2026, 22:30" });
  assert.equal(providerStatus(before(-24 * h), now).level, "");
  assert.deepEqual(providerStatus(before(h), now), { text: "Expired", level: "expired", title: "27 Nov 2026, 15:30" });
});

test("seen", () => {
  // now is 27 Nov 2026, 16:30 UTC.
  assert.equal(seen("2026-11-27T15:30:00Z", now), "15:30");
  assert.equal(seen("2026-11-27T00:00:00Z", now), "00:00");
  assert.equal(seen("2026-11-26T23:59:59Z", now), "yesterday");
  assert.equal(seen("2026-11-26T00:00:00Z", now), "yesterday");
  assert.equal(seen("2026-11-25T23:59:00Z", now), "25 Nov");
  assert.equal(seen("2025-12-31T12:00:00Z", now), "31 Dec 2025");
  assert.equal(seen("2026-11-27T23:59:00Z", now), "23:59"); // later today
  assert.equal(seen("2026-11-28T09:10:00Z", now), "28 Nov"); // a clock ahead
  assert.equal(seen("", now), "");
});

test("full", () => {
  assert.equal(full("2026-11-08T09:44:00Z"), "8 Nov 2026, 09:44");
  assert.equal(full(""), "");
});
