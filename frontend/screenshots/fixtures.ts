// Fake data for the screenshots: one gateway, two workspaces, sandboxes in
// several phases, policy proposals, logs and policies. All names are made
// up. Times are relative to now, so "2 min ago" stays true.

import type {
  DashboardDecided,
  DashboardLogLine,
  DashboardPolicy,
  DashboardProposal,
  DashboardStatus,
  Selection,
} from "../bindings/github.com/traveling-developer/shellight/cmd/shellight/index.js";

const now = Date.now();
const ago = (minutes: number) => new Date(now - minutes * 60_000).toISOString();
const inDays = (days: number) => new Date(now + days * 86_400_000).toISOString();

function proposal(p: Partial<DashboardProposal> & Pick<DashboardProposal, "id" | "ruleName" | "binary">): DashboardProposal {
  return {
    endpoints: [],
    created: ago(3),
    hits: 1,
    firstSeen: ago(3),
    lastSeen: ago(1),
    confidence: 0,
    rationale: "",
    securityNotes: "",
    applicationError: "",
    reviewLabel: "",
    reviewDetail: "",
    reviewToken: `token-${p.id}`,
    ...p,
  };
}

function endpoint(hostPort: string, layer = "L4", allow: string[] = []) {
  return { hostPort, layer, transportOnly: layer === "L4", path: "", allow, deny: null };
}

function decided(d: Partial<DashboardDecided> & Pick<DashboardDecided, "id" | "ruleName" | "destination" | "binary">): DashboardDecided {
  return { approved: true, decidedAt: ago(40), label: "", note: "", blocked: false, reviewToken: `token-${d.id}`, ...d };
}

const frontendProposals: DashboardProposal[] = [
  proposal({
    id: "p-101",
    ruleName: "allow_api_github_com_443",
    binary: "/usr/bin/git",
    endpoints: [endpoint("api.github.com:443", "L7 REST · read-only", ["GET /repos/**"])],
    hits: 14,
    created: ago(6),
    firstSeen: ago(6),
    lastSeen: ago(0.5),
    confidence: 92,
    rationale: "git fetches pull request metadata to rebase the feature branch.",
  }),
  proposal({
    id: "p-102",
    ruleName: "allow_fonts_googleapis_com_443",
    binary: "/usr/local/bin/node",
    endpoints: [endpoint("fonts.googleapis.com:443")],
    hits: 6,
    created: ago(4),
    firstSeen: ago(4),
    lastSeen: ago(2),
    confidence: 78,
    rationale: "The Vite dev server loads web fonts for the storybook preview.",
  }),
  proposal({
    id: "p-103",
    ruleName: "allow_o4508_ingest_sentry_io_443",
    binary: "/usr/local/bin/node",
    endpoints: [endpoint("o4508.ingest.sentry.io:443")],
    hits: 3,
    created: ago(2),
    firstSeen: ago(2),
    lastSeen: ago(1),
    confidence: 41,
    rationale: "The test run reports errors to Sentry.",
    securityNotes: "Sends stack traces, which may contain source paths, to a third party.",
    reviewLabel: "review required",
    reviewDetail: "review required: destination outside the workspace's allow list",
  }),
  proposal({
    id: "p-104",
    ruleName: "allow_cdn_jsdelivr_net_443",
    binary: "/usr/bin/curl",
    endpoints: [endpoint("cdn.jsdelivr.net:443")],
    hits: 1,
    created: ago(1),
    firstSeen: ago(1),
    lastSeen: ago(1),
    confidence: 65,
  }),
];

