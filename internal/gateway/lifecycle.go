package gateway

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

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
// running. That includes a stop the gateway did not answer in time. The
// gateway (0.1.10) answers once the sandbox has stopped.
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

// restartWait is how long RestartSandbox waits for phase Stopped, and
// restartPoll how often it asks for the phase meanwhile.
var (
	restartWait = 60 * time.Second
	restartPoll = time.Second
)

// RestartSandbox restarts the sandbox workspace/name on the active
// gateway. OpenShell (0.1.10) has no restart, so it stops the sandbox and
// its port forwards like StopSandbox, waits up to restartWait until it can
// be started and starts it; all on one connection, so the start goes to
// the gateway of the stop. It calls stopping once the gateway has accepted
// the stop; a stop it did not answer in time counts as accepted if the
// sandbox is Stopping or Stopped then. It does not wait for phase Ready. After a failed step the
// sandbox stays where it is: an error after the accepted stop is a
// *NotStartedError. It does not start the port forwards again.
func RestartSandbox(ctx context.Context, workspace, name string, stopping func()) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	sdk, err := connect(cfg)
	if err != nil {
		return err
	}
	defer sdk.Close()
	return restart(ctx, sdk, workspace, name, stopping)
}

// NotStartedError is why a restart did not start the sandbox although the
// gateway had accepted its stop.
type NotStartedError struct {
	// Stopped says that the sandbox had stopped and the start failed; else
	// the wait for it failed and Err is a text of shellight's own.
	Stopped bool
	Err     error
}

func (e *NotStartedError) Error() string { return e.Err.Error() }
func (e *NotStartedError) Unwrap() error { return e.Err }

func restart(ctx context.Context, sdk v1.ClientInterface, workspace, name string, stopping func()) error {
	sb, err := timed(ctx, func(ctx context.Context) (*v1.Sandbox, error) {
		return sdk.Sandboxes().Stop(ctx, workspace, name)
	})
	if v1.IsDeadlineExceeded(err) {
		// The gateway answers once the sandbox has stopped, and stops it
		// on even if shellight no longer waits for the answer.
		got, getErr := timed(ctx, func(ctx context.Context) (*v1.Sandbox, error) {
			return sdk.Sandboxes().Get(ctx, workspace, name)
		})
		if getErr == nil && (got.Status.Phase == v1.SandboxStopping || got.Status.Phase == v1.SandboxStopped) {
			sb, err = got, nil
		}
	}
	if err != nil {
		return err
	}
	stopping()
	stopForwards(ctx, workspace, name)
	if err := waitStopped(ctx, sdk, workspace, name, sb); err != nil {
		return &NotStartedError{Err: err}
	}
	_, err = timed(ctx, func(ctx context.Context) (*v1.Sandbox, error) {
		return sdk.Sandboxes().Start(ctx, workspace, name)
	})
	if err != nil {
		return &NotStartedError{Stopped: true, Err: err}
	}
	return nil
}

// timed runs a gateway call with fetchTimeout.
func timed(ctx context.Context, call func(context.Context) (*v1.Sandbox, error)) (*v1.Sandbox, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	return call(ctx)
}

// startable reports whether a sandbox the gateway has stopped can be
// started: like `openshell sandbox stop`, if it is Stopped, or Completed
// or failed with a main process result, which stay as they are.
func startable(st v1.SandboxStatus) bool {
	switch st.Phase {
	case v1.SandboxStopped, v1.SandboxCompleted:
		return true
	case v1.SandboxError:
		return st.ExitCode != nil && mainProcessFailed(st.Conditions)
	}
	return false
}

// waitStopped waits until the sandbox workspace/name, which the gateway
// returned as sb after a stop, can be started (startable). The gateway
// (0.1.10) answers a stop only once the sandbox is that far; the wait is
// for one that answers earlier. It gives up after restartWait, and at
// once if the sandbox is gone, Deleting or in Error without a main
// process result. A failed read of the sandbox does not end the wait.
func waitStopped(ctx context.Context, sdk v1.ClientInterface, workspace, name string, sb *v1.Sandbox) error {
	deadline := time.Now().Add(restartWait)
	var readErr error // why the last read failed; then sb is older
	for {
		if readErr == nil {
			switch phase := sb.Status.Phase; {
			case startable(sb.Status):
				return nil
			case phase == v1.SandboxError, phase == v1.SandboxDeleting:
				return fmt.Errorf("the sandbox entered %s while stopping; it was not started", phase)
			}
		}
		if !time.Now().Before(deadline) {
			if readErr != nil {
				return fmt.Errorf("the sandbox was not seen Stopped within %.0f s (last read: %v); it was not started", restartWait.Seconds(), readErr)
			}
			return fmt.Errorf("the sandbox was not Stopped within %.0f s (phase %s); it was not started", restartWait.Seconds(), sb.Status.Phase)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(restartPoll):
		}
		got, err := timed(ctx, func(ctx context.Context) (*v1.Sandbox, error) {
			return sdk.Sandboxes().Get(ctx, workspace, name)
		})
		switch {
		case v1.IsNotFound(err):
			return errors.New("the sandbox is gone; it was not started")
		case err != nil:
			readErr = err
		default:
			sb, readErr = got, nil
		}
	}
}
