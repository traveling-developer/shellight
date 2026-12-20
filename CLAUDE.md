# shellight

A macOS menu bar companion for the OpenShell CLI (Go, Wails v3). Product
scope and terms: `GLOSSARY.md`, `docs/adr/`. Use the glossary's terms in code
and docs (e.g. "policy proposal", not "denial", for a pending draft chunk).

- The name is always lowercase: `shellight`, also in the bundle name, UI and docs.
- Code, comments, docs and commit messages in English; talk to the user in German.

## Workflow

- Work from the tickets in `.scratch/mvp/issues/`, one at a time. Start a
  ticket only when all its "Blocked by" tickets are done; set its status to
  `done` after the user has committed it.
- Before coding a step, list the data, fields and behaviour you think it needs
  and ask the user; build only the agreed minimum. `tmp_old/` (old spike) is
  background, not a template.
- Before proposing that list, check how `openshell term` (crate
  `crates/openshell-tui` in `ai-openshell/openshell`, formerly
  `NVIDIA/OpenShell`, at the tag of the SDK
  version in `go.mod`; the SDK `github.com/ai-openshell/sdk-go` and core
  release in lockstep)
  does the same thing: which fields and RPCs it uses, which states and checks
  it handles. Name what it does differently and whether we should follow it.
- Never run `git commit`. End each step with the files staged, a proposed
  commit message and a suggestion for the next step; the user commits.
- Ask before adding any Go or npm dependency.

## Safety

- Write actions (approve/reject, stop forward, restart, …) only against the
  test gateway in the devcontainer, never against a real gateway.
- Never open the real CLI config (`~/.config/openshell`); development uses the
  test config under `.dev/test-gateway/`.
- Never log process command lines: the ssh argv of port forwards started
  against an older gateway (no tokenless SSH) carries a session token.

## Build and test

Everything runs inside the devcontainer; nothing runs on the Mac except the
built app.

- `task lint`: gofmt, `go mod tidy -diff`, go vet and the frontend type
  check (`svelte-check`)
- `task test`: all Go and frontend tests
- `task check`: `task lint`, then `task test`; CI (`.github/workflows/ci.yml`)
  runs lint, test and `task dmg` as separate steps on every push to main
  and every pull request against main (also Dependabot's, `.github/dependabot.yml`)
- `task app`: build the frontend (`frontend/`, Svelte), then cross build and
  ad hoc sign `build/bin/shellight.app` (darwin/arm64)
- `task dmg`: `task app`, then pack the app into `build/bin/shellight.dmg`
  (`scripts/dmg.sh`, tools from the Dockerfile's `dmg-tools` stage); the
  release asset is this DMG
- `scripts/test-gateway.sh up | down | propose | lifecycle | cli <openshell args>`:
  local test gateway (mTLS) on nested Podman. `propose` (re)creates sandbox
  `proptest` with two pending policy proposals; approve and reject use them
  up. `lifecycle` (re)creates sandbox `lifetest`, which the live test stops
  and starts. `up` also starts a second gateway without TLS (auth mode plaintext, no
  sandboxes, config under `.dev/test-gateway-plaintext/`)
- `SHELLIGHT_LIVE=1 go test ./internal/gateway -run Live -v`: live tests
  against both test gateways; they need a pending proposal (`propose`) and
  never approve or reject one for real; the stop/start test is skipped
  without `lifetest` (`lifecycle`), the shell test without a Ready sandbox
  (`propose`); it pins the host key under
  `.dev/test-gateway/cli-config/openshell/known_hosts/`
- `task site`: assemble the landing page (`site/` plus `docs/screenshots`
  and `docs/logo.png`) into `build/site/`; `task site:serve` serves it on
  port 8000. `.github/workflows/pages.yml` deploys it to GitHub Pages
  (shellight.menzel.sh) on push to main. Keep its texts in line with the
  README and the release notes, and its JSON-LD with the visible FAQ
- OpenShell upgrade: the SDK in `go.mod`, `OPENSHELL_VERSION` and its
  checksums in `.devcontainer/Dockerfile` and `GATEWAY_IMAGE` (with digest) in
  `scripts/test-gateway.sh` move together; then `down`, `up`, `propose`. `up`
  refuses a gateway container from another image. The required CLI version
  ("openshell CLI 0.1.x or newer") moves with them: README, `site/index.html`
  (visible text and JSON-LD) and `site/llms.txt`

Host check: the user quits the running shellight, double-clicks
`build/bin/shellight.app` on the Mac and reports back. The menu shows the
build ID, so say which build to expect.
