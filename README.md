# shellight

A menu bar companion for [OpenShell](https://github.com/ai-openshell/openshell):
see your gateway and sandboxes at a glance, get notified about policy
proposals and react to them, without replacing the `openshell` CLI.

**Status:** early development, macOS (Apple silicon) only.

## What it does

- **Menu bar:** gateway status, sandboxes with their phase, running port
  forwards.
- **Dashboard:** a window with the sandboxes grouped by workspace, updated
  live. Per sandbox: details, port forwards (open, stop), services,
  providers, policy proposals to approve or reject, and "Open shell".
  Workspaces list their providers and credential expiry.
- **Planned for 0.1.0:** stop, start and restart a sandbox; policy
  proposals grouped by destination with reject notes and revoke; the
  sandbox's logs and its read-only policy; gateway details; settings
  (terminal, glyph colour, start at login); notifications for sandboxes that
  fail or disappear; gateway restart.
- **Notifications:** new policy proposals, bundled per sandbox.

## Requirements

An installed and configured `openshell` CLI, version 0.1.11 or newer
("Open shell" needs its SSH host key verification). shellight always
follows the CLI's active gateway (auth mode mtls, plaintext or none).

## Build

Everything builds inside the devcontainer:

```sh
task check   # go vet, tests and frontend type check
task app     # build/bin/shellight.app with the frontend, ad hoc signed
```

## Docs

- [GLOSSARY.md](GLOSSARY.md): domain terms
- [docs/adr/](docs/adr/): architecture decisions
