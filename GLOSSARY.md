# shellight

shellight is a desktop companion to the OpenShell CLI: it shows what
the active gateway and its sandboxes are doing and lets the user react,
without replacing the CLI.

## Language

**Active gateway**:
The OpenShell gateway the openshell CLI currently points at; shellight always
follows it and never picks a gateway of its own.
_Avoid_: current gateway, selected gateway, server

**Workspace**:
A named group on a gateway that holds sandboxes and providers.
_Avoid_: namespace, project

**Sandbox**:
An isolated environment on the gateway in which an agent runs under a policy.
_Avoid_: container, VM, box

**Gateway health**:
How the active gateway rates its own state: healthy, degraded or unhealthy;
unknown while it cannot be asked.
_Avoid_: status, reachability

**Provider**:
An external service (source control, inference, …) registered with its
credentials in a workspace; sandboxes refer to providers by name.
_Avoid_: credential, integration, account

**Provider profile**:
The description of a kind of provider: its display name, category, the
credentials it requires and the network access it brings into a sandbox's
policy.
_Avoid_: provider type, template

**Dashboard**:
shellight's window with the details of every sandbox and the actions on them;
the menu bar shows only the essentials.
_Avoid_: main window, detail window, UI

**Port forward**:
A local port that the openshell CLI tunnels into a sandbox; it belongs to the
CLI, not to the gateway.
_Avoid_: tunnel, service

**Policy proposal**:
A pending entry in a sandbox's policy draft inbox that suggests allowing
something the sandbox's policy blocked; the user approves or rejects it.
_Avoid_: denial, draft chunk, request

**Destination**:
The host and port a policy proposal wants to reach; proposals for the same
destination are reviewed together.
_Avoid_: endpoint, target, host

**Network rule**:
A named entry in a sandbox's policy that lets given binaries reach given
destinations, at connection level or limited to certain requests.
_Avoid_: allow rule, firewall rule

**Denial**:
A single connection or action that a sandbox's policy blocked, as an event at
a point in time.
_Avoid_: block, violation, policy proposal

**Decided proposal**:
A policy proposal the user (or the gateway in auto mode) has approved or
rejected; it stays in the draft inbox and can be decided again.
_Avoid_: history, past proposal

**Revoke**:
Rejecting an already approved policy proposal, which takes its rule out of
the sandbox's policy again.
_Avoid_: undo, remove rule
