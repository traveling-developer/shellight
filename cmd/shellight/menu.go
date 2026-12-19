package main

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"net"
	"strconv"
	"strings"
	"time"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/traveling-developer/shellight/internal/gateway"
	"github.com/traveling-developer/shellight/internal/trayicon"
)

// Status dot colours for the white glyph (docs/design/README.md); busy and
// error are also the status shape colours of a dark menu.
var (
	unknownDot = trayicon.RGB{R: 0x9a, G: 0x9e, B: 0x95} // no result yet
	okDot      = trayicon.RGB{R: 0xb8, G: 0xe6, B: 0x2a}
	busyDot    = trayicon.RGB{R: 0xf2, G: 0xb8, B: 0x4b}
	errorDot   = trayicon.RGB{R: 0xff, G: 0x7a, B: 0x66}
)

// menuStale reports whether the menu, last rendered for last (nil before
// the first poll result), must be rebuilt for s. Poll also passes a round
// started by a kick whose status did not change, for the dashboard; such a
// round leaves the menu and the tray icon alone.
func menuStale(last *gateway.Status, s gateway.Status) bool {
	return last == nil || !s.Equal(*last)
}

// dot picks the status dot from the gateway health and the sandbox states,
// the worse of both: error if the gateway is unreachable or Unhealthy or a
// sandbox failed, busy if the gateway is Degraded or a sandbox is between
// phases, else ok. A stopped or suspended sandbox counts as settled, and a
// gateway without a health (Unknown) does not change the dot.
func dot(s gateway.Status) trayicon.RGB {
	if s.Err != nil {
		return errorDot
	}
	busy := false
	switch gateway.State(healthState(s.Info.Health)) {
	case gateway.StateError:
		return errorDot
	case gateway.StateBusy:
		busy = true
	}
	for _, sb := range s.Info.Sandboxes {
		switch sb.State {
		case gateway.StateError:
			return errorDot
		case gateway.StateBusy:
			busy = true
		}
	}
	if busy {
		return busyDot
	}
	return okDot
}

// shapeColours are the colours of the status shapes in a menu.
type shapeColours struct {
	ok, busy, error, stopped, suspended trayicon.RGB
}

// menuShapes are the status shapes of the menu's sandbox lines by state,
// and under healthNone that of a gateway without a health, for a light
// (false) and a dark (true) menu, in the colours of the design
// mockups. A menu item image does not follow the menu's appearance, so the
// menu is rebuilt when the system appearance changes.
var menuShapes = map[bool]map[gateway.State][]byte{
	false: statusShapes(shapeColours{
		ok:        trayicon.RGB{R: 0x3e, G: 0x6b, B: 0x00},
		busy:      trayicon.RGB{R: 0xb4, G: 0x56, B: 0x0b},
		error:     trayicon.RGB{R: 0xc4, G: 0x32, B: 0x1f},
		stopped:   trayicon.RGB{R: 0x8a, G: 0x8f, B: 0x86},
		suspended: trayicon.RGB{R: 0x4f, G: 0x5f, B: 0x7a},
	}),
	true: statusShapes(shapeColours{
		ok:        trayicon.RGB{R: 0xc6, G: 0xee, B: 0x5a},
		busy:      busyDot,
		error:     errorDot,
		stopped:   trayicon.RGB{R: 0x8a, G: 0x8f, B: 0x86},
		suspended: trayicon.RGB{R: 0x8e, G: 0x9c, B: 0xb8},
	}),
}

// statusShapes renders the status shape of each state.
func statusShapes(c shapeColours) map[gateway.State][]byte {
	return map[gateway.State][]byte{
		gateway.StateOK:        trayicon.StatusShape(trayicon.Circle, c.ok),
		gateway.StateBusy:      trayicon.StatusShape(trayicon.Ring, c.busy),
		gateway.StateError:     trayicon.StatusShape(trayicon.Triangle, c.error),
		gateway.StateStopped:   trayicon.StatusShape(trayicon.Square, c.stopped),
		gateway.StateSuspended: trayicon.StatusShape(trayicon.PauseBars, c.suspended),
		healthNone:             trayicon.StatusShape(trayicon.Ring, c.stopped),
	}
}

// connecting is the gateway line before the first poll result.
const connecting = "Gateway: connecting…"

// authLabel is an auth mode of the CLI config as shellight writes it. The
// SDK gives the mode none as an empty string.
func authLabel(mode string) string {
	switch mode {
	case "mtls":
		return "mTLS"
	case "":
		return "none"
	}
	return mode
}

// healthNone is the health state of a gateway whose health is Unknown or
// missing, i.e. no result yet. The menu draws it as a grey dashed ring.
const healthNone = "none"

// healthState sorts a gateway health into the state that picks its shape
// and colour: Healthy ok, Degraded busy, Unhealthy error; healthNone for
// Unknown and anything else.
func healthState(health string) string {
	switch v1.ServiceStatus(health) {
	case v1.ServiceStatusHealthy:
		return string(gateway.StateOK)
	case v1.ServiceStatusDegraded:
		return string(gateway.StateBusy)
	case v1.ServiceStatusUnhealthy:
		return string(gateway.StateError)
	}
	return healthNone
}

// healthShape is the status shape of a gateway health in a light or a dark
// menu.
func healthShape(health string, dark bool) []byte {
	return menuShapes[dark][gateway.State(healthState(health))]
}

