// The lifecycle actions on sandboxes and what came of them, for every view
// that offers them.
import {
  Dashboard,
  type DashboardSandbox,
} from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";

export type Lifecycle = "Stop" | "Start" | "Restart";

type SandboxKey = Pick<DashboardSandbox, "workspace" | "name">;

// The gateway shown, name and endpoint as in Poll: the records below belong
// to a gateway, also for sandboxes of the same workspace and name.
let gateway = $state("");

// keyOf is the key of a sandbox of the gateway shown in the records below:
// the gateway, then workspace/name.
export const keyOf = (sb: SandboxKey) => `${gateway} ${sb.workspace}/${sb.name}`;

// ofShown says that key k belongs to the gateway shown.
const ofShown = (k: string) => k.startsWith(`${gateway} `);

// lifecycleGateway sets the gateway shown, e.g. on a switch. The records of
// the other gateway stay, for a switch back: an action running there is
// busy again then, and its outcome shows.
export function lifecycleGateway(gw: string) {
  gateway = gw;
}

// Per sandbox the lifecycle action that runs. A restart runs until the
// sandbox has stopped and its start is accepted. The action stays
// after a successful call, with the last poll round started before it
// returned, until a later round shows the new phase: the buttons still
// follow the old phase until then. Go passes on the round it asks for
// after the action even if nothing changed, so such a round always comes.
export const lifecycleBusy = $state<Record<string, { action: Lifecycle; round?: number }>>({});

// The text of the last failed lifecycle action, until the next click or
// until the sandbox changes: seen is the sandbox (seenAs) as the first
// poll round after round shows it. A failed restart may have left it in
// another phase than it had at the click, and may leave it in yet
// another one later, e.g. Stopped after a wait that timed out in
// Stopping: its text stays through any phase, until the sandbox is gone
// or created anew.
export const lifecycleFailed = $state<
  Record<string, { text: string; round: number; anyPhase: boolean; seen?: string }>
>({});

// seenAs tells a sandbox in another phase, or a new one of the same
// name, from sb; with anyPhase only the new one.
const seenAs = (sb: DashboardSandbox, anyPhase = false) => (anyPhase ? sb.created : `${sb.phase} ${sb.created}`);

const calls = {
  Stop: Dashboard.StopSandbox,
  Start: Dashboard.StartSandbox,
  Restart: Dashboard.RestartSandbox,
};

// lifecycle runs action on sb; round is the poll round shown. Busy until a
// poll round after the call shows the new phase; after a failed call the
// buttons come back at once. The result stays with the gateway of the
// click, also after a switch.
export async function lifecycle(action: Lifecycle, sb: SandboxKey, round: number) {
  const { workspace, name } = sb;
  const k = keyOf(sb);
  const anyPhase = action === "Restart";
  lifecycleBusy[k] = { action };
  delete lifecycleFailed[k];
  try {
    const res = await calls[action](workspace, name);
    if (res.error) {
      lifecycleFailed[k] = { text: res.error, round: res.round, anyPhase };
      delete lifecycleBusy[k];
    } else {
      lifecycleBusy[k] = { action, round: res.round };
    }
  } catch (err) {
    lifecycleFailed[k] = { text: `${action} failed: ${err}.`, round, anyPhase };
    delete lifecycleBusy[k];
  }
}

// settleLifecycle forgets the actions that poll round round, which shows
// sandboxes, has answered, and the failures of sandboxes that have changed
// phase (but for a failed restart), are gone or were created anew: the text
// is about the sandbox as it was. A round without sandboxes, e.g. of an
// unreachable gateway, says nothing about them and keeps the failures. The
// records of other gateways stay as they are.
export function settleLifecycle(sandboxes: DashboardSandbox[], round: number) {
  for (const [k, busy] of Object.entries(lifecycleBusy)) {
    if (ofShown(k) && busy.round !== undefined && round > busy.round) delete lifecycleBusy[k];
  }
  if (sandboxes.length === 0) return;
  const shown = new Map(sandboxes.map((sb) => [keyOf(sb), sb]));
  for (const [k, failed] of Object.entries(lifecycleFailed)) {
    if (!ofShown(k)) continue;
    const sb = shown.get(k);
    const seen = sb && seenAs(sb, failed.anyPhase);
    if (failed.seen === undefined) {
      if (round > failed.round && seen) failed.seen = seen;
      else if (round > failed.round) delete lifecycleFailed[k];
    } else if (seen !== failed.seen) {
      delete lifecycleFailed[k];
    }
  }
}
