package gateway

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeCLI puts an openshell script on PATH that checks that it gets args,
// prints out on stdout, errOut on stderr and exits with code. args, out
// and errOut must not contain single quotes.
func fakeCLI(t *testing.T, args, out, errOut string, code int) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"[ \"$*\" = '" + args + "' ] || { echo \"unexpected args: $*\" >&2; exit 64; }\n" +
		"printf '%s' '" + out + "'\n" +
		"printf '%s' '" + errOut + "' >&2\n" +
		"exit " + strconv.Itoa(code) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "openshell"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestListForwards(t *testing.T) {
	// As printed by openshell since 0.1.7; the dead forward is left out.
	fakeCLI(t, "forward list -o json", `[{"alive":true,"bind_address":"127.0.0.1","pid":83545,"port":18080,"sandbox":"fwtest","workspace":"default"},`+
		`{"alive":false,"bind_address":"127.0.0.1","pid":83546,"port":18081,"sandbox":"fwtest","workspace":"default"}]`, "", 0)
	got, err := listForwards(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Forward{{Workspace: "default", Sandbox: "fwtest", Bind: "127.0.0.1", Port: 18080}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("listForwards = %+v, want %+v", got, want)
	}
}

func TestListForwardsErrors(t *testing.T) {
	t.Run("CLI fails", func(t *testing.T) {
		fakeCLI(t, "forward list -o json", "", "boom", 1)
		_, err := listForwards(context.Background())
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Errorf("err = %v, want stderr in it", err)
		}
	})
	t.Run("CLI not found", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		old := cliCandidates
		cliCandidates = []string{filepath.Join(t.TempDir(), "openshell")}
		t.Cleanup(func() { cliCandidates = old })
		if _, err := listForwards(context.Background()); err == nil {
			t.Error("no error")
		}
	})
}

func TestAttachForwards(t *testing.T) {
	sbs := []Sandbox{{Name: "a", Workspace: "default"}, {Name: "a", Workspace: "team"}, {Name: "b", Workspace: "default"}}
	a9000 := Forward{Workspace: "default", Sandbox: "a", Bind: "127.0.0.1", Port: 9000}
	a8080 := Forward{Workspace: "default", Sandbox: "a", Bind: "0.0.0.0", Port: 8080}
	team := Forward{Workspace: "team", Sandbox: "a", Bind: "127.0.0.1", Port: 3000}
	gone := Forward{Workspace: "default", Sandbox: "gone", Bind: "127.0.0.1", Port: 5000} // other gateway
	early := Forward{Workspace: "default", Sandbox: "early", Bind: "127.0.0.1", Port: 6000}
	others := attachForwards(sbs, []Forward{a9000, gone, a8080, team, early})
	want := []Sandbox{
		{Name: "a", Workspace: "default", Forwards: []Forward{a8080, a9000}}, // sorted by port
		{Name: "a", Workspace: "team", Forwards: []Forward{team}},
		{Name: "b", Workspace: "default"},
	}
	if !reflect.DeepEqual(sbs, want) {
		t.Errorf("sandboxes =\n%+v\nwant\n%+v", sbs, want)
	}
	if want := []Forward{early, gone}; !reflect.DeepEqual(others, want) {
		t.Errorf("others = %+v, want %+v", others, want)
	}
}

func TestStopForward(t *testing.T) {
	t.Run("stops by port, sandbox and workspace", func(t *testing.T) {
		fakeCLI(t, "forward stop --workspace team -- 8080 web", "", "✓ Stopped forward of port 8080 for sandbox web", 0)
		if err := StopForward(context.Background(), "team", "web", 8080); err != nil {
			t.Error(err)
		}
	})
	t.Run("forward not found counts as stopped", func(t *testing.T) {
		// The CLI exits 0 then and only warns on stderr.
		fakeCLI(t, "forward stop --workspace default -- 8080 web", "", "! No active forward found for port 8080 on sandbox web", 0)
		if err := StopForward(context.Background(), "default", "web", 8080); err != nil {
			t.Error(err)
		}
	})
	t.Run("CLI hangs", func(t *testing.T) {
		sleep, err := exec.LookPath("sleep")
		if err != nil {
			t.Skip(err)
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "openshell"), []byte("#!/bin/sh\nexec "+sleep+" 10\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)
		old := stopTimeout
		stopTimeout = 100 * time.Millisecond
		t.Cleanup(func() { stopTimeout = old })
		err = StopForward(context.Background(), "default", "web", 8080)
		if err == nil || !strings.Contains(err.Error(), "did not finish in time") {
			t.Errorf("err = %v, want a timeout", err)
		}
	})
	t.Run("child keeps the output pipes open", func(t *testing.T) {
		sleep, err := exec.LookPath("sleep")
		if err != nil {
			t.Skip(err)
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "openshell"), []byte("#!/bin/sh\n"+sleep+" 3 &\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)
		if err := StopForward(context.Background(), "default", "web", 8080); err != nil {
			t.Errorf("err = %v, want none: the CLI exited 0", err)
		}
	})
	t.Run("CLI fails", func(t *testing.T) {
		fakeCLI(t, "forward stop --workspace default -- 8080 web", "", "boom", 1)
		err := StopForward(context.Background(), "default", "web", 8080)
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Errorf("err = %v, want stderr in it", err)
		}
	})
}

// TestLiveStopForward starts a forward to a Ready sandbox of the mTLS test
// gateway with the CLI and stops it with StopForward. Forwards are local
// CLI state under the test config; the gateway is not changed.
func TestLiveStopForward(t *testing.T) {
	s := livePoll(t, "test-gateway", "shellight-test", "mtls")
	i := slices.IndexFunc(s.Info.Sandboxes, func(sb Sandbox) bool { return sb.Phase == "Ready" })
	if i < 0 {
		t.Skip("no Ready sandbox; run scripts/test-gateway.sh propose")
	}
	sb := s.Info.Sandboxes[i]
	port := freePort(t)
	ctx := context.Background()
	startForward(t, sb, port)
	want := Forward{Workspace: sb.Workspace, Sandbox: sb.Name, Bind: "127.0.0.1", Port: port}
	if !hasForward(t, want) {
		t.Fatalf("forward %+v not running after start", want)
	}
	if err := StopForward(ctx, sb.Workspace, sb.Name, port); err != nil {
		t.Fatal(err)
	}
	if hasForward(t, want) {
		t.Errorf("forward %+v still running after StopForward", want)
	}
}

// startForward starts a forward of port to sandbox sb with the CLI and
// stops it when the test ends.
func startForward(t *testing.T, sb Sandbox, port int) {
	t.Helper()
	bin, err := cliPath()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// The forward's ssh stays in the background and inherits the output:
	// a file, unlike a pipe, does not make Run wait for it.
	out, err := os.Create(filepath.Join(t.TempDir(), "start.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	start := exec.CommandContext(ctx, bin, "forward", "start", "--workspace", sb.Workspace, "-d", "--", strconv.Itoa(port), sb.Name)
	start.Stdout, start.Stderr = out, out
	// Only the error is reported: the output may hold the ssh command
	// line with the session token.
	if err := start.Run(); err != nil {
		t.Fatalf("openshell forward start: %v", err)
	}
	t.Cleanup(func() { _ = StopForward(ctx, sb.Workspace, sb.Name, port) })
}

// freePort returns a local port that is free right now.
func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// hasForward reports whether the CLI lists f as running.
func hasForward(t *testing.T, f Forward) bool {
	t.Helper()
	fwds, err := listForwards(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return slices.Contains(fwds, f)
}
