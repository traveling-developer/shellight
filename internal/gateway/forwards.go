package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Forward is a running local port forward to a sandbox that the openshell
// CLI tracks (`openshell forward start`), as in `openshell forward list -o
// json`.
type Forward struct {
	Workspace string `json:"workspace"`
	Sandbox   string `json:"sandbox"`
	Bind      string `json:"bind_address"` // local bind address, e.g. 127.0.0.1
	Port      int    `json:"port"`
}

// cliCandidates are tried when openshell is not on PATH: an app started
// from the Finder does not get the shell's PATH.
var cliCandidates = []string{"/opt/homebrew/bin/openshell", "/usr/local/bin/openshell"}

// cliPath finds the openshell binary.
func cliPath() (string, error) {
	if p, err := exec.LookPath("openshell"); err == nil {
		return p, nil
	}
	for _, p := range cliCandidates {
		if _, err := exec.LookPath(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("openshell CLI not found on PATH or in " + strings.Join(cliCandidates, ", "))
}

// listForwards returns the running forwards from `openshell forward list -o
// json`. Forwards are local CLI state; the gateway does not know them. The
// CLI also lists forwards whose process has died; those are left out.
func listForwards(ctx context.Context) ([]Forward, error) {
	bin, err := cliPath()
	if err != nil {
		return nil, err
	}
	out, err := exec.CommandContext(ctx, bin, "forward", "list", "-o", "json").Output()
	if err != nil {
		return nil, fmt.Errorf("openshell forward list: %w", withStderr(err))
	}
	var all []struct {
		Forward
		Alive bool `json:"alive"`
	}
	if err := json.Unmarshal(out, &all); err != nil {
		return nil, fmt.Errorf("openshell forward list: %w", err)
	}
	var fwds []Forward
	for _, f := range all {
		if f.Alive {
			fwds = append(fwds, f.Forward)
		}
	}
	return fwds, nil
}

// stopTimeout bounds `openshell forward stop`, which waits 200 ms for the
// ssh process to exit.
var stopTimeout = fetchTimeout

// StopForward stops the running forward of port to the sandbox
// workspace/name with `openshell forward stop`, within stopTimeout. Like
// the CLI it only touches local CLI state, not the gateway. The CLI keys a
// forward by workspace, sandbox name and port only, not by gateway (as
// `openshell term` does when it deletes a sandbox): a forward to a sandbox
// of the same name on another gateway is stopped as well. A forward the
// CLI does not find (it exits 0 then) counts as stopped: the next poll
// round shows what runs. The command line is never logged.
func StopForward(ctx context.Context, workspace, name string, port int) error {
	bin, err := cliPath()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, stopTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "forward", "stop", "--workspace", workspace, "--", strconv.Itoa(port), name)
	// A child that keeps the output pipes open must not hold the call, and
	// does not make a stop fail that exited 0 (ErrWaitDelay).
	cmd.WaitDelay = time.Second
	if _, err := cmd.Output(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			// Not wrapped: the dashboard must not read it as a gateway timeout.
			return errors.New("openshell forward stop did not finish in time")
		}
		return fmt.Errorf("openshell forward stop: %w", withStderr(err))
	}
	return nil
}

// withStderr adds what a failed CLI call printed on stderr to its error.
func withStderr(err error) error {
	if ee, ok := errors.AsType[*exec.ExitError](err); ok && len(ee.Stderr) > 0 {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(ee.Stderr)))
	}
	return err
}

// attachForwards adds each forward to its sandbox, sorted by port, and
// returns the forwards to sandboxes the gateway does not list, sorted by
// workspace, sandbox, then port: the CLI keeps the forwards of all gateways
// together.
func attachForwards(sbs []Sandbox, fwds []Forward) (others []Forward) {
	slices.SortFunc(fwds, func(a, b Forward) int {
		return cmp.Or(cmp.Compare(a.Workspace, b.Workspace), cmp.Compare(a.Sandbox, b.Sandbox),
			cmp.Compare(a.Port, b.Port), cmp.Compare(a.Bind, b.Bind))
	})
	for _, f := range fwds {
		i := slices.IndexFunc(sbs, func(sb Sandbox) bool {
			return f.Workspace == sb.Workspace && f.Sandbox == sb.Name
		})
		if i < 0 {
			others = append(others, f)
			continue
		}
		sbs[i].Forwards = append(sbs[i].Forwards, f)
	}
	return others
}