// menuGatewayLine is the menu's gateway line of a reachable gateway:
// "Gateway: <name> · <Health> · v<version>", without the version if the
// gateway sends none.
func menuGatewayLine(s gateway.Status) string {
	line := "Gateway: " + s.Name + " · " + cmp.Or(s.Info.Health, string(v1.ServiceStatusUnknown))
	if v := strings.TrimPrefix(s.Info.Version, "v"); v != "" {
		line += " · v" + v
	}
	if untestedVersion(s.Info.Version, sdkVersion) {
		line += " · ⚠ untested version"
	}
	return line
}

// versionLine names the shellight build: its version, or the build ID of a
// dev build.
func versionLine(version, buildID string) string {
	if version == "dev" {
		return "shellight dev · " + buildID
	}
	return "shellight " + version
}

// edgeLines are the two lines that say what is wrong with the gateway if
// s.Err is set, and what the user can do, at now.
func edgeLines(s gateway.Status, now time.Time) (head, hint string) {
	var unsupported *gateway.UnsupportedAuthModeError
	switch {
	case s.Name == "":
		return "Gateway: not configured", "Set one up with the openshell CLI"
	case errors.As(s.Err, &unsupported):
		return "Gateway: " + s.Name + " — auth mode " + unsupported.Mode + " not supported",
			"Switch gateways with the openshell CLI"
	}
	head = "Gateway: " + s.Name + " unreachable"
	retry := fmt.Sprintf("every %d s", int(s.Retry.Round(time.Second)/time.Second))
	if s.LastSeen.IsZero() {
		return head, "Retrying " + retry
	}
	return head, "Last seen " + seenLabel(s.LastSeen, now) + " · retrying " + retry
}

// seenLabel formats a last seen time like createdLabel, but without
// "Today, ": "10:38", "Yesterday, 18:40", "3 Nov, 09:12".
func seenLabel(t, now time.Time) string {
	return strings.TrimPrefix(createdLabel(t, now), "Today, ")
}

// addStatus adds the gateway line, the sandboxes and the port forwards of s
// to m, with status shapes for a dark menu if dark is set, or the edge
// lines at now if the gateway has a problem. A click on a sandbox calls
// openSandbox with its workspace and name.
func addStatus(m *application.Menu, s gateway.Status, now time.Time, dark bool, openSandbox func(workspace, name string)) {
	if s.Err != nil {
		head, hint := edgeLines(s, now)
		m.Add(head).SetEnabled(false)
		m.Add(hint).SetEnabled(false)
		return
	}

	m.Add(menuGatewayLine(s)).SetBitmap(healthShape(s.Info.Health, dark)).SetEnabled(false)
	m.AddSeparator()
	if len(s.Info.Sandboxes) == 0 {
		m.Add("No sandboxes").SetEnabled(false)
	} else {
		m.Add("Sandboxes").SetEnabled(false)
	}
	var fwds []gateway.Forward
	for _, sb := range s.Info.Sandboxes {
		m.Add(sb.Name + " — " + sb.Phase).
			SetBitmap(menuShapes[dark][sb.State]).
			OnClick(func(*application.Context) { openSandbox(sb.Workspace, sb.Name) })
		fwds = append(fwds, sb.Forwards...)
	}
	fwds = append(fwds, s.OtherForwards...)

	switch {
	case s.ForwardErr != nil:
		m.AddSeparator()
		addLines(m.AddSubmenu("Port forwards: unavailable"), s.ForwardErr.Error())
	case len(fwds) > 0:
		m.AddSeparator()
		m.Add("Port forwards").SetEnabled(false)
		for _, f := range fwds {
			addForward(m, f)
		}
	}
}

// addForward adds a port forward as "host:port — sandbox", which opens it
// in the browser.
func addForward(m *application.Menu, f gateway.Forward) {
	hostPort, url := forwardTarget(f)
	m.Add(hostPort + " — " + f.Sandbox).OnClick(func(*application.Context) {
		if err := application.Get().Browser.OpenURL(url); err != nil {
			log.Printf("open %s: %v", url, err)
		}
	})
}

// forwardTarget returns what to open for a forward: its "host:port" and its
// http URL.
func forwardTarget(f gateway.Forward) (hostPort, url string) {
	hostPort = net.JoinHostPort(browseHost(f.Bind), strconv.Itoa(f.Port))
	return hostPort, "http://" + hostPort
}

// browseHost is the host to open a forward bound to bind: localhost for the
// loopback address, and for a wildcard address, which is not reachable as
// such. Other loopback addresses such as 127.0.0.2 stay, as localhost does
// not reach them.
func browseHost(bind string) string {
	switch bind {
	case "127.0.0.1", "::1", "0.0.0.0", "::":
		return "localhost"
	}
	return bind
}

// addLines adds text as disabled items, wrapped at word boundaries, so a
// long error does not make the menu very wide.
func addLines(m *application.Menu, text string) {
	for _, line := range wrap(text, 60) {
		m.Add(line).SetEnabled(false)
	}
}

// wrap splits text into lines of at most width runes where possible; a
// single longer word stays on its own line.
func wrap(text string, width int) []string {
	var lines []string
	line := ""
	for _, w := range strings.Fields(text) {
		switch {
		case line == "":
			line = w
		case len([]rune(line))+1+len([]rune(w)) <= width:
			line += " " + w
		default:
			lines = append(lines, line)
			line = w
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}
