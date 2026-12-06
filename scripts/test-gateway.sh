#!/usr/bin/env bash
# Local OpenShell test gateway for development, running on the nested rootless
# Podman inside the devcontainer. Follows the Podman section of
# https://docs.nvidia.com/openshell/v0.1.11/how-it-works/gateways/container-deployment.md
#
# State, mTLS bundle and CLI config live in .dev/test-gateway (git ignored).
# A second gateway without TLS (auth mode plaintext) runs next to it, with its
# own state and CLI config in .dev/test-gateway-plaintext; it has no sandboxes.

set -euo pipefail

usage() {
  cat <<EOF
Usage: $0 <command>
  up       start Podman service and both gateways, register the CLI
  down     delete all sandboxes and remove both gateway containers
           (keeps .dev/test-gateway*; delete them for a full reset)
  propose  (re)create sandbox $PROPOSE_SANDBOX on the mTLS test gateway with two
           pending policy proposals (example.com:80, example.org:80) and the
           exposed service web (port 8000), using provider $PROPOSE_PROVIDER
  lifecycle
           (re)create sandbox $LIFECYCLE_SANDBOX on the mTLS test gateway for the live
           test that stops and starts it
  cli ...  run an openshell command against the mTLS test gateway
EOF
  exit 1
}

# quay.io/ai-openshell/gateway:0.1.11, multi-arch index digest (checked 2026-12-06)
GATEWAY_IMAGE="quay.io/ai-openshell/gateway:0.1.11@sha256:bd9d96fe8c9dd178028e74a99f9212fc00098123bae238a25d340ad9426b646e"
CONTAINER_NAME="shellight-test-gateway"
GATEWAY_NAME="shellight-test"
# Same port inside and outside: sandbox supervisors call back to 127.0.0.1:<port>.
PORT="17690"

DATA_DIR="$(cd "$(dirname "$0")/.." && pwd)/.dev/test-gateway"
TLS_DIR="$DATA_DIR/tls"
CLI_CONFIG="$DATA_DIR/cli-config"

PLAIN_CONTAINER_NAME="shellight-test-plaintext"
PLAIN_GATEWAY_NAME="shellight-test-plaintext"
PLAIN_PORT="17691"
PLAIN_DATA_DIR="$DATA_DIR-plaintext"
PLAIN_CLI_CONFIG="$PLAIN_DATA_DIR/cli-config"

PROPOSE_SANDBOX="proptest"
PROPOSE_PROVIDER="proptest-key"
LIFECYCLE_SANDBOX="lifetest"

