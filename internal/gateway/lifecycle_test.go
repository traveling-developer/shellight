package gateway

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"
)

func TestCanStopCanStart(t *testing.T) {
	tests := []struct {
		name        string
		sb          Sandbox
		stop, start bool
	}{
		{"Ready", Sandbox{Phase: "Ready"}, true, false},
		{"Completed", Sandbox{Phase: "Completed", ExitCode: new(int32(0))}, true, true},
		{"Stopped", Sandbox{Phase: "Stopped"}, false, true},
		{"Error, main process failed", Sandbox{Phase: "Error", ExitCode: new(int32(3)), MainProcessFailed: true}, true, true},
		{"Error, main process failed without exit code", Sandbox{Phase: "Error", MainProcessFailed: true}, true, false},
		{"Error, other reason with exit code", Sandbox{Phase: "Error", ExitCode: new(int32(3))}, true, false},
		{"Error, other reason", Sandbox{Phase: "Error"}, true, false},
		{"Provisioning", Sandbox{Phase: "Provisioning"}, false, false},
		{"Starting", Sandbox{Phase: "Starting"}, false, false},
		// An automatic restart: Starting with the last exit code.
		{"Starting, automatic restart", Sandbox{Phase: "Starting", ExitCode: new(int32(1)), MainProcessFailed: true}, false, false},
		{"Stopping", Sandbox{Phase: "Stopping"}, false, false},
		{"Deleting", Sandbox{Phase: "Deleting"}, false, false},
		{"Suspending", Sandbox{Phase: "Suspending"}, false, false},
		{"Suspended", Sandbox{Phase: "Suspended"}, false, false},
		{"Unknown", Sandbox{Phase: "Unknown"}, false, false},
		{"none", Sandbox{}, false, false},
	}
	for _, tt := range tests {
		if got := tt.sb.CanStop(); got != tt.stop {
			t.Errorf("%s: CanStop = %v, want %v", tt.name, got, tt.stop)
		}
		if got := tt.sb.CanStart(); got != tt.start {
			t.Errorf("%s: CanStart = %v, want %v", tt.name, got, tt.start)
		}
	}
}

