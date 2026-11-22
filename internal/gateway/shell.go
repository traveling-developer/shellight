package gateway

import "strings"

// sshPath is macOS's ssh; a terminal started for "Open shell" does not run
// the user's shell first, so ssh is not looked up on PATH.
const sshPath = "/usr/bin/ssh"

// ShellCommand returns the command line, for /bin/sh -c, that opens a new
// login shell in a sandbox of the active gateway, read anew from the CLI
// config. Like `openshell sandbox ssh-config`, the ProxyCommand is
// `openshell ssh-proxy` with the gateway's name, so the command line holds
// no session token; ssh-proxy fetches one itself.
func ShellCommand(workspace, sandbox string) (string, error) {
	cfg, err := loadConfig()
	if err != nil {
		return "", err
	}
	cli, err := cliPath()
	if err != nil {
		return "", err
	}
	return shellCommand(cli, cfg.Name, workspace, sandbox), nil
}

// shellCommand builds the command line of ShellCommand. The ssh options
// are those of `openshell sandbox ssh-config`, plus from `openshell term`
// a forced TTY, TERM=xterm-256color (the sandbox may not know the
// terminal's own TERM, e.g. xterm-ghostty) and no connection sharing.
func shellCommand(cli, gateway, workspace, sandbox string) string {
	// ssh runs the ProxyCommand through the user's shell, so its parts are
	// quoted once for that shell and the whole option again for /bin/sh.
	proxy := strings.Join([]string{
		shellQuote(cli), "ssh-proxy",
		"--gateway-name", shellQuote(gateway),
		"--name", shellQuote(sandbox),
		"--workspace", shellQuote(workspace),
	}, " ")
	args := []string{sshPath}
	for _, o := range []string{
		"ProxyCommand=" + proxy,
		"User=sandbox",
		"StrictHostKeyChecking=no",
		"UserKnownHostsFile=/dev/null",
		"GlobalKnownHostsFile=/dev/null",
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
	// The ProxyCommand picks the sandbox; the host name only labels it.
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
