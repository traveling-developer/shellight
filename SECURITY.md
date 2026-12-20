# Security policy

shellight connects to your OpenShell gateway with the credentials of your
`openshell` CLI and can approve policy proposals, stop sandboxes and open
shells. Please report security issues privately, not in a public issue.

## Reporting a vulnerability

Use GitHub's private vulnerability reporting:
[Report a vulnerability](https://github.com/traveling-developer/shellight/security/advisories/new).
Include the shellight build ID (shown in the menu), your macOS version,
`openshell --version` and the gateway's auth mode, plus the steps to
reproduce.

You get a first answer within a week. Once a fix is released, the advisory
is published and credits you, unless you prefer not to be named.

## Supported versions

Only the latest release gets security fixes.

## Scope

In scope: the shellight app and this repository's build and release
workflows. Issues in OpenShell itself (gateway, CLI, SDK) belong to the
[OpenShell project](https://github.com/ai-openshell/openshell/security).