log() { printf '==> %s\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

# openshell CLI with its own config dir, isolated from ~/.config/openshell.
os() {
  XDG_CONFIG_HOME="$CLI_CONFIG" \
  OPENSHELL_LOCAL_TLS_DIR="$TLS_DIR" \
  OPENSHELL_GATEWAY="$GATEWAY_NAME" \
    openshell "$@"
}

# openshell CLI against the plaintext gateway, with its own config dir.
os_plain() {
  XDG_CONFIG_HOME="$PLAIN_CLI_CONFIG" \
  OPENSHELL_GATEWAY="$PLAIN_GATEWAY_NAME" \
    openshell "$@"
}

# The gateway's Podman driver needs the Podman API socket. There is no
# systemd in the devcontainer, so run the service in the background.
ensure_podman_service() {
  PODMAN_SOCK="$(podman info --format '{{.Host.RemoteSocket.Path}}')"
  podman --url "unix://$PODMAN_SOCK" info >/dev/null 2>&1 && return
  log "starting Podman API service on $PODMAN_SOCK"
  mkdir -p "$(dirname "$PODMAN_SOCK")"
  nohup podman system service --time=0 "unix://$PODMAN_SOCK" >"$DATA_DIR/podman-service.log" 2>&1 &
  for _ in $(seq 20); do
    [ -S "$PODMAN_SOCK" ] && return
    sleep 0.5
  done
  cat "$DATA_DIR/podman-service.log" >&2
  die "Podman API service did not start"
}

generate_certs() {
  [ -f "$TLS_DIR/client/tls.crt" ] && return
  log "generating mTLS bundle in $TLS_DIR"
  podman run --rm \
    --userns=keep-id:uid=1000,gid=1000 \
    -v "$DATA_DIR:$DATA_DIR" \
    -e HOME="$DATA_DIR" \
    "$GATEWAY_IMAGE" \
    generate-certs --output-dir "$TLS_DIR"
}

# require_image <container> stops if the container was created from another
# gateway image: `podman start` would keep running the old gateway version.
require_image() {
  local img
  img="$(podman inspect --format '{{.ImageName}}' "$1")"
  [ "${img#*@}" = "${GATEWAY_IMAGE#*@}" ] ||
    die "$1 runs $img, not $GATEWAY_IMAGE; run '$0 down' first"
}

# run_mount <data dir> prints the podman option that puts the gateway's run
# directory on a tmpfs. From 0.1.11 the gateway launches the Podman driver
# as a subprocess and talks to it over a Unix socket in that directory; the
# chmod of the socket fails on the workspace mount of the devcontainer. The
# rest of the state directory stays in the data dir: Podman mounts files
# from it into the sandboxes. notmpcopyup: Podman would copy what the
# directory holds into the tmpfs, owned by root, and the gateway refuses a
# socket directory of another user.
run_mount() {
  local dir="$1/.local/state/openshell/run"
  mkdir -p "$dir"
  printf 'type=tmpfs,destination=%s,tmpfs-mode=0700,U=true,notmpcopyup' "$dir"
}

start_gateway() {
  if podman container exists "$CONTAINER_NAME"; then
    require_image "$CONTAINER_NAME"
    podman start "$CONTAINER_NAME" >/dev/null
    return
  fi
  log "starting $CONTAINER_NAME on 127.0.0.1:$PORT"
  podman run -d \
    --name "$CONTAINER_NAME" \
    --userns=keep-id:uid=1000,gid=1000 \
    -p "127.0.0.1:$PORT:$PORT" \
    -v "$DATA_DIR:$DATA_DIR" \
    -v "$PODMAN_SOCK:/var/run/podman.sock" \
    --mount "$(run_mount "$DATA_DIR")" \
    -e HOME="$DATA_DIR" \
    -e XDG_DATA_HOME="$DATA_DIR" \
    -e OPENSHELL_LOCAL_TLS_DIR="$TLS_DIR" \
    -e OPENSHELL_COMPUTE_DRIVER=podman \
    -e OPENSHELL_PODMAN_SOCKET=/var/run/podman.sock \
    -e "OPENSHELL_DB_URL=sqlite:$DATA_DIR/gateway.db" \
    "$GATEWAY_IMAGE" \
    --bind-address 0.0.0.0 --port "$PORT" >/dev/null
}

# The plaintext gateway needs no certificates; it only serves the live test
# for auth mode plaintext, so no sandbox runs on it.
start_plaintext_gateway() {
  if podman container exists "$PLAIN_CONTAINER_NAME"; then
    require_image "$PLAIN_CONTAINER_NAME"
    podman start "$PLAIN_CONTAINER_NAME" >/dev/null
    return
  fi
  # Without TLS there is no user authentication; the gateway refuses
  # requests unless that is allowed explicitly.
  cat >"$PLAIN_DATA_DIR/gateway.toml" <<'TOML'
[openshell]
version = 2

[openshell.gateway.auth]
allow_unauthenticated_users = true
TOML
  log "starting $PLAIN_CONTAINER_NAME on 127.0.0.1:$PLAIN_PORT (no TLS)"
  podman run -d \
    --name "$PLAIN_CONTAINER_NAME" \
    --userns=keep-id:uid=1000,gid=1000 \
    -p "127.0.0.1:$PLAIN_PORT:$PLAIN_PORT" \
    -v "$PLAIN_DATA_DIR:$PLAIN_DATA_DIR" \
    -v "$PODMAN_SOCK:/var/run/podman.sock" \
    --mount "$(run_mount "$PLAIN_DATA_DIR")" \
    -e HOME="$PLAIN_DATA_DIR" \
    -e XDG_DATA_HOME="$PLAIN_DATA_DIR" \
    -e OPENSHELL_COMPUTE_DRIVER=podman \
    -e OPENSHELL_PODMAN_SOCKET=/var/run/podman.sock \
    -e "OPENSHELL_DB_URL=sqlite:$PLAIN_DATA_DIR/gateway.db" \
    "$GATEWAY_IMAGE" \
    --config "$PLAIN_DATA_DIR/gateway.toml" \
    --bind-address 0.0.0.0 --port "$PLAIN_PORT" --disable-tls >/dev/null
}

register_cli() {
  [ -f "$CLI_CONFIG/openshell/gateways/$GATEWAY_NAME/metadata.json" ] && return
  log "registering $GATEWAY_NAME in $CLI_CONFIG"
  mkdir -p "$CLI_CONFIG"
  os gateway add "https://127.0.0.1:$PORT" --local --name "$GATEWAY_NAME"
}

register_plaintext_cli() {
  [ -f "$PLAIN_CLI_CONFIG/openshell/gateways/$PLAIN_GATEWAY_NAME/metadata.json" ] && return
  log "registering $PLAIN_GATEWAY_NAME in $PLAIN_CLI_CONFIG"
  mkdir -p "$PLAIN_CLI_CONFIG"
  # An http:// endpoint registers with auth mode plaintext.
  os_plain gateway add "http://127.0.0.1:$PLAIN_PORT" --local --name "$PLAIN_GATEWAY_NAME"
}

# wait_healthy <cli function> <container>
wait_healthy() {
  log "waiting for $2"
  for _ in $(seq 30); do
    # `sandbox list` needs a working connection; `status` may exit 0 while disconnected.
    if "$1" sandbox list >/dev/null 2>&1; then
      "$1" status
      return
    fi
    sleep 2
  done
  podman logs --tail 50 "$2" >&2 || true
  die "$2 did not become healthy within 60 s"
}

cmd_up() {
  [ -c /dev/net/tun ] || die "/dev/net/tun missing (see runArgs in devcontainer.json)"
  mkdir -p "$DATA_DIR" "$PLAIN_DATA_DIR"
  ensure_podman_service
  generate_certs
  start_gateway
  start_plaintext_gateway
  register_cli
  register_plaintext_cli
  wait_healthy os "$CONTAINER_NAME"
  wait_healthy os_plain "$PLAIN_CONTAINER_NAME"
}

cmd_down() {
  if podman container exists "$CONTAINER_NAME"; then
    # Sandbox containers outlive the gateway container, so delete them first
    # and wait until the gateway has cleaned them up.
    log "deleting all sandboxes"
    os sandbox delete --all >/dev/null || true
    for _ in $(seq 30); do
      os sandbox list -o json 2>/dev/null | jq -e '.sandboxes | length == 0' >/dev/null && break
      sleep 1
    done
    log "removing $CONTAINER_NAME"
    podman rm -f "$CONTAINER_NAME" >/dev/null
  fi
  if podman container exists "$PLAIN_CONTAINER_NAME"; then
    log "removing $PLAIN_CONTAINER_NAME"
    podman rm -f "$PLAIN_CONTAINER_NAME" >/dev/null
  fi
}

# recreate_provider (re)creates provider $PROPOSE_PROVIDER with a dummy
# credential, and its profile proptest, which has no endpoints. Both are
# made anew, so one left over with another type or credential is not
# reused. Call it while no sandbox uses the provider.
recreate_provider() {
  if os provider get "$PROPOSE_PROVIDER" >/dev/null 2>&1; then
    log "deleting provider $PROPOSE_PROVIDER"
    os provider delete "$PROPOSE_PROVIDER" >/dev/null
  fi
  if os profile describe proptest >/dev/null 2>&1; then
    log "deleting provider profile proptest"
    os profile delete proptest >/dev/null
  fi
  log "importing provider profile proptest"
  # The CLI tells the format by the file name's suffix.
  local dir profile
  dir="$(mktemp -d)"
  profile="$dir/proptest.yaml"
  cat >"$profile" <<'YAML'
id: proptest
display_name: proptest
description: shellight test profile with a dummy credential and no endpoints
category: other
credentials:
  - name: token
    description: dummy token
    env_vars:
      - PROPTEST_TOKEN
    required: true
endpoints: []
binaries: []
YAML
  # set -e would leave the directory behind on a failed import.
  if ! os profile import --file "$profile" >/dev/null; then
    rm -rf "$dir"
    die "importing provider profile proptest failed"
  fi
  rm -rf "$dir"
  log "creating provider $PROPOSE_PROVIDER"
  os provider create --name "$PROPOSE_PROVIDER" --type proptest \
    --credential PROPTEST_TOKEN=dummy >/dev/null
}

# Approving or rejecting a policy proposal uses it up, so this makes fresh
# ones: the sandbox's policy blocks both hosts, and the gateway turns the
# denials into proposals. The default image has neither curl nor python, so
# bash connects through /dev/tcp. The sandbox keeps running, so it loads an
# approved rule and its policy version goes up. The sandbox uses provider
# $PROPOSE_PROVIDER, which holds a dummy credential.
cmd_propose() {
  if os sandbox get "$PROPOSE_SANDBOX" >/dev/null 2>&1; then
    log "deleting sandbox $PROPOSE_SANDBOX"
    os sandbox delete "$PROPOSE_SANDBOX" >/dev/null
    for _ in $(seq 30); do
      os sandbox get "$PROPOSE_SANDBOX" >/dev/null 2>&1 || break
      sleep 1
    done
    # The provider cannot be deleted while the sandbox still uses it.
    if os sandbox get "$PROPOSE_SANDBOX" >/dev/null 2>&1; then
      die "sandbox $PROPOSE_SANDBOX not deleted within 30 s; try again"
    fi
  fi
  recreate_provider
  log "creating sandbox $PROPOSE_SANDBOX"
  os sandbox create --name "$PROPOSE_SANDBOX" --detach --no-tty --no-auto-providers \
    --provider "$PROPOSE_PROVIDER" -- \
    bash -c 'for h in example.com example.org; do
               timeout 5 bash -c "exec 3<>/dev/tcp/$h/80" 2>/dev/null
             done
             exec sleep infinity' >/dev/null
  log "waiting for two pending policy proposals"
  for _ in $(seq 40); do
    if [ "$(os rule get "$PROPOSE_SANDBOX" --status pending 2>/dev/null | grep -c '^ *Chunk:')" -ge 2 ]; then
      os rule get "$PROPOSE_SANDBOX" --status pending
      log "exposing service web"
      os service expose "$PROPOSE_SANDBOX" 8000 web
      return
    fi
    sleep 3
  done
  die "no two pending policy proposals in $PROPOSE_SANDBOX within 120 s"
}

# The live test stops and starts this sandbox; it has its own, so that
# sandbox $PROPOSE_SANDBOX keeps its pending policy proposals.
cmd_lifecycle() {
  if os sandbox get "$LIFECYCLE_SANDBOX" >/dev/null 2>&1; then
    log "deleting sandbox $LIFECYCLE_SANDBOX"
    os sandbox delete "$LIFECYCLE_SANDBOX" >/dev/null
    for _ in $(seq 30); do
      os sandbox get "$LIFECYCLE_SANDBOX" >/dev/null 2>&1 || break
      sleep 1
    done
    if os sandbox get "$LIFECYCLE_SANDBOX" >/dev/null 2>&1; then
      die "sandbox $LIFECYCLE_SANDBOX not deleted within 30 s; try again"
    fi
  fi
  log "creating sandbox $LIFECYCLE_SANDBOX"
  os sandbox create --name "$LIFECYCLE_SANDBOX" --detach --no-tty --no-auto-providers -- \
    sleep infinity >/dev/null
  log "waiting for sandbox $LIFECYCLE_SANDBOX to be Ready"
  for _ in $(seq 40); do
    if os sandbox list -o json 2>/dev/null |
      jq -e --arg n "$LIFECYCLE_SANDBOX" '.sandboxes[] | select(.name == $n and .phase == "Ready")' >/dev/null; then
      return
    fi
    sleep 3
  done
  die "sandbox $LIFECYCLE_SANDBOX not Ready within 120 s"
}

case "${1:-}" in
  up) cmd_up ;;
  down) cmd_down ;;
  propose) cmd_propose ;;
  lifecycle) cmd_lifecycle ;;
  cli) shift; os "$@" ;;
  *) usage ;;
esac
