package gateway

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// cliVersionTimeout bounds `openshell --version`. It is generous: the first
// run of a newly installed or upgraded binary can take seconds while macOS
// scans it, and the check runs once in the background.
const cliVersionTimeout = 10 * time.Second

// CLIVersion returns the version of the openshell CLI, found as for every
// other CLI call, from `openshell --version` ("openshell 0.1.12"), e.g.
// "0.1.12" or "0.0.4-dev.6+g2bf9969ab".
func CLIVersion(ctx context.Context) (string, error) {
	bin, err := cliPath()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, cliVersionTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--version").Output()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", errors.New("openshell --version did not finish in time")
		}
		return "", fmt.Errorf("openshell --version: %w", withStderr(err))
	}
	return parseCLIVersion(string(out))
}

// parseCLIVersion returns the version from the output of `openshell
// --version`.
func parseCLIVersion(out string) (string, error) {
	f := strings.Fields(out)
	if len(f) != 2 || f[0] != "openshell" {
		return "", fmt.Errorf("openshell --version: unexpected output %q", strings.TrimSpace(out))
	}
	return strings.TrimPrefix(f[1], "v"), nil
}
