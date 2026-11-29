package gateway

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"
	"github.com/ai-openshell/sdk-go/openshell/v1/fake"
)

// scripted is a gateway whose sandbox answers a stop with the phase
// stopped, and then each Get with the next of phases, the last one for
// good; a phase "gone" is a sandbox that is not found, "unread" a read
// that fails. Both carry exitCode and conds. It logs the calls.
type scripted struct {
	v1.ClientInterface
	v1.SandboxInterface
	stopped  v1.SandboxPhase
	exitCode *int32
	conds    []v1.SandboxCondition
	phases   []v1.SandboxPhase
	stopErr  error
	startErr error
	calls    []string
}

func (s *scripted) Sandboxes() v1.SandboxInterface { return s }

func (s *scripted) Stop(context.Context, string, string) (*v1.Sandbox, error) {
	s.calls = append(s.calls, "stop")
	if s.stopErr != nil {
		return nil, s.stopErr
	}
	return &v1.Sandbox{Status: v1.SandboxStatus{Phase: s.stopped, ExitCode: s.exitCode, Conditions: s.conds}}, nil
}

func (s *scripted) Get(context.Context, string, string) (*v1.Sandbox, error) {
	s.calls = append(s.calls, "get")
	phase := s.phases[0]
	if len(s.phases) > 1 {
		s.phases = s.phases[1:]
	}
	switch phase {
	case "gone":
		return nil, &v1.StatusError{Code: v1.ErrorNotFound, Message: "sandbox not found"}
	case "unread":
		return nil, context.DeadlineExceeded
	}
	return &v1.Sandbox{Status: v1.SandboxStatus{Phase: phase, ExitCode: s.exitCode, Conditions: s.conds}}, nil
}

func (s *scripted) Start(context.Context, string, string) (*v1.Sandbox, error) {
	s.calls = append(s.calls, "start")
	if s.startErr != nil {
		return nil, s.startErr
	}
	return &v1.Sandbox{Status: v1.SandboxStatus{Phase: v1.SandboxStarting}}, nil
}