export const status: DashboardStatus = {
  gateway: {
    name: "lighthouse",
    health: "Healthy",
    healthState: "ok",
    type: "local",
    source: "user",
    version: "0.1.12",
    authMode: "mTLS",
    sdkVersion: "0.1.12",
    untested: false,
  },
  problem: "",
  hint: "",
  endpoint: "https://127.0.0.1:8443",
  detail: "",
  round: 42,
  versionHint: "",
  forwardErr: "",
  providerErr: "",
  workspaces: [
    {
      name: "reef",
      sandboxes: [
        {
          name: "octopus",
          workspace: "reef",
          phase: "Ready",
          state: "ok",
          reason: "",
          exitCode: null,
          canStop: true,
          canStart: false,
          image: "ghcr.io/example/sandbox-node:22",
          created: ago(185),
          policyVersion: 7,
          forwards: [
            { hostPort: "localhost:5173", url: "http://localhost:5173", port: 5173 },
            { hostPort: "localhost:6006", url: "http://localhost:6006", port: 6006 },
          ],
          proposals: frontendProposals,
          decided: [
            decided({ id: "d-201", ruleName: "allow_registry_npmjs_org_443", destination: "registry.npmjs.org:443", binary: "/usr/local/bin/node", decidedAt: ago(95), label: "auto-approved" }),
            decided({ id: "d-202", ruleName: "allow_telemetry_example_net_443", destination: "telemetry.example.net:443", binary: "/usr/local/bin/node", approved: false, decidedAt: ago(70), note: "No telemetry from the sandbox, please disable it in the config." }),
            decided({ id: "d-203", ruleName: "allow_github_com_443", destination: "github.com:443", binary: "/usr/bin/git", decidedAt: ago(150), label: "reviewed" }),
          ],
          proposalErr: "",
          providers: ["anthropic", "github"],
        },
        {
          name: "nautilus",
          workspace: "reef",
          phase: "Ready",
          state: "ok",
          reason: "",
          exitCode: null,
          canStop: true,
          canStart: false,
          image: "ghcr.io/example/sandbox-go:1.26",
          created: ago(1440),
          policyVersion: 3,
          forwards: [{ hostPort: "localhost:8080", url: "http://localhost:8080", port: 8080 }],
          proposals: [
            proposal({
              id: "p-301",
              ruleName: "allow_proxy_golang_org_443",
              binary: "/usr/local/go/bin/go",
              endpoints: [endpoint("proxy.golang.org:443")],
              hits: 9,
              confidence: 88,
              rationale: "go mod download fetches new module versions.",
            }),
          ],
          decided: [],
          proposalErr: "",
          providers: ["openai", "github"],
        },
        {
          name: "hermit-crab",
          workspace: "reef",
          phase: "Stopped",
          state: "stopped",
          reason: "",
          exitCode: 0,
          canStop: false,
          canStart: true,
          image: "ghcr.io/example/sandbox-node:22",
          created: ago(4320),
          policyVersion: 2,
          forwards: [],
          proposals: [],
          decided: [],
          proposalErr: "",
          providers: ["anthropic"],
        },
      ],
      providers: [
        {
          name: "anthropic",
          profile: "anthropic",
          profileErr: "",
          category: "inference",
          credentials: "1/1 required",
          credentialKeys: "1 key",
          credentialErr: "",
          endpoints: "1 endpoint",
          binaries: "2 binaries · inference",
          expiresAt: "",
        },
        {
          name: "github",
          profile: "github",
          profileErr: "",
          category: "source control",
          credentials: "1/1 required",
          credentialKeys: "1 key",
          credentialErr: "",
          endpoints: "3 endpoints",
          binaries: "2 binaries",
          expiresAt: inDays(12),
        },
        {
          name: "openai",
          profile: "openai",
          profileErr: "",
          category: "inference",
          credentials: "1/1 required",
          credentialKeys: "2 keys",
          credentialErr: "",
          endpoints: "1 endpoint",
          binaries: "1 binary · inference",
          expiresAt: "",
        },
      ],
    },
    {
      name: "deep-sea",
      sandboxes: [
        {
          name: "hatchling",
          workspace: "deep-sea",
          phase: "Provisioning",
          state: "busy",
          reason: "Pulling image",
          exitCode: null,
          canStop: true,
          canStart: false,
          image: "ghcr.io/example/sandbox-python:3.14",
          created: ago(1),
          policyVersion: 1,
          forwards: [],
          proposals: [],
          decided: [],
          proposalErr: "",
          providers: [],
        },
        {
          name: "pufferfish",
          workspace: "deep-sea",
          phase: "Error",
          state: "error",
          reason: "Container exited: OOMKilled",
          exitCode: 137,
          canStop: false,
          canStart: true,
          image: "ghcr.io/example/sandbox-python:3.14",
          created: ago(600),
          policyVersion: 4,
          forwards: [],
          proposals: [],
          decided: [],
          proposalErr: "",
          providers: ["anthropic"],
        },
      ],
      providers: [
        {
          name: "anthropic",
          profile: "anthropic",
          profileErr: "",
          category: "inference",
          credentials: "1/1 required",
          credentialKeys: "1 key",
          credentialErr: "",
          endpoints: "1 endpoint",
          binaries: "2 binaries · inference",
          expiresAt: inDays(3),
        },
      ],
    },
  ],
};

