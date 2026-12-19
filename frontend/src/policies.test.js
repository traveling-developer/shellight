// Run by `npm test`; Node strips the types of policies.ts.
import assert from "node:assert/strict";
import test from "node:test";

import { lastRead, recordRead } from "./policies.ts";

// The key of sandbox default/webdev on the gateway shown, as keyOf makes
// it: the gateway, then workspace/name.
const k = "local https://127.0.0.1:8080 default/webdev";
const created = "2026-12-19T10:00:00Z";
const policy = (version) => ({ version, rules: [] });

test("a read shows under the key it was kept by", () => {
  const reads = {};
  recordRead(reads, k, created, policy(3), "");
  assert.deepEqual(lastRead(reads, k, created), { created, policy: policy(3), error: "" });
});

test("a failed read keeps the policy read before it", () => {
  const reads = {};
  recordRead(reads, k, created, policy(3), "");
  recordRead(reads, k, created, undefined, "Reading the policy failed: timeout.");
  assert.deepEqual(lastRead(reads, k, created), {
    created,
    policy: policy(3),
    error: "Reading the policy failed: timeout.",
  });
});

test("a sandbox created anew shows nothing of the one before", () => {
  const reads = {};
  recordRead(reads, k, created, policy(3), "");
  const anew = "2026-12-19T11:00:00Z";
  assert.equal(lastRead(reads, k, anew), undefined);
  recordRead(reads, k, anew, undefined, "Reading the policy failed: timeout.");
  assert.deepEqual(lastRead(reads, k, anew), { created: anew, policy: undefined, error: "Reading the policy failed: timeout." });
});
