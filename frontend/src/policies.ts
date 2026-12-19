// The effective policies of sandboxes as last read, kept per sandbox key
// (keyOf) together with the created time of the sandbox they were read
// for: one created anew does not show the policy of the one before.

import type { DashboardPolicy } from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";

// PolicyRead is the last read of a sandbox's policy. error says why it
// failed, or is empty; policy is then the one read before it, undefined if
// there is none.
export type PolicyRead = { created: string; policy?: DashboardPolicy; error: string };

// lastRead returns the last read of the policy of the sandbox with key k
// and created time created, or undefined if there is none.
export function lastRead(reads: Record<string, PolicyRead>, k: string, created: string): PolicyRead | undefined {
  const r = reads[k];
  return r?.created === created ? r : undefined;
}

// recordRead keeps a read of the policy of the sandbox with key k and
// created time created: policy on success, else error, and the policy read
// before it stays.
export function recordRead(
  reads: Record<string, PolicyRead>,
  k: string,
  created: string,
  policy: DashboardPolicy | undefined,
  error: string,
) {
  if (error) policy = lastRead(reads, k, created)?.policy;
  reads[k] = { created, policy, error };
}