const basePolicy = {
  error: "",
  global: false,
  pending: false,
  cedar: false,
  readOnly: ["/etc", "/lib", "/usr"],
  readWrite: ["/sandbox", "/tmp"],
};

export const policies: Record<string, DashboardPolicy> = {
  "reef/octopus": {
    ...basePolicy,
    version: 7,
    lastChange: ago(95),
    rules: [
      { name: "allow_github_com_443", origin: "proposal", provider: "", endpoints: [{ hostPort: "github.com:443", layer: "L4" }], binaries: ["/usr/bin/git"] },
      { name: "allow_registry_npmjs_org_443", origin: "proposal", provider: "", endpoints: [{ hostPort: "registry.npmjs.org:443", layer: "L4" }], binaries: ["/usr/local/bin/node"] },
      { name: "anthropic", origin: "provider", provider: "anthropic", endpoints: [{ hostPort: "api.anthropic.com:443", layer: "L7 REST · POST /v1/messages" }], binaries: ["/usr/local/bin/claude", "/usr/local/bin/node"] },
      {
        name: "github",
        origin: "provider",
        provider: "github",
        endpoints: [
          { hostPort: "api.github.com:443", layer: "L7 REST · read-only" },
          { hostPort: "codeload.github.com:443", layer: "L4" },
          { hostPort: "objects.githubusercontent.com:443", layer: "L4" },
        ],
        binaries: ["/usr/bin/git", "/usr/bin/gh"],
      },
      { name: "pypi", origin: "initial", provider: "", endpoints: [{ hostPort: "pypi.org:443", layer: "L4" }, { hostPort: "files.pythonhosted.org:443", layer: "L4" }], binaries: ["/usr/bin/pip"] },
    ],
  },
  "reef/nautilus": {
    ...basePolicy,
    version: 3,
    lastChange: ago(1400),
    rules: [
      { name: "openai", origin: "provider", provider: "openai", endpoints: [{ hostPort: "api.openai.com:443", layer: "L7 REST · POST /v1/responses" }], binaries: ["/usr/local/bin/codex"] },
    ],
  },
};

// selection reads the sandbox and tab to open from the page URL:
// ?sandbox=reef/octopus&tab=proposals.
export function selection(): Selection | null {
  const q = new URLSearchParams(location.search);
  const [workspace, name] = (q.get("sandbox") ?? "").split("/");
  return workspace && name ? { workspace, name, tab: q.get("tab") ?? "overview" } : null;
}

