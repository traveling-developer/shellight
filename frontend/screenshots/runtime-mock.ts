// A stand-in for @wailsio/runtime that answers the dashboard's bound calls
// with the fake data of fixtures.ts, for screenshots in a plain browser.
// vite.config.ts in this folder swaps it in; the app code stays as it is.

import dashboardSource from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/dashboard.ts?raw";
import { logLines, policies, selection, status } from "./fixtures";

// The method names of the bound calls by ID, read from the generated
// bindings, so a new ID after a rename needs no change here.
const methods = new Map<number, string>();
for (const m of dashboardSource.matchAll(/export function (\w+)\([^]*?\$Call\.ByID\((\d+)/g)) {
  methods.set(Number(m[2]), m[1]);
}

type Handler = (ev: { name: string; data: unknown }) => void;
const handlers = new Map<string, Set<Handler>>();

function emit(name: string, data: unknown) {
  for (const h of handlers.get(name) ?? []) h({ name, data });
}

const answers: Record<string, (...args: any[]) => unknown> = {
  Status: () => status,
  Selection: () => selection(),
  ShellProblem: () => "",
  SandboxPolicy: (workspace: string, name: string) =>
    policies[`${workspace}/${name}`] ?? { error: "No policy in the fake data." },
  FollowLogs: (_workspace: string, _name: string, stream: string) => {
    setTimeout(() => emit("dashboard:logs", { stream, error: "", lines: logLines(), cursor: "1" }), 0);
  },
  StopLogs: () => undefined,
};

export class CancellablePromise<T> extends Promise<T> {
  cancel() {}
}

export const Call = {
  ByID(id: number, ...args: unknown[]) {
    const name = methods.get(id) ?? `#${id}`;
    const answer = answers[name];
    if (!answer) return CancellablePromise.reject(new Error(`${name}: not in the screenshot mock`));
    return CancellablePromise.resolve(answer(...args));
  },
};

export const Events = {
  On(name: string, h: Handler) {
    if (!handlers.has(name)) handlers.set(name, new Set());
    handlers.get(name)!.add(h);
    return () => handlers.get(name)!.delete(h);
  },
};

export const Create = { Events: {} };
export const Browser = { OpenURL: async (_url: string) => {} };
export const Clipboard = { SetText: async (_text: string) => true };