func TestMainProcessFailed(t *testing.T) {
	failed := v1.SandboxCondition{Type: "Ready", Status: "False", Reason: "MainProcessFailed"}
	tests := []struct {
		name  string
		conds []v1.SandboxCondition
		want  bool
	}{
		{"none", nil, false},
		{"failed", []v1.SandboxCondition{{Type: "ConfigurationReady", Status: "True"}, failed}, true},
		{"status in lower case", []v1.SandboxCondition{{Type: "Ready", Status: "false", Reason: "MainProcessFailed"}}, true},
		{"other reason", []v1.SandboxCondition{{Type: "Ready", Status: "False", Reason: "ImagePullFailed"}}, false},
		{"other type", []v1.SandboxCondition{{Type: "ConfigurationReady", Status: "False", Reason: "MainProcessFailed"}}, false},
		{"ready", []v1.SandboxCondition{{Type: "Ready", Status: "True", Reason: "MainProcessFailed"}}, false},
	}
	for _, tt := range tests {
		if got := mainProcessFailed(tt.conds); got != tt.want {
			t.Errorf("%s: mainProcessFailed = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// loggingCLI puts an openshell script on PATH that appends its arguments
// to a file, one call per line, and returns that file. `forward list`
// prints list; `forward stop` exits with stopCode.
func loggingCLI(t *testing.T, list string, stopCode string) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> '" + log + "'\n" +
		"case \"$2\" in\n" +
		"list) printf '%s' '" + list + "' ;;\n" +
		"stop) exit " + stopCode + " ;;\n" +
		"esac\n"
	if err := os.WriteFile(filepath.Join(dir, "openshell"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// calls returns the lines of the log of loggingCLI, sorted.
func calls(t *testing.T, log string) []string {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	slices.Sort(lines)
	return lines
}

func TestStopForwards(t *testing.T) {
	const list = `[{"alive":true,"bind_address":"127.0.0.1","port":8080,"sandbox":"web","workspace":"team"},` +
		`{"alive":true,"bind_address":"127.0.0.1","port":9000,"sandbox":"web","workspace":"team"},` +
		`{"alive":false,"bind_address":"127.0.0.1","port":9001,"sandbox":"web","workspace":"team"},` +
		`{"alive":true,"bind_address":"127.0.0.1","port":8081,"sandbox":"web","workspace":"default"},` +
		`{"alive":true,"bind_address":"127.0.0.1","port":8082,"sandbox":"other","workspace":"team"}]`
	want := []string{
		"forward list -o json",
		"forward stop --workspace team -- 8080 web",
		"forward stop --workspace team -- 9000 web",
	}
	t.Run("stops the running forwards of the sandbox only", func(t *testing.T) {
		log := loggingCLI(t, list, "0")
		stopForwards(context.Background(), "team", "web")
		if got := calls(t, log); !slices.Equal(got, want) {
			t.Errorf("calls = %q, want %q", got, want)
		}
	})
	t.Run("a failing stop does not keep it from the others", func(t *testing.T) {
		log := loggingCLI(t, list, "1")
		stopForwards(context.Background(), "team", "web")
		if got := calls(t, log); !slices.Equal(got, want) {
			t.Errorf("calls = %q, want %q", got, want)
		}
	})
	t.Run("no forwards", func(t *testing.T) {
		log := loggingCLI(t, "[]", "0")
		stopForwards(context.Background(), "team", "web")
		if got, want := calls(t, log), []string{"forward list -o json"}; !slices.Equal(got, want) {
			t.Errorf("calls = %q, want %q", got, want)
		}
	})
}

// TestStopSandboxFailedKeepsForwards checks that a stop that fails, here
// for the missing gateway config, leaves the port forwards alone: it does
// not even list them.
func TestStopSandboxFailedKeepsForwards(t *testing.T) {
	log := loggingCLI(t, `[{"alive":true,"bind_address":"127.0.0.1","port":8080,"sandbox":"web","workspace":"team"}]`, "0")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	err := StopSandbox(context.Background(), "team", "web")
	if err == nil || !strings.Contains(err.Error(), "gateway config") {
		t.Errorf("err = %v, want the gateway config error", err)
	}
	if b, err := os.ReadFile(log); err == nil {
		t.Errorf("CLI calls after a failed stop: %q, want none", b)
	}
}

// TestStopForwardsDeadline checks that a CLI that hangs holds up
// stopForwards by forwardsTimeout only.
func TestStopForwardsDeadline(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "openshell"), []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	forwardsTimeout = 100 * time.Millisecond
	t.Cleanup(func() { forwardsTimeout = fetchTimeout })
	start := time.Now()
	stopForwards(context.Background(), "team", "web")
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("stopForwards took %v, want about %v", d, forwardsTimeout)
	}
}

// TestLiveStopStart stops and starts sandbox lifetest of the mTLS test
// gateway (scripts/test-gateway.sh lifecycle), with a port forward that the
// stop has to stop too, and waits for the phases Stopped and Ready.
func TestLiveStopStart(t *testing.T) {
	s := livePoll(t, "test-gateway", "shellight-test", "mtls")
	i := slices.IndexFunc(s.Info.Sandboxes, func(sb Sandbox) bool { return sb.Name == "lifetest" })
	if i < 0 {
		t.Skip("no sandbox lifetest; run scripts/test-gateway.sh lifecycle")
	}
	sb := s.Info.Sandboxes[i]
	if sb.Phase != "Ready" || !sb.CanStop() || sb.CanStart() {
		t.Fatalf("lifetest = %+v, want it Ready with Stop only; run scripts/test-gateway.sh lifecycle", sb)
	}
	ctx := context.Background()
	port := freePort(t)
	startForward(t, sb, port)
	fwd := Forward{Workspace: sb.Workspace, Sandbox: sb.Name, Bind: "127.0.0.1", Port: port}
	if !hasForward(t, fwd) {
		t.Fatalf("forward %+v not running after start", fwd)
	}

	if err := StopSandbox(ctx, sb.Workspace, sb.Name); err != nil {
		t.Fatal(err)
	}
	if hasForward(t, fwd) {
		t.Errorf("forward %+v still running after StopSandbox", fwd)
	}
	stopped := waitPhase(t, sb, "Stopped")
	if stopped.CanStop() || !stopped.CanStart() {
		t.Errorf("stopped = %+v, want Start only", stopped)
	}

	if err := StartSandbox(ctx, sb.Workspace, sb.Name); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, sb, "Ready")

	// The gateway refuses what shellight does not offer.
	err := StartSandbox(ctx, sb.Workspace, "no-such-sandbox")
	if !v1.IsNotFound(err) {
		t.Errorf("StartSandbox of an unknown sandbox = %v, want NotFound", err)
	}
}

// waitPhase polls until sandbox sb is in phase, for up to 90 s, logs the
// phases it passes and returns the sandbox.
func waitPhase(t *testing.T, sb Sandbox, phase string) Sandbox {
	t.Helper()
	last := ""
	for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		s := poll(context.Background())
		if s.Err != nil {
			t.Fatal(s.Err)
		}
		i := slices.IndexFunc(s.Info.Sandboxes, func(o Sandbox) bool { return o.Workspace == sb.Workspace && o.Name == sb.Name })
		if i < 0 {
			t.Fatalf("sandbox %s is gone", sb.Name)
		}
		got := s.Info.Sandboxes[i]
		if got.Phase != last {
			t.Logf("phase %s, exit code set: %v, reason %q", got.Phase, got.ExitCode != nil, got.Reason)
			last = got.Phase
		}
		if got.Phase == phase {
			return got
		}
	}
	t.Fatalf("sandbox %s not %s within 90 s, last phase %s", sb.Name, phase, last)
	return Sandbox{}
}