export function logLines(): DashboardLogLine[] {
  const raw: [number, string, string, string, string, Record<string, string>?][] = [
    [600, "gateway", "INFO", "openshell_server::sandbox", "Sandbox ready", { sandbox: "octopus" }],
    [590, "sandbox", "OCSF", "ocsf", "PROC:LAUNCH [INFO] claude(41)"],
    [560, "sandbox", "OCSF", "ocsf", "NET:OPEN [INFO] ALLOWED claude(41) -> api.anthropic.com:443 [policy:anthropic engine:opa]"],
    [540, "sandbox", "OCSF", "ocsf", "HTTP:POST [INFO] ALLOWED claude(41) -> POST https://api.anthropic.com/v1/messages [policy:anthropic engine:opa]"],
    [480, "sandbox", "OCSF", "ocsf", "NET:OPEN [INFO] ALLOWED node(88) -> registry.npmjs.org:443 [policy:allow_registry_npmjs_org_443 engine:opa]"],
    [420, "sandbox", "INFO", "openshell_sandbox::proxy", "Proxy connection established", { host: "registry.npmjs.org", port: "443" }],
    [360, "sandbox", "OCSF", "ocsf", "NET:OPEN [MED] DENIED git(112) -> api.github.com:443 [policy:- engine:opa] [reason:no matching network policy]"],
    [355, "sandbox", "INFO", "openshell_sandbox::denial", "Recorded denial", { host: "api.github.com", binary: "/usr/bin/git" }],
    [300, "sandbox", "OCSF", "ocsf", "NET:OPEN [INFO] ALLOWED git(112) -> github.com:443 [policy:allow_github_com_443 engine:opa]"],
    [260, "sandbox", "OCSF", "ocsf", "NET:OPEN [MED] DENIED node(88) -> fonts.googleapis.com:443 [policy:- engine:opa] [reason:no matching network policy]"],
    [240, "gateway", "INFO", "openshell_server::draft", "Flushed proposals", { proposals: "2" }],
    [200, "sandbox", "OCSF", "ocsf", "HTTP:GET [INFO] ALLOWED claude(41) -> GET https://api.anthropic.com/v1/models [policy:anthropic engine:opa]"],
    [170, "sandbox", "WARN", "openshell_sandbox::proxy", "Upstream slow to respond", { host: "api.anthropic.com", elapsed_ms: "2140" }],
    [150, "sandbox", "OCSF", "ocsf", "NET:OPEN [MED] DENIED node(203) -> o4508.ingest.sentry.io:443 [policy:- engine:opa] [reason:no matching network policy]"],
    [120, "sandbox", "OCSF", "ocsf", "NET:OPEN [INFO] ALLOWED node(203) -> registry.npmjs.org:443 [policy:allow_registry_npmjs_org_443 engine:opa]"],
    [90, "gateway", "INFO", "openshell_server::draft", "Flushed proposals", { proposals: "1" }],
    [70, "sandbox", "OCSF", "ocsf", "NET:OPEN [MED] DENIED curl(244) -> cdn.jsdelivr.net:443 [policy:- engine:opa] [reason:no matching network policy]"],
    [45, "sandbox", "OCSF", "ocsf", "HTTP:POST [INFO] ALLOWED claude(41) -> POST https://api.anthropic.com/v1/messages [policy:anthropic engine:opa]"],
    [30, "sandbox", "OCSF", "ocsf", "NET:OPEN [MED] DENIED git(301) -> api.github.com:443 [policy:- engine:opa] [reason:no matching network policy]"],
    [12, "sandbox", "INFO", "openshell_sandbox::proxy", "Proxy connection closed", { host: "api.anthropic.com", bytes: "48213" }],
    [4, "sandbox", "OCSF", "ocsf", "HTTP:POST [INFO] ALLOWED claude(41) -> POST https://api.anthropic.com/v1/messages [policy:anthropic engine:opa]"],
  ];
  return raw.map(([secondsAgo, source, level, target, message, fields]) => ({
    notice: false,
    time: new Date(now - secondsAgo * 1000).toISOString(),
    source,
    level,
    target,
    message,
    fields: fields ? Object.entries(fields).map(([key, value]) => ({ key, value })) : null,
  }));
}
