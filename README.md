<h1 align="center">
  <img src="docs/logo.png" alt="" width="128"><br>
  shellight
</h1>

<p align="center">
  A desktop companion for <a href="https://github.com/ai-openshell/openshell">OpenShell</a>:
  menu bar, dashboard and notifications.<br>
  See your gateway and sandboxes at a glance and react to policy proposals,
  without leaving the <code>openshell</code> CLI behind.
</p>

<p align="center">
  <a href="https://shellight.menzel.sh"><b>shellight.menzel.sh</b></a>
</p>

<p align="center">
  <a href="https://github.com/traveling-developer/shellight/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/traveling-developer/shellight"></a>
  <img alt="Runs on macOS (Apple silicon) for now" src="https://img.shields.io/badge/runs%20on-macOS%20(Apple%20silicon)-lightgrey">
  <img alt="Status: beta" src="https://img.shields.io/badge/status-beta-yellow">
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/github/license/traveling-developer/shellight"></a>
</p>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-dark.png">
  <img alt="Dashboard with sandboxes grouped by workspace and the overview of one sandbox" src="docs/screenshots/overview-light.png">
</picture>

## Features

- **Menu bar:** gateway status, sandboxes with their phase, running port forwards.
- **Dashboard:** sandboxes grouped by workspace, updated live. Stop, start,
  restart, open port forwards and "Open shell" with one click.
- **Policy proposals:** grouped by destination; approve, reject with a note
  to the agent, revoke.
- **Logs and policy:** a sandbox's logs with line details and its effective
  policy.
- **Workspaces and gateway:** providers, provider profiles, credential
  expiry and gateway details.
- **Notifications:** new policy proposals and sandboxes that fail or disappear.

<table>
  <tr>
    <td width="50%">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/proposals-dark.png">
        <img alt="Policy proposals grouped by destination" src="docs/screenshots/proposals-light.png">
      </picture>
      <p align="center"><b>Policy proposals</b></p>
    </td>
    <td width="50%">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/logs-dark.png">
        <img alt="Sandbox logs" src="docs/screenshots/logs-light.png">
      </picture>
      <p align="center"><b>Logs</b></p>
    </td>
  </tr>
  <tr>
    <td width="50%">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/policy-dark.png">
        <img alt="Effective sandbox policy" src="docs/screenshots/policy-light.png">
      </picture>
      <p align="center"><b>Policy</b></p>
    </td>
    <td width="50%">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/workspace-dark.png">
        <img alt="Workspace with providers and provider profiles" src="docs/screenshots/workspace-light.png">
      </picture>
      <p align="center"><b>Workspace</b></p>
    </td>
  </tr>
</table>

## Install

Download the DMG of the
[latest release](https://github.com/traveling-developer/shellight/releases/latest)
(macOS 27, Apple silicon), open it and drag `shellight.app` onto
`Applications`.

shellight is not notarized by Apple yet. Allow the first start under System
Settings → Privacy & Security → "Open Anyway", or run:

```sh
xattr -d com.apple.quarantine /Applications/shellight.app
```

**Requires** an installed and configured `openshell` CLI, version 0.1.12;
shellight warns at start if another version is installed. It follows the
CLI's active gateway (auth mode mtls, plaintext or none). "Open shell" needs
Ghostty 1.3 or later.

## Privacy and how it works

- **Local only:** shellight talks only to the gateway your `openshell` CLI
  is set up for. No account, no cloud service, no telemetry.
- **Uses your CLI setup:** it reads the CLI's configuration (active gateway
  and its credentials) and runs the `openshell` CLI for port forwards and
  provider credentials. It shows the names of credentials, not their values.
- **Acts only when you click:** approving, rejecting or revoking a policy
  proposal, stopping, starting or restarting a sandbox and stopping a port
  forward always start from a click. Everything else only reads.
- **Open source:** you can review every line before you run it.

Found a security issue? See [SECURITY.md](SECURITY.md).

## Development

Everything builds inside the devcontainer:

```sh
task check   # lint and tests
task app     # build/bin/shellight.app, ad hoc signed
task dmg     # build/bin/shellight.dmg with that app
```

To release, add the notes in `docs/releases/X.Y.Z.md` on `main` and push the
tag `vX.Y.Z`; `.github/workflows/release.yml` does the rest.
Domain terms: [GLOSSARY.md](GLOSSARY.md), decisions: [docs/adr/](docs/adr/).

## Contributing

Bug reports, ideas and pull requests are welcome. Open an
[issue](https://github.com/traveling-developer/shellight/issues) first for
larger changes, so we can agree on the approach. Pull requests should pass
`task check`; please use the terms from [GLOSSARY.md](GLOSSARY.md).

## Spread the word

If shellight helps you, give it a ⭐ on GitHub and tell others who work
with OpenShell. A short post or a mention in your team goes a long way.

## License

[MIT](LICENSE)
