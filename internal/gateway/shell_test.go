package gateway

import (
	"context"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// shWords splits line into words as /bin/sh does, without running it.
func shWords(t *testing.T, line string) []string {
	t.Helper()
	out, err := exec.Command("/bin/sh", "-c", `set -- `+line+`; printf '%s\0' "$@"`).Output()
	if err != nil {
		t.Fatalf("sh: %v", err)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}

// sshOptions returns the -o options of an ssh argv by name.
func sshOptions(args []string) map[string]string {
	opts := map[string]string{}
	for i, a := range args {
		if i > 0 && args[i-1] == "-o" {
			k, v, _ := strings.Cut(a, "=")
			opts[k] = v
		}
	}
	return opts
}

func TestShellCommand(t *testing.T) {
	for _, tc := range []struct{ cli, gateway, workspace, sandbox, pin string }{
		{"/opt/homebrew/bin/openshell", "local", "default", "fwtest",
			"/Users/a/.config/openshell/known_hosts/local/openshell-fwtest.default"},
		// Hostile names stay one word each, on both shell levels.
		{"/Users/a b/bin/openshell", "it's", "$(touch /tmp/pwned)", "a'; touch /tmp/pwned; '`id`",
			"/Users/a b/o'brien known=hosts/x"},
		{"/usr/local/bin/openshell", "", "\"quoted\"", "new\nline", "/tmp/k"},
	} {
		line := shellCommand(tc.cli, tc.gateway, tc.workspace, tc.sandbox, tc.pin)
		args := shWords(t, line)
		if args[0] != sshPath || !reflect.DeepEqual(args[len(args)-2:], []string{"-tt", "sandbox"}) {
			t.Errorf("%q: ssh argv = %q", tc.sandbox, args)
		}
		opts := sshOptions(args)
		want := []string{tc.cli, "ssh-proxy", "--gateway-name", tc.gateway, "--name", tc.sandbox,
			"--workspace", tc.workspace, "--known-hosts", tc.pin}
		if got := shWords(t, opts["ProxyCommand"]); !reflect.DeepEqual(got, want) {
			t.Errorf("ProxyCommand words = %q, want %q", got, want)
		}
		if got := opts["UserKnownHostsFile"]; got != `"`+tc.pin+`"` {
			t.Errorf("UserKnownHostsFile = %q, want the quoted pin %q", got, tc.pin)
		}
	}
}

// The options that decide which host key ssh trusts are those of
// `openshell sandbox ssh-config`; the old ones that trusted any key are gone.
func TestShellCommandPinsHostKey(t *testing.T) {
	pin := "/Users/a/.config/openshell/known_hosts/local/openshell-demo.default"
	opts := sshOptions(shWords(t, shellCommand("/usr/local/bin/openshell", "local", "default", "demo", pin)))
	for k, want := range map[string]string{
		"User":                  "sandbox",
		"StrictHostKeyChecking": "yes",
		"UserKnownHostsFile":    `"` + pin + `"`,
		"GlobalKnownHostsFile":  "/dev/null",
		"HostKeyAlias":          "openshell-demo.default",
		"HostKeyAlgorithms":     "ssh-ed25519",
		"VerifyHostKeyDNS":      "no",
		"UpdateHostKeys":        "no",
		"ControlMaster":         "no",
		"ControlPath":           "none",
		"ControlPersist":        "no",
		"RequestTTY":            "force",
	} {
		if got := opts[k]; got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

// ssh expands % tokens in the ProxyCommand and in UserKnownHostsFile, so
// every % reaches it as %%.
func TestShellCommandEscapesPercent(t *testing.T) {
	pin := "/cfg/100% #1/known_hosts/g/openshell-s.w"
	opts := sshOptions(shWords(t, shellCommand("/opt/50%/openshell", "g%h", "w%", "s%d", pin)))
	want := []string{"/opt/50%%/openshell", "ssh-proxy", "--gateway-name", "g%%h", "--name", "s%%d",
		"--workspace", "w%%", "--known-hosts", "/cfg/100%% #1/known_hosts/g/openshell-s.w"}
	if got := shWords(t, opts["ProxyCommand"]); !reflect.DeepEqual(got, want) {
		t.Errorf("ProxyCommand words = %q, want %q", got, want)
	}
	if got, want := opts["UserKnownHostsFile"], `"/cfg/100%% #1/known_hosts/g/openshell-s.w"`; got != want {
		t.Errorf("UserKnownHostsFile = %q, want %q", got, want)
	}
}

func TestKnownHostsPin(t *testing.T) {
	for _, tc := range []struct{ gateway, workspace, sandbox, want string }{
		{"local", "default", "demo", "/cfg/openshell/known_hosts/local/openshell-demo.default"},
		{"my-gw_1.x", "beta", "demo", "/cfg/openshell/known_hosts/my-gw_1.x/openshell-demo.beta"},
		// A gateway name becomes one directory name.
		{"https://gw.example.com:8443/", "w", "s", "/cfg/openshell/known_hosts/https___gw.example.com_8443_/openshell-s.w"},
		{"../up", "w", "s", "/cfg/openshell/known_hosts/.._up/openshell-s.w"},
		{"grüße", "w", "s", "/cfg/openshell/known_hosts/gr__e/openshell-s.w"},
	} {
		got, err := knownHostsPin("/cfg/openshell", tc.gateway, tc.workspace, tc.sandbox)
		if err != nil || got != tc.want {
			t.Errorf("knownHostsPin(%q, %q, %q) = %q, %v; want %q", tc.gateway, tc.workspace, tc.sandbox, got, err, tc.want)
		}
	}
}

// Paths that ssh would read differently than ssh-proxy writes them, or that
// leave the gateway's pin directory, are refused.
func TestKnownHostsPinUnusable(t *testing.T) {
	for _, tc := range []struct{ dir, gateway, workspace, sandbox string }{
		{"relative/openshell", "local", "default", "demo"},
		{"/cfg/openshell", "", "default", "demo"},
		{"/cfg/openshell", ".", "default", "demo"},
		{"/cfg/openshell", "..", "default", "demo"},
		{"/cfg/openshell", "local", "default", "a/b"},
		{"/cfg/openshell", "local", "x/../..", "demo"},
		{"/cfg/openshell", "local", "default", "say\"hi"},
		{"/cfg/openshell", "local", "default", "new\nline"},
		{"/cfg/openshell", "local", "default", "back\\slash"},
		{"/cfg/${HOME}/openshell", "local", "default", "demo"},
		{"/cfg/openshell", "local", "${HOME}", "demo"},
	} {
		if got, err := knownHostsPin(tc.dir, tc.gateway, tc.workspace, tc.sandbox); err == nil {
			t.Errorf("knownHostsPin(%q, %q, %q, %q) = %q, want an error", tc.dir, tc.gateway, tc.workspace, tc.sandbox, got)
		}
	}
}

func TestOpenshellConfigDir(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if got, err := openshellConfigDir(); err != nil || got != "/xdg/openshell" {
		t.Errorf("with XDG_CONFIG_HOME: %q, %v", got, err)
	}
	t.Setenv("XDG_CONFIG_HOME", "rel")
	if _, err := openshellConfigDir(); err == nil {
		t.Error("relative XDG_CONFIG_HOME: want an error")
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/home/a")
	if got, err := openshellConfigDir(); err != nil || got != "/home/a/.config/openshell" {
		t.Errorf("without XDG_CONFIG_HOME: %q, %v", got, err)
	}
}

func TestShellQuote(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", "''"},
		{"hello-world/foo.bar", "hello-world/foo.bar"},
		{"a b", "'a b'"},
		{"it's", `'it'"'"'s'`},
		{"ProxyCommand=x", "'ProxyCommand=x'"},
	} {
		if got := shellQuote(tc.in); got != tc.want {
			t.Errorf("shellQuote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestLiveShell opens a shell in a Ready sandbox of the mTLS test gateway
// with the command of "Open shell", runs echo in it and exits. ssh-proxy
// pins the host key in the file the command names, and ssh then trusts only
// that key. Nothing in the sandbox changes.
func TestLiveShell(t *testing.T) {
	s := livePoll(t, "test-gateway", "shellight-test", "mtls")
	i := slices.IndexFunc(s.Info.Sandboxes, func(sb Sandbox) bool { return sb.Phase == "Ready" })
	if i < 0 {
		t.Skip("no Ready sandbox; run scripts/test-gateway.sh propose")
	}
	sb := s.Info.Sandboxes[i]
	line, err := ShellCommand(sb.Workspace, sb.Name)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := openshellConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	pin, err := knownHostsPin(dir, s.Name, sb.Workspace, sb.Name)
	if err != nil {
		t.Fatal(err)
	}
	// Twice: the first run may write the pin, the second relies on it.
	for range 2 {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		cmd := exec.CommandContext(ctx, "/bin/sh", "-c", line)
		cmd.Stdin = strings.NewReader("echo shellight-$((40+2))\nexit\n")
		out, err := cmd.CombinedOutput()
		cancel()
		// The output is the sandbox's, not the command line, so it may be shown.
		if err != nil || !strings.Contains(string(out), "shellight-42") {
			t.Fatalf("shell: %v\n%s", err, out)
		}
	}
	b, err := os.ReadFile(pin)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), hostKeyAlias(sb.Workspace, sb.Name)+" ssh-ed25519 ") {
		t.Errorf("pin file %s holds no ssh-ed25519 key for the sandbox:\n%s", pin, b)
	}
}
