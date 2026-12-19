# shellight

A menu bar companion for [OpenShell](https://github.com/ai-openshell/openshell):
see your gateway and sandboxes at a glance, get notified about policy
proposals and react to them, without replacing the `openshell` CLI.

**Status:** early development, macOS (Apple silicon) only.

## What it does

- **Menu bar:** gateway status, sandboxes with their phase, running port
  forwards.
- **Dashboard:** a window with the sandboxes grouped by workspace, updated
  live. Per sandbox: details, port forwards (open, stop), providers, stop,
  start and restart, its logs and read-only policy, and "Open shell".
  Policy proposals are grouped by destination: approve, reject with a note
  to the agent, revoke. Workspaces list their providers, provider profiles
  and credential expiry; the gateway has its own details.
- **Notifications:** new policy proposals, bundled per sandbox, and
  sandboxes that fail or disappear.
- **Planned:** start at login, a glyph colour for light menu bars, suspend
  and resume.

## Install

Download the zip of the latest
[release](https://github.com/traveling-developer/shellight/releases/latest)
(macOS 27, Apple silicon), unzip it and move `shellight.app` to
`/Applications`.

shellight is not notarized by Apple yet, so macOS blocks the first start.
Open it once, close the warning, then allow it under System Settings →
Privacy & Security → "Open Anyway". Or run:

```sh
xattr -d com.apple.quarantine /Applications/shellight.app
```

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

## Release

Write the release notes in `docs/releases/X.Y.Z.md` and bring them to
`main`, then push the tag `vX.Y.Z` on `main`. The workflow
`.github/workflows/release.yml` builds in the devcontainer image, runs
`task check` and publishes the release with the zipped app.

## Docs

- [GLOSSARY.md](GLOSSARY.md): domain terms
- [docs/adr/](docs/adr/): architecture decisions
