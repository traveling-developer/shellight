package gateway

import (
	"os/exec"
	"reflect"
	"strings"
	"testing"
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

func TestShellCommand(t *testing.T) {
	for _, tc := range []struct{ cli, gateway, workspace, sandbox string }{
		{"/opt/homebrew/bin/openshell", "local", "default", "fwtest"},
		// Hostile names stay one word each, on both shell levels.
		{"/Users/a b/bin/openshell", "it's", "$(touch /tmp/pwned)", "a'; touch /tmp/pwned; '`id`"},
		{"/usr/local/bin/openshell", "", "\"quoted\"", "new\nline"},
	} {
		line := shellCommand(tc.cli, tc.gateway, tc.workspace, tc.sandbox)
		args := shWords(t, line)
		if args[0] != sshPath || !reflect.DeepEqual(args[len(args)-2:], []string{"-tt", "sandbox"}) {
			t.Errorf("%q: ssh argv = %q", tc.sandbox, args)
		}
		var proxy string
		for i, a := range args {
			if i > 0 && args[i-1] == "-o" && strings.HasPrefix(a, "ProxyCommand=") {
				proxy = strings.TrimPrefix(a, "ProxyCommand=")
			}
		}
		want := []string{tc.cli, "ssh-proxy", "--gateway-name", tc.gateway, "--name", tc.sandbox, "--workspace", tc.workspace}
		if got := shWords(t, proxy); !reflect.DeepEqual(got, want) {
			t.Errorf("ProxyCommand words = %q, want %q", got, want)
		}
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