func TestRestart(t *testing.T) {
	loggingCLI(t, "[]", "0")
	restartWait, restartPoll = 50*time.Millisecond, time.Millisecond
	t.Cleanup(func() { restartWait, restartPoll = 60*time.Second, time.Second })
	refused := &v1.StatusError{Code: v1.ErrorConflict, Message: "refused"}
	slow := &v1.StatusError{Code: v1.ErrorDeadlineExceeded, Message: "context deadline exceeded"}
	three := int32(3)
	failed := []v1.SandboxCondition{{Type: "Ready", Status: "False", Reason: "MainProcessFailed"}}

	tests := []struct {
		name      string
		gw        scripted
		wantCalls []string
		wantErr   string // part of the error, or empty for success
		accepted  bool   // the stop counts as accepted despite stopErr
	}{
		{name: "stop, wait, start",
			gw:        scripted{stopped: v1.SandboxStopping, phases: []v1.SandboxPhase{v1.SandboxStopping, v1.SandboxStopped}},
			wantCalls: []string{"stop", "get", "get", "start"}},
		{name: "stopped at once",
			gw:        scripted{stopped: v1.SandboxStopped},
			wantCalls: []string{"stop", "start"}},
		{name: "Completed stays and is started",
			gw:        scripted{stopped: v1.SandboxCompleted},
			wantCalls: []string{"stop", "start"}},
		{name: "failed main process stays and is started",
			gw:        scripted{stopped: v1.SandboxError, exitCode: &three, conds: failed},
			wantCalls: []string{"stop", "start"}},
		{name: "Completed while waiting is started",
			gw:        scripted{stopped: v1.SandboxStopping, phases: []v1.SandboxPhase{v1.SandboxCompleted}},
			wantCalls: []string{"stop", "get", "start"}},
		{name: "failed main process while waiting is started",
			gw:        scripted{stopped: v1.SandboxStopping, exitCode: &three, conds: failed, phases: []v1.SandboxPhase{v1.SandboxError}},
			wantCalls: []string{"stop", "get", "start"}},
		{name: "a failed read does not end the wait",
			gw:        scripted{stopped: v1.SandboxStopping, phases: []v1.SandboxPhase{"unread", v1.SandboxStopped}},
			wantCalls: []string{"stop", "get", "get", "start"}},
		{name: "timeout with failing reads",
			gw:      scripted{stopped: v1.SandboxStopping, phases: []v1.SandboxPhase{"unread"}},
			wantErr: "not seen Stopped within"},
		{name: "failed stop",
			gw:        scripted{stopErr: refused},
			wantCalls: []string{"stop"}, wantErr: "refused"},
		{name: "slow stop is waited for",
			gw:        scripted{stopErr: slow, phases: []v1.SandboxPhase{v1.SandboxStopping, v1.SandboxStopped}},
			wantCalls: []string{"stop", "get", "get", "start"}, accepted: true},
		{name: "stop that did not arrive in time",
			gw:        scripted{stopErr: slow, phases: []v1.SandboxPhase{v1.SandboxReady}},
			wantCalls: []string{"stop", "get"}, wantErr: "deadline"},
		{name: "timeout",
			gw:      scripted{stopped: v1.SandboxStopping, phases: []v1.SandboxPhase{v1.SandboxStopping}},
			wantErr: "not Stopped within"},
		{name: "failed start",
			gw:        scripted{stopped: v1.SandboxStopped, startErr: refused},
			wantCalls: []string{"stop", "start"}, wantErr: "refused"},
		{name: "sandbox gone",
			gw:        scripted{stopped: v1.SandboxStopping, phases: []v1.SandboxPhase{"gone"}},
			wantCalls: []string{"stop", "get"}, wantErr: "is gone"},
		{name: "deleted meanwhile",
			gw:        scripted{stopped: v1.SandboxStopping, phases: []v1.SandboxPhase{v1.SandboxDeleting}},
			wantCalls: []string{"stop", "get"}, wantErr: "entered Deleting"},
		{name: "Error without a main process result",
			gw:        scripted{stopped: v1.SandboxStopping, phases: []v1.SandboxPhase{v1.SandboxError}},
			wantCalls: []string{"stop", "get"}, wantErr: "entered Error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gw := tt.gw
			gw.ClientInterface = fake.NewClient()
			stopping := 0
			err := restart(context.Background(), &gw, "team", "web", func() { stopping++ })
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("err = %v, want %q", err, tt.wantErr)
			}
			if tt.wantCalls != nil && !slices.Equal(gw.calls, tt.wantCalls) {
				t.Errorf("calls = %q, want %q", gw.calls, tt.wantCalls)
			}
			if slices.Contains(gw.calls, "start") != (tt.wantErr == "" || tt.gw.startErr != nil) {
				t.Errorf("calls = %q: start only after a sandbox that stopped", gw.calls)
			}
			accepted := tt.gw.stopErr == nil || tt.accepted
			if accepted && stopping != 1 || !accepted && stopping != 0 {
				t.Errorf("stopping called %d times", stopping)
			}
			var ns *NotStartedError
			if afterStop := err != nil && accepted; errors.As(err, &ns) != afterStop || afterStop && ns.Stopped != (tt.gw.startErr != nil) {
				t.Errorf("err = %#v: want a NotStartedError after the accepted stop, Stopped only for a failed start", err)
			}
			var se *v1.StatusError
			if tt.name == "timeout" && (errors.As(err, &se) || errors.Is(err, context.DeadlineExceeded)) {
				t.Errorf("err = %#v, want its own text, not a gateway deadline", err)
			}
		})
	}
}

// TestLiveRestart restarts sandbox lifetest of the mTLS test gateway
// (scripts/test-gateway.sh lifecycle) and waits for phase Ready.
func TestLiveRestart(t *testing.T) {
	s := livePoll(t, "test-gateway", "shellight-test", "mtls")
	i := slices.IndexFunc(s.Info.Sandboxes, func(sb Sandbox) bool { return sb.Name == "lifetest" })
	if i < 0 {
		t.Skip("no sandbox lifetest; run scripts/test-gateway.sh lifecycle")
	}
	sb := s.Info.Sandboxes[i]
	if sb.Phase != "Ready" {
		t.Fatalf("lifetest is %s, want Ready; run scripts/test-gateway.sh lifecycle", sb.Phase)
	}
	stopping := false
	start := time.Now()
	if err := RestartSandbox(context.Background(), sb.Workspace, sb.Name, func() { stopping = true }); err != nil {
		t.Fatal(err)
	}
	t.Logf("stopped and start accepted after %v", time.Since(start).Round(time.Millisecond))
	if !stopping {
		t.Error("stopping was not called")
	}
	got := waitPhase(t, sb, "Ready")
	if !got.Created.Equal(sb.Created) {
		t.Errorf("created %v, want the same sandbox (%v)", got.Created, sb.Created)
	}
}
