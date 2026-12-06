package gateway

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// sshPath is macOS's ssh; a terminal started for "Open shell" does not run
// the user's shell first, so ssh is not looked up on PATH.
const sshPath = "/usr/bin/ssh"

// ShellCommand returns the command line, for /bin/sh -c, that opens a new
// login shell in a sandbox of the active gateway, read anew from the CLI
// config. Like `openshell sandbox ssh-config`, the ProxyCommand is
// `openshell ssh-proxy` with the gateway's name, so the command line holds
// no session token; ssh-proxy fetches one itself. It needs CLI 0.1.11 or
// newer: older ones do not know --known-hosts.
func ShellCommand(workspace, sandbox string) (string, error) {
	cfg, err := loadConfig()
	if err != nil {
		return "", err
	}
	cli, err := cliPath()
	if err != nil {
		return "", err
	}
	dir, err := openshellConfigDir()
	if err != nil {
		return "", err
	}
	pin, err := knownHostsPin(dir, cfg.Name, workspace, sandbox)
	if err != nil {
		return "", err
	}
	return shellCommand(cli, cfg.Name, workspace, sandbox, pin), nil
}

// openshellConfigDir returns the CLI's config directory as the SDK finds
// it: $XDG_CONFIG_HOME/openshell, else ~/.config/openshell.
func openshellConfigDir() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		if !filepath.IsAbs(xdg) {
			return "", fmt.Errorf("XDG_CONFIG_HOME must be an absolute path, got %q", xdg)
		}
		return filepath.Join(xdg, "openshell"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home directory: %w", err)
	}
	return filepath.Join(home, ".config", "openshell"), nil
}

// hostKeyAlias is the HostKeyAlias of a sandbox's SSH connection and the
// host field of its pin line, as the CLI names it.
func hostKeyAlias(workspace, sandbox string) string {
	return "openshell-" + sandbox + "." + workspace
}

// knownHostsPin returns the file in which `openshell ssh-proxy` pins the
// sandbox's SSH host key, the one `openshell sandbox ssh-config` names:
// <config dir>/known_hosts/<gateway>/<alias>, with every character (not
// byte) of the gateway name but [A-Za-z0-9._-] replaced by _, as
// KnownHostsPin::under in openshell-core does. ssh-proxy creates the
// directory and the file; shellight only passes the path. Like the CLI it
// refuses a path that ssh would read differently (KnownHostsPin::at).
func knownHostsPin(configDir, gateway, workspace, sandbox string) (string, error) {
	dirName := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			r == '.' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, gateway)
	alias := hostKeyAlias(workspace, sandbox)
	path := filepath.Join(configDir, "known_hosts", dirName, alias)
	oneComponent := func(name string) bool {
		return name != "" && name != "." && name != ".." && !strings.Contains(name, "/")
	}
	// ssh expands ${VAR} in UserKnownHostsFile with no escape for it, a
	// quote or newline ends the value early and a backslash escapes the
	// next character. A relative path would let ssh and ssh-proxy resolve
	// different files.
	breaks := strings.ContainsAny(path, "\"\n\\") || strings.Contains(path, "${")
	if !oneComponent(dirName) || !oneComponent(alias) || !filepath.IsAbs(configDir) || breaks {
		return "", fmt.Errorf("cannot pin the sandbox's SSH host key at %q", path)
	}
	return path, nil
}

// shellCommand builds the command line of ShellCommand. The ssh options
// are those of `openshell sandbox ssh-config`, with the host key pinned in
// pin, plus from `openshell term` a forced TTY, TERM=xterm-256color (the
// sandbox may not know the terminal's own TERM, e.g. xterm-ghostty) and no
// connection sharing.
func shellCommand(cli, gateway, workspace, sandbox, pin string) string {
	// ssh expands % tokens in the ProxyCommand and in UserKnownHostsFile;
	// %% is a %.
	pct := func(s string) string { return strings.ReplaceAll(s, "%", "%%") }
	sshPin := pct(pin)
	// ssh runs the ProxyCommand through the user's shell, so its parts are
	// quoted once for that shell and the whole option again for /bin/sh.
	proxy := strings.Join([]string{
		pct(shellQuote(cli)), "ssh-proxy",
		"--gateway-name", pct(shellQuote(gateway)),
		"--name", pct(shellQuote(sandbox)),
		"--workspace", pct(shellQuote(workspace)),
		"--known-hosts", shellQuote(sshPin),
	}, " ")
	args := []string{sshPath}
	for _, o := range []string{
		"ProxyCommand=" + proxy,
		"User=sandbox",
		// Only the pin is trusted, in the order of the CLI's ssh_options.
		"StrictHostKeyChecking=yes",
		// Quoted, so that ssh does not split the path at whitespace, = or
		// an apostrophe.
		`UserKnownHostsFile="` + sshPin + `"`,
		"GlobalKnownHostsFile=/dev/null",
		"HostKeyAlias=" + hostKeyAlias(workspace, sandbox),
		"HostKeyAlgorithms=ssh-ed25519",
		"VerifyHostKeyDNS=no",
		"UpdateHostKeys=no",
		"LogLevel=ERROR",
		"ServerAliveInterval=15",
		"ServerAliveCountMax=3",
		"ControlMaster=no",
		"ControlPath=none",
		"ControlPersist=no",
		"RequestTTY=force",
		"SetEnv=TERM=xterm-256color",
	} {
		args = append(args, "-o", o)
	}
	// The ProxyCommand picks the sandbox and HostKeyAlias names it for the
	// host key; the host name only labels it, as in the CLI's own ssh calls.
	args = append(args, "-tt", "sandbox")
	for i, a := range args {
		args[i] = shellQuote(a)
	}
	return strings.Join(args, " ")
}

// shellQuote quotes s as one word for a POSIX shell (and fish), like the
// CLI's shell_escape: as is if it has only safe characters, else in single
// quotes.
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			r == '.' || r == '/' || r == '-' || r == '_')
	}) < 0
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}
