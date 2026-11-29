package gateway

import (
	"context"
	"strings"
	"sync"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"
)

// mainProcessFailed reports whether conds give a failed main process as why
// the sandbox is not ready, as the gateway checks it before a start.
func mainProcessFailed(conds []v1.SandboxCondition) bool {
	for _, c := range conds {
		if c.Type == "Ready" && strings.EqualFold(c.Status, "False") && c.Reason == "MainProcessFailed" {
			return true
		}
	}
	return false
}

// CanStop reports whether shellight offers to stop the sandbox: in the
// phases Ready, Completed and Error. The gateway (0.1.10) also stops a
// sandbox that is Stopping, Suspending, Suspended or in an automatic
// restart; shellight does not offer that. It refuses an Error sandbox
// while it cleans up after a provisioning timeout; that shows as the
// error of the stop.
func (sb Sandbox) CanStop() bool {
	switch v1.SandboxPhase(sb.Phase) {
	case v1.SandboxReady, v1.SandboxCompleted, v1.SandboxError:
		return true
	}
	return false
}

// CanStart reports whether shellight offers to start the sandbox: in the
// phases Stopped and Completed, and in Error if its main process failed
// with an exit code. The gateway (0.1.10) also starts a sandbox that is
// Starting or Suspended, or in Error after the cleanup of a provisioning
// timeout; shellight does not offer that.
func (sb Sandbox) CanStart() bool {
	switch v1.SandboxPhase(sb.Phase) {
	case v1.SandboxStopped, v1.SandboxCompleted:
		return true
	case v1.SandboxError:
		return sb.ExitCode != nil && sb.MainProcessFailed
	}
	return false
}

// StopSandbox stops the sandbox workspace/name on the active gateway; it
// keeps its persistent workspace. Once the gateway has accepted the stop,
// it stops the sandbox's port forwards. `openshell sandbox stop` stops
// them first; shellight does not, so that a stop that fails leaves them
// running. That includes a stop the gateway did not answer in time. It
// does not wait for phase Stopped: the gateway answers with the sandbox
// in Stopping.
func StopSandbox(ctx context.Context, workspace, name string) error {
	err := onGateway(ctx, func(ctx context.Context, sdk v1.ClientInterface) error {
		_, err := sdk.Sandboxes().Stop(ctx, workspace, name)
		return err
	})
	if err != nil {
		return err
	}
	stopForwards(ctx, workspace, name)
	return nil
}

// StartSandbox starts the sandbox workspace/name on the active gateway. It
// does not wait for phase Ready: the gateway answers with the sandbox in
// Starting.
func StartSandbox(ctx context.Context, workspace, name string) error {
	return onGateway(ctx, func(ctx context.Context, sdk v1.ClientInterface) error {
		_, err := sdk.Sandboxes().Start(ctx, workspace, name)
		return err
	})
}

// forwardsTimeout bounds stopForwards: listing the forwards and stopping
// them together.
var forwardsTimeout = fetchTimeout

// stopForwards stops the running port forwards to the sandbox
// workspace/name, side by side, all within forwardsTimeout. Like the CLI
// it drops their errors: the next poll round shows what still runs, each
// with its own Stop.
func stopForwards(ctx context.Context, workspace, name string) {
	ctx, cancel := context.WithTimeout(ctx, forwardsTimeout)
	defer cancel()
	fwds, err := listForwards(ctx)
	if err != nil {
		return
	}
	var wg sync.WaitGroup
	for _, f := range fwds {
		if f.Workspace == workspace && f.Sandbox == name {
			wg.Go(func() { _ = StopForward(ctx, workspace, name, f.Port) })
		}
	}
	wg.Wait()
}
