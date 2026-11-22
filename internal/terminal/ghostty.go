// Package terminal opens a command in a new terminal window on macOS.
package terminal

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	ghosttyID = "com.mitchellh.ghostty"
	// Ghostty runs a command in a new window through AppleScript only,
	// which it has since 1.3.0.
	ghosttyMinMajor, ghosttyMinMinor = 1, 3
	osascript                        = "/usr/bin/osascript"
	// checkTimeout bounds the lookup of Ghostty; openTimeout leaves time
	// to answer the macOS prompt whether shellight may control Ghostty.
	checkTimeout = 5 * time.Second
	openTimeout  = 2 * time.Minute
)

// findGhostty asks Launch Services, without launching anything, for the
// version of the Ghostty that AppleScript would talk to. It prints "" if
// none is installed.
const findGhostty = `ObjC.import("AppKit");
const url = $.NSWorkspace.sharedWorkspace.URLForApplicationWithBundleIdentifier("` + ghosttyID + `");
url.isNil() ? "" : ObjC.unwrap($.NSBundle.bundleWithURL(url).objectForInfoDictionaryKey("CFBundleShortVersionString")) || "unknown";`

// openGhostty opens a new Ghostty window that runs the command line in
// argv (through /bin/sh -c), keeps it open after the command ends, and
// brings it to front. The command comes in as an argument, so it is never
// part of the script's text.
const openGhostty = `on run argv
	tell application id "` + ghosttyID + `"
		set cfg to new surface configuration
		set command of cfg to item 1 of argv
		set wait after command of cfg to true
		new window with configuration cfg
		activate
	end tell
end run`

// GhosttyProblem returns why "Open shell" cannot use Ghostty, for the
// dashboard to show at the disabled button, or "" if it can.
func GhosttyProblem(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, osascript, "-l", "JavaScript", "-e", findGhostty).Output()
	version := strings.TrimSpace(string(out))
	switch {
	case err != nil || version == "":
		return "Open shell needs Ghostty 1.3 or later."
	case !ghosttySupported(version):
		return fmt.Sprintf("Open shell needs Ghostty 1.3 or later (installed: %s).", version)
	}
	return ""
}

// ghosttySupported reports whether Ghostty version runs a command in a new
// window. A version it cannot read, e.g. of a tip build, counts as
// supported: opening tells then.
func ghosttySupported(version string) bool {
	parts := strings.SplitN(version, ".", 3)
	if len(parts) < 2 {
		return true
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(strings.TrimRightFunc(parts[1], func(r rune) bool { return r < '0' || r > '9' }))
	if err1 != nil || err2 != nil {
		return true
	}
	return major > ghosttyMinMajor || major == ghosttyMinMajor && minor >= ghosttyMinMinor
}

// OpenGhostty opens a new Ghostty window running command (a line for
// /bin/sh -c) and brings Ghostty to front. Errors never contain command.
func OpenGhostty(ctx context.Context, command string) error {
	ctx, cancel := context.WithTimeout(ctx, openTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, osascript, "-e", openGhostty, command).CombinedOutput()
	if err == nil {
		return nil
	}
	msg := strings.TrimSpace(string(out))
	switch {
	case strings.Contains(msg, "-1743"): // errAEEventNotPermitted
		return errors.New("shellight may not control Ghostty. Allow it in System Settings › Privacy & Security › Automation")
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return errors.New("Ghostty did not answer in time")
	case msg != "":
		return fmt.Errorf("Ghostty: %s", msg)
	default:
		return fmt.Errorf("Ghostty: %w", err)
	}
}
