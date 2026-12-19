package main

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/traveling-developer/shellight/internal/gateway"
	"github.com/traveling-developer/shellight/internal/trayicon"
)

func status(states ...gateway.State) gateway.Status {
	s := gateway.Status{Name: "gw"}
	for _, st := range states {
		s.Info.Sandboxes = append(s.Info.Sandboxes, gateway.Sandbox{Name: string(st), State: st})
	}
	return s
}

// withHealth returns s with the gateway health set.
func withHealth(s gateway.Status, health string) gateway.Status {
	s.Info.Health = health
	return s
}

func TestDot(t *testing.T) {
	tests := []struct {
		name string
		s    gateway.Status
		want trayicon.RGB
	}{
		{"unreachable", gateway.Status{Name: "gw", Err: errors.New("down")}, errorDot},
		{"no sandboxes", status(), okDot},
		{"all settled", status(gateway.StateOK, gateway.StateOK), okDot},
		{"one between phases", status(gateway.StateOK, gateway.StateBusy), busyDot},
		{"error wins", status(gateway.StateBusy, gateway.StateError, gateway.StateOK), errorDot},
		{"stopped and suspended are settled", status(gateway.StateOK, gateway.StateStopped, gateway.StateSuspended), okDot},
		{"healthy gateway", withHealth(status(gateway.StateOK), "Healthy"), okDot},
		{"degraded gateway", withHealth(status(gateway.StateOK), "Degraded"), busyDot},
		{"unhealthy gateway", withHealth(status(gateway.StateOK), "Unhealthy"), errorDot},
		{"unhealthy gateway without sandboxes", withHealth(status(), "Unhealthy"), errorDot},
		{"unknown health does not change the dot", withHealth(status(gateway.StateOK), "Unknown"), okDot},
		{"sandbox error wins over degraded gateway", withHealth(status(gateway.StateError), "Degraded"), errorDot},
		{"busy sandbox on a healthy gateway", withHealth(status(gateway.StateBusy), "Healthy"), busyDot},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := dot(tt.s); got != tt.want {
				t.Errorf("dot = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestMenuShapes(t *testing.T) {
	states := []gateway.State{gateway.StateOK, gateway.StateBusy, gateway.StateError,
		gateway.StateStopped, gateway.StateSuspended, healthNone}
	for _, dark := range []bool{false, true} {
		for _, st := range states {
			if len(menuShapes[dark][st]) == 0 {
				t.Errorf("no menu shape for state %q (dark %v)", st, dark)
			}
		}
	}
}

// labels returns the labels of m's items; "-" for a separator.
func labels(m *application.Menu) []string {
	var l []string
	for i := 0; m.ItemAt(i) != nil; i++ {
		if it := m.ItemAt(i); it.IsSeparator() {
			l = append(l, "-")
		} else {
			l = append(l, it.Label())
		}
	}
	return l
}

// noOpen is the sandbox click handler of the menu tests.
func noOpen(string, string) {}

func TestAddStatus(t *testing.T) {
	s := gateway.Status{Name: "gw", AuthMode: "mtls", Info: gateway.Info{
		Version: sdkVersion,
		Health:  "Healthy",
		Drivers: []string{"podman"},
		Sandboxes: []gateway.Sandbox{
			{Name: "probe", Workspace: "default", Phase: "Error", State: gateway.StateError, PolicyVersion: 1,
				Reason: "Canonical main process exited with status 3"},
			{Name: "web", Workspace: "default", Phase: "Ready", State: gateway.StateOK, Forwards: []gateway.Forward{
				{Workspace: "default", Sandbox: "web", Bind: "127.0.0.1", Port: 8080},
				{Workspace: "default", Sandbox: "web", Bind: "192.168.1.20", Port: 9000},
			}},
			{Name: "api", Workspace: "team", Phase: "Provisioning", State: gateway.StateBusy, Forwards: []gateway.Forward{
				{Workspace: "team", Sandbox: "api", Bind: "::", Port: 3000},
			}},
		},
	}, OtherForwards: []gateway.Forward{{Workspace: "default", Sandbox: "elsewhere", Bind: "::1", Port: 4096}}}
	m := application.NewMenu()
	addStatus(m, s, time.Now(), false, noOpen)
	want := []string{
		"Gateway: gw · Healthy · v" + strings.TrimPrefix(sdkVersion, "v"), "-",
		"Sandboxes", "probe — Error", "web — Ready", "api — Provisioning", "-",
		"Port forwards", "localhost:8080 — web", "192.168.1.20:9000 — web", "localhost:3000 — api",
		"localhost:4096 — elsewhere",
	}
	if got := labels(m); !reflect.DeepEqual(got, want) {
		t.Errorf("menu = %q, want %q", got, want)
	}
	if it := m.FindByLabel("probe — Error"); it.IsSubmenu() || !it.Enabled() {
		t.Error("sandbox line is a submenu or disabled")
	}
}

func TestAddStatusNoForwards(t *testing.T) {
	s := gateway.Status{Name: "gw", AuthMode: "plaintext", Info: gateway.Info{
		Sandboxes: []gateway.Sandbox{{Name: "web", Workspace: "default", Phase: "Ready", State: gateway.StateOK}},
	}}
	m := application.NewMenu()
	addStatus(m, s, time.Now(), false, noOpen)
	want := []string{"Gateway: gw · Unknown", "-", "Sandboxes", "web — Ready"}
	if got := labels(m); !reflect.DeepEqual(got, want) {
		t.Errorf("menu = %q, want %q", got, want)
	}
}

func TestAddStatusNoSandboxes(t *testing.T) {
	s := gateway.Status{Name: "gw", AuthMode: "none",
		OtherForwards: []gateway.Forward{{Sandbox: "elsewhere", Bind: "127.0.0.1", Port: 4096}}}
	m := application.NewMenu()
	addStatus(m, s, time.Now(), false, noOpen)
	want := []string{"Gateway: gw · Unknown", "-", "No sandboxes", "-",
		"Port forwards", "localhost:4096 — elsewhere"}
	if got := labels(m); !reflect.DeepEqual(got, want) {
		t.Errorf("menu = %q, want %q", got, want)
	}
}

func TestAddStatusError(t *testing.T) {
	now := time.Date(2026, 11, 11, 10, 40, 0, 0, time.Local)
	s := gateway.Status{Name: "local", Endpoint: "https://127.0.0.1:17690", Err: errors.New("connection refused"),
		LastSeen: time.Date(2026, 11, 11, 10, 38, 0, 0, time.Local), Retry: 5 * time.Second}
	m := application.NewMenu()
	addStatus(m, s, now, false, noOpen)
	want := []string{"Gateway: local unreachable", "Last seen 10:38 · retrying every 5 s"}
	if got := labels(m); !reflect.DeepEqual(got, want) {
		t.Errorf("menu = %q, want %q", got, want)
	}
	for i := range want {
		if item := m.ItemAt(i); item.Enabled() || item.GetSubmenu() != nil {
			t.Errorf("item %d is enabled or has a submenu", i)
		}
	}
}

func TestAddStatusForwardError(t *testing.T) {
	s := gateway.Status{Name: "gw", AuthMode: "mtls", Info: gateway.Info{
		Sandboxes: []gateway.Sandbox{{Name: "web", Workspace: "default", Phase: "Ready", State: gateway.StateOK}},
	}, ForwardErr: errors.New("openshell forward list: exit status 1")}
	m := application.NewMenu()
	addStatus(m, s, time.Now(), false, noOpen)
	want := []string{"Gateway: gw · Unknown", "-", "Sandboxes", "web — Ready", "-",
		"Port forwards: unavailable"}
	if got := labels(m); !reflect.DeepEqual(got, want) {
		t.Errorf("menu = %q, want %q", got, want)
	}
	sub := m.FindByLabel("Port forwards: unavailable").GetSubmenu()
	if got := labels(sub); !reflect.DeepEqual(got, []string{"openshell forward list: exit status 1"}) {
		t.Errorf("submenu = %q", got)
	}
}

func TestVersionLine(t *testing.T) {
	if got := versionLine("dev", "20261111-133000"); got != "shellight dev · 20261111-133000" {
		t.Errorf("dev build: %q", got)
	}
	if got := versionLine("0.1.0", "20261111-133000"); got != "shellight 0.1.0" {
		t.Errorf("release: %q", got)
	}
}

func TestBrowseHost(t *testing.T) {
	for bind, want := range map[string]string{
		"127.0.0.1": "localhost", "::1": "localhost", "0.0.0.0": "localhost", "::": "localhost",
		"127.0.0.2": "127.0.0.2", "192.168.1.20": "192.168.1.20", "fe80::1": "fe80::1",
	} {
		if got := browseHost(bind); got != want {
			t.Errorf("browseHost(%q) = %q, want %q", bind, got, want)
		}
	}
}

func TestWrap(t *testing.T) {
	got := wrap("aaa bbb  ccc dddddddddd e", 7)
	want := []string{"aaa bbb", "ccc", "dddddddddd", "e"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("wrap = %q, want %q", got, want)
	}
}

func TestEdgeLines(t *testing.T) {
	now := time.Date(2026, 11, 11, 10, 40, 0, 0, time.Local)
	down := errors.New("connection refused")
	tests := []struct {
		name       string
		s          gateway.Status
		head, hint string
	}{
		{"not configured", gateway.Status{Err: errors.New("no active gateway")},
			"Gateway: not configured", "Set one up with the openshell CLI"},
		{"auth mode not supported",
			gateway.Status{Name: "corp", Err: &gateway.UnsupportedAuthModeError{Mode: "oidc"},
				LastSeen: now.Add(-time.Minute), Retry: 5 * time.Second},
			"Gateway: corp — auth mode oidc not supported", "Switch gateways with the openshell CLI"},
		{"unreachable since start", gateway.Status{Name: "local", Err: down, Retry: 5 * time.Second},
			"Gateway: local unreachable", "Retrying every 5 s"},
		{"unreachable, last seen today",
			gateway.Status{Name: "local", Err: down, Retry: 5 * time.Second,
				LastSeen: time.Date(2026, 11, 11, 10, 38, 0, 0, time.Local)},
			"Gateway: local unreachable", "Last seen 10:38 · retrying every 5 s"},
		{"backing off, last seen yesterday",
			gateway.Status{Name: "local", Err: down, Retry: 30 * time.Second,
				LastSeen: time.Date(2026, 11, 10, 18, 40, 0, 0, time.Local)},
			"Gateway: local unreachable", "Last seen Yesterday, 18:40 · retrying every 30 s"},
		{"backing off since start", gateway.Status{Name: "local", Err: down, Retry: 30 * time.Second},
			"Gateway: local unreachable", "Retrying every 30 s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			head, hint := edgeLines(tt.s, now)
			if head != tt.head || hint != tt.hint {
				t.Errorf("edgeLines = %q, %q; want %q, %q", head, hint, tt.head, tt.hint)
			}
		})
	}
}

func TestHealthState(t *testing.T) {
	for health, want := range map[string]string{
		"Healthy":   "ok",
		"Degraded":  "busy",
		"Unhealthy": "error",
		"Unknown":   "none",
		"":          "none", // a gateway that sends no status
	} {
		if got := healthState(health); got != want {
			t.Errorf("healthState(%q) = %q, want %q", health, got, want)
		}
	}
}

func TestMenuGatewayLine(t *testing.T) {
	sdk := strings.TrimPrefix(sdkVersion, "v")
	for _, tc := range []struct {
		name, health, version, want string
	}{
		{"healthy", "Healthy", sdk, "Gateway: gw · Healthy · v" + sdk},
		{"degraded", "Degraded", sdk, "Gateway: gw · Degraded · v" + sdk},
		{"unhealthy", "Unhealthy", sdk, "Gateway: gw · Unhealthy · v" + sdk},
		{"no health", "", sdk, "Gateway: gw · Unknown · v" + sdk},
		{"version with v", "Healthy", "v" + sdk, "Gateway: gw · Healthy · v" + sdk},
		{"no version", "Healthy", "", "Gateway: gw · Healthy"},
		{"untested version", "Healthy", "99.0.0", "Gateway: gw · Healthy · v99.0.0 · ⚠ untested version"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The auth mode is not part of the line.
			s := gateway.Status{Name: "gw", AuthMode: "mtls",
				Info: gateway.Info{Health: tc.health, Version: tc.version}}
			if got := menuGatewayLine(s); got != tc.want {
				t.Errorf("menuGatewayLine = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestHealthShape(t *testing.T) {
	for health, state := range map[string]gateway.State{
		"Healthy":   gateway.StateOK,
		"Degraded":  gateway.StateBusy,
		"Unhealthy": gateway.StateError,
		"Unknown":   healthNone,
		"":          healthNone,
	} {
		for _, dark := range []bool{false, true} {
			if got := healthShape(health, dark); len(got) == 0 || !bytes.Equal(got, menuShapes[dark][state]) {
				t.Errorf("healthShape(%q, %v) is not the shape of state %q", health, dark, state)
			}
		}
	}
	// Unknown is a grey ring, not the amber one of Degraded.
	if bytes.Equal(healthShape("Unknown", true), healthShape("Degraded", true)) {
		t.Error("Unknown and Degraded share a shape")
	}
}

func TestMenuStale(t *testing.T) {
	s := status(gateway.StateOK)
	s.Round = 1
	if !menuStale(nil, s) {
		t.Error("first result: menu not rebuilt")
	}
	kicked := status(gateway.StateOK)
	kicked.Round = 2
	if menuStale(&s, kicked) {
		t.Error("kicked round with the same status: menu rebuilt")
	}
	changed := status(gateway.StateBusy)
	changed.Round = 3
	if !menuStale(&s, changed) {
		t.Error("changed status: menu not rebuilt")
	}
}
