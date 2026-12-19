package main

import (
	"errors"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/traveling-developer/shellight/internal/gateway"
)

func TestUntestedVersion(t *testing.T) {
	tests := []struct {
		gw, sdk string
		want    bool
	}{
		{"0.1.9", "v0.1.9", false},
		{"0.1.12", "v0.1.9", false}, // patch is ignored
		{"0.2.0", "v0.1.9", true},
		{"1.1.0", "v0.1.9", true},
		{"v0.1.0", "0.1.9", false},
		{"0.2.0-dev.3+g1a2b", "v0.1.9", true},
		{"0.1.9+abc", "v0.1.9", false},
		{"0.1.9", "v0.1.10-0.20261101120000-abcdef123456", false}, // pseudo-version
		{"0.2", "v0.1.9", true},
		{"", "v0.1.9", false},
		{"dev", "v0.1.9", false},
		{"0.2.0", "", false},
		{"0.2.0", "(devel)", false},
		{"0.x.0", "v0.1.9", false},
		{"1", "v0.1.9", false},
		{"-1.2.0", "v0.1.9", false},
	}
	for _, tt := range tests {
		if got := untestedVersion(tt.gw, tt.sdk); got != tt.want {
			t.Errorf("untestedVersion(%q, %q) = %v, want %v", tt.gw, tt.sdk, got, tt.want)
		}
	}
}

func TestVersionHint(t *testing.T) {
	if got := versionHint("0.1.9", "v0.1.9"); got != "" {
		t.Errorf("same minor: got %q, want none", got)
	}
	want := "Untested gateway version 0.2.0 – shellight is built for OpenShell 0.1.9."
	if got := versionHint("0.2.0", "v0.1.9"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// A pseudo-version names no release; only major.minor is shown.
	want = "Untested gateway version 0.2.0 – shellight is built for OpenShell 0.1."
	if got := versionHint("0.2.0", "v0.1.10-0.20261101120000-abcdef123456"); got != want {
		t.Errorf("pseudo-version: got %q, want %q", got, want)
	}
}

func TestDepVersion(t *testing.T) {
	tests := []struct {
		name string
		dep  debug.Module
		want string
	}{
		{"plain", debug.Module{Version: "v0.1.9"}, "v0.1.9"},
		{"replaced by a version", debug.Module{Version: "v0.1.9", Replace: &debug.Module{Version: "v0.2.0"}}, "v0.2.0"},
		{"replaced by a directory", debug.Module{Version: "v0.1.9", Replace: &debug.Module{Path: "../sdk-go"}}, "v0.1.9"},
	}
	for _, tt := range tests {
		if got := depVersion(&tt.dep); got != tt.want {
			t.Errorf("%s: depVersion = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestSDKVersionKnown(t *testing.T) {
	// Tests are built with module info, so the SDK must be found.
	if _, _, ok := majorMinor(sdkVersion); !ok {
		t.Errorf("sdkVersion = %q, want a parseable version", sdkVersion)
	}
}

func TestUntestedGatewayShown(t *testing.T) {
	s := gateway.Status{Name: "local", AuthMode: "mtls", Info: gateway.Info{Version: "99.0.0"}}
	if got, want := menuGatewayLine(s), "Gateway: local · Unknown · v99.0.0 · ⚠ untested version"; got != want {
		t.Errorf("menu line = %q, want %q", got, want)
	}
	if got := dashboardStatus(&s, time.Now()).VersionHint; !strings.Contains(got, "Untested gateway version 99.0.0") {
		t.Errorf("dashboard hint = %q, want the untested version", got)
	}

	if !dashboardStatus(&s, time.Now()).Gateway.Untested {
		t.Error("dashboard gateway is not marked untested")
	}

	// An unreachable gateway shows no hint, even with a known version.
	s.Err = errors.New("connection refused")
	if got := dashboardStatus(&s, time.Now()).VersionHint; got != "" {
		t.Errorf("unreachable: dashboard hint = %q, want none", got)
	}
}

func TestCLINotice(t *testing.T) {
	const hint = "shellight expects openshell CLI 0.1.12; other versions can cause errors. Please install 0.1.12."
	tests := []struct {
		name, cli string
		err       error
		sdk       string
		want      notification
		ok        bool
	}{
		{"same", "0.1.12", nil, "v0.1.12", notification{}, false},
		{"older patch", "0.1.11", nil, "v0.1.12", notification{ID: "cli-version", Title: "openshell CLI 0.1.11 instead of 0.1.12", Body: hint}, true},
		{"newer minor", "0.2.0", nil, "v0.1.12", notification{ID: "cli-version", Title: "openshell CLI 0.2.0 instead of 0.1.12", Body: hint}, true},
		{"dev build", "0.1.12-dev.3+g1a2b", nil, "v0.1.12", notification{ID: "cli-version", Title: "openshell CLI 0.1.12-dev.3+g1a2b instead of 0.1.12", Body: hint}, true},
		{"not found", "", errors.New("openshell CLI not found on PATH"), "v0.1.12",
			notification{ID: "cli-version", Title: "openshell CLI version unknown", Body: "openshell CLI not found on PATH. " + hint}, true},
		{"sdk unknown", "0.1.11", nil, "", notification{}, false},
		{"sdk devel", "0.1.11", nil, "(devel)", notification{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := cliNotice(tt.cli, tt.err, tt.sdk)
			if ok != tt.ok || got.ID != tt.want.ID || got.Title != tt.want.Title || got.Body != tt.want.Body || got.Data != nil {
				t.Errorf("cliNotice = %+v, %v; want %+v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}
