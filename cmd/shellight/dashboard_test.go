package main

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"

	"github.com/traveling-developer/shellight/internal/gateway"
)

func TestDashboardStatus(t *testing.T) {
	now := time.Date(2026, 11, 11, 10, 0, 0, 0, time.Local)
	cet := time.FixedZone("CET", 3600)
	reachable := gateway.Status{Name: "gw", AuthMode: "mtls", Type: "local", Source: "user", ForwardErr: errors.New("openshell forward list: exit status 1"),
		ServiceErr: errors.New("services: unavailable"), Info: gateway.Info{
			Version: "0.1.8", Health: "Healthy",
			Drivers: []string{"podman"},
			Sandboxes: []gateway.Sandbox{ // sorted by workspace, then name
				{Name: "a", Workspace: "default", Phase: "Ready", State: gateway.StateOK, PolicyVersion: 7,
					Image:    "ghcr.io/example/web:3",
					Created:  time.Date(2026, 11, 11, 9, 12, 0, 0, cet),
					Forwards: []gateway.Forward{{Bind: "127.0.0.1", Port: 5173}},
					Proposals: []gateway.PolicyProposal{
						{ID: "c2", RuleName: "allow_pypi_org_443", Binary: "/usr/bin/python3", Supersedes: "c0",
							Endpoints: []gateway.ProposalEndpoint{{HostPort: "pypi.org:443", Layer: "L7 REST · read-only",
								Path: "/simple/**", Allow: []string{"GET /simple/**"}, Deny: []string{"POST *"}}},
							Created: time.Date(2026, 11, 11, 9, 30, 0, 0, cet),
							Hits:    3, FirstSeen: time.Date(2026, 11, 11, 9, 29, 0, 0, cet), LastSeen: time.Date(2026, 11, 11, 9, 31, 0, 0, cet),
							Confidence: 65, Rationale: "pip reads the package index.",
							ReviewLabel: "application blocked", ReviewDetail: "Candidate cannot be applied: policy version changed",
							SecurityNotes: "Destination is a package registry.", ApplicationError: "policy version changed"},
						{ID: "c1", Endpoints: []gateway.ProposalEndpoint{{HostPort: "ports.ubuntu.com:80", Layer: "L4", TransportOnly: true}},
							Binary: "/usr/lib/apt/methods/http", ReviewToken: "9369a70aac1c"},
					},
					Decided: []gateway.DecidedProposal{
						{ID: "d2", RuleName: "allow_evil_example_443", Destination: "evil.example:443", Binary: "/usr/bin/curl", Decided: time.Date(2026, 11, 11, 9, 40, 0, 956e6, cet),
							Note: "not this host", ApplicationError: "policy version changed", ReviewToken: "5b1e"},
						{ID: "d1", Approved: true, Destination: "pypi.org:443", Binary: "/usr/bin/pip", Label: "auto-approved"},
					},
					Services: []gateway.Service{
						{Name: "", URL: "https://default--a.openshell.localhost:17690/"},
						{Name: "web", URL: "https://default--a--web.openshell.localhost:17690/"},
					}},
				// An automatic restart: the exit code of the last run is not shown.
				{Name: "b", Workspace: "default", Phase: "Starting", State: gateway.StateBusy, PolicyVersion: 1,
					ExitCode: new(int32(1)), MainProcessFailed: true,
					ProposalErr: "policy draft of default/b: unavailable",
					Reason:      "Canonical main process exited; restart 3 scheduled in 40 seconds",
					Created:     time.Date(2026, 11, 3, 9, 12, 0, 0, cet)},
				{Name: "c", Workspace: "team", Phase: "Provisioning", State: gateway.StateError, PolicyVersion: 2,
					Reason:  "credentialed endpoint api.example.com:443 requires L7 inspection",
					Created: time.Date(2026, 11, 10, 18, 40, 0, 0, cet)},
				{Name: "d", Workspace: "team", Phase: "Error", State: gateway.StateError,
					Reason: "Canonical main process exited with status 3", ExitCode: new(int32(3)), MainProcessFailed: true},
			},
		}}

	expires := time.Date(2026, 11, 11, 20, 0, 0, 0, cet)
	withProviders := gateway.Status{Name: "gw", AuthMode: "mtls", Info: gateway.Info{
		Version: "0.1.8", Health: "Healthy",
		Drivers: []string{"podman"},
		Sandboxes: []gateway.Sandbox{
			{Name: "a", Workspace: "team", Phase: "Ready", State: gateway.StateOK, PolicyVersion: 1,
				Created: time.Date(2026, 11, 11, 10, 0, 0, 0, cet), Providers: []string{"github", "anthropic"}},
		},
		Providers: []gateway.Provider{ // sorted by workspace, then name
			{Name: "anthropic", Workspace: "default", Type: "anthropic"},
			{Name: "github", Workspace: "team", Type: "github", ExpiresAt: expires},
		},
	}}

	// What the dashboard shows of the reachable gateways; only the one of
	// reachable has a known type and source.
	gw := DashboardGateway{Name: "gw", Health: "Healthy", HealthState: "ok", Version: "0.1.8", AuthMode: "mTLS",
		SDKVersion: strings.TrimPrefix(sdkVersion, "v")}
	typed := gw
	typed.Type, typed.Source = "local", "user"

	tests := []struct {
		name string
		s    *gateway.Status
		want DashboardStatus
	}{
		{"before the first poll", nil,
			DashboardStatus{Problem: "Gateway: connecting…", Workspaces: []DashboardWorkspace{}}},
		{"unreachable", &gateway.Status{Name: "gw", Endpoint: "https://127.0.0.1:17690", Err: errors.New("connection refused"),
			LastSeen: time.Date(2026, 11, 11, 9, 58, 0, 0, time.Local), Retry: 30 * time.Second},
			DashboardStatus{Gateway: DashboardGateway{Name: "gw"}, Problem: "Gateway: gw unreachable", Hint: "Last seen 09:58 · retrying every 30 s",
				Endpoint: "https://127.0.0.1:17690", Detail: "connection refused", Workspaces: []DashboardWorkspace{}}},
		{"not configured", &gateway.Status{Err: errors.New("gateway config: no active gateway")},
			DashboardStatus{Problem: "Gateway: not configured", Hint: "Set one up with the openshell CLI",
				Detail: "gateway config: no active gateway", Workspaces: []DashboardWorkspace{}}},
		{"no sandboxes", &gateway.Status{Name: "gw", AuthMode: "mtls", Info: gateway.Info{Version: "0.1.8", Health: "Healthy", Drivers: []string{"podman"}}},
			DashboardStatus{Gateway: gw, Workspaces: []DashboardWorkspace{}}},
		{"providers", &withProviders, DashboardStatus{
			Gateway: gw,
			Workspaces: []DashboardWorkspace{ // also those with providers only
				{Name: "default", Providers: []DashboardProvider{{Name: "anthropic", Profile: "anthropic (unprofiled)", CredentialKeys: "0 keys"}}},
				{Name: "team",
					Sandboxes: []DashboardSandbox{{Name: "a", Workspace: "team", Phase: "Ready", State: "ok", CanStop: true,
						Created: "2026-11-11T09:00:00Z", PolicyVersion: 1, Providers: []string{"github", "anthropic"}}},
					Providers: []DashboardProvider{{Name: "github", Profile: "github (unprofiled)", CredentialKeys: "0 keys", ExpiresAt: "2026-11-11T19:00:00Z"}}},
			},
		}},
		{"provider error", &gateway.Status{Name: "gw", AuthMode: "mtls", ProviderErr: errors.New("providers: unavailable"),
			Info: gateway.Info{Version: "0.1.8", Health: "Healthy", Drivers: []string{"podman"}}},
			DashboardStatus{Gateway: gw, ProviderErr: "providers: unavailable",
				Workspaces: []DashboardWorkspace{}}},
		{"grouped by workspace", &reachable, DashboardStatus{
			Gateway:    typed,
			ForwardErr: "openshell forward list: exit status 1",
			ServiceErr: "services: unavailable",
			Workspaces: []DashboardWorkspace{
				{Name: "default", Sandboxes: []DashboardSandbox{
					{Name: "a", Workspace: "default", Phase: "Ready", State: "ok", CanStop: true, Image: "ghcr.io/example/web:3",
						Created: "2026-11-11T08:12:00Z", PolicyVersion: 7,
						Forwards: []DashboardForward{{HostPort: "localhost:5173", URL: "http://localhost:5173", Port: 5173}},
						Proposals: []DashboardProposal{
							{ID: "c2", RuleName: "allow_pypi_org_443", Binary: "/usr/bin/python3", Created: "2026-11-11T08:30:00Z",
								Endpoints: []DashboardEndpoint{{HostPort: "pypi.org:443", Layer: "L7 REST · read-only",
									Path: "/simple/**", Allow: []string{"GET /simple/**"}, Deny: []string{"POST *"}}},
								Hits: 3, FirstSeen: "2026-11-11T08:29:00Z", LastSeen: "2026-11-11T08:31:00Z",
								Confidence: 65, Rationale: "pip reads the package index.",
								ReviewLabel: "application blocked", ReviewDetail: "Candidate cannot be applied: policy version changed",
								SecurityNotes: "Destination is a package registry.", ApplicationError: "policy version changed"},
							{ID: "c1", Endpoints: []DashboardEndpoint{{HostPort: "ports.ubuntu.com:80", Layer: "L4", TransportOnly: true}}, Binary: "/usr/lib/apt/methods/http",
								ReviewToken: "9369a70aac1c"},
						},
						Decided: []DashboardDecided{
							{ID: "d2", RuleName: "allow_evil_example_443", Destination: "evil.example:443", Binary: "/usr/bin/curl", DecidedAt: "2026-11-11T08:40:00.956Z",
								Note: "not this host", Blocked: true, ReviewToken: "5b1e"},
							{ID: "d1", Approved: true, Destination: "pypi.org:443", Binary: "/usr/bin/pip", Label: "auto-approved"},
						},
						Services: []DashboardService{
							{Name: "-", URL: "https://default--a.openshell.localhost:17690/"},
							{Name: "web", URL: "https://default--a--web.openshell.localhost:17690/"},
						}},
					{Name: "b", Workspace: "default", Phase: "Starting", State: "busy", Created: "2026-11-03T08:12:00Z", PolicyVersion: 1,
						Reason:      "Canonical main process exited; restart 3 scheduled in 40 seconds",
						ProposalErr: "policy draft of default/b: unavailable"},
				}},
				{Name: "team", Sandboxes: []DashboardSandbox{
					{Name: "c", Workspace: "team", Phase: "Provisioning", State: "error", Created: "2026-11-10T17:40:00Z", PolicyVersion: 2,
						Reason: "credentialed endpoint api.example.com:443 requires L7 inspection"},
					{Name: "d", Workspace: "team", Phase: "Error", State: "error",
						Reason: "Canonical main process exited with status 3", ExitCode: new(int32(3)), CanStop: true, CanStart: true},
				}},
			},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := dashboardStatus(tt.s, now); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("dashboardStatus =\n%+v\nwant\n%+v", got, tt.want)
			}
		})
	}
}

func TestDashboardProvider(t *testing.T) {
	prof := gateway.ProviderProfile{Name: "GitHub", Category: "source control", Required: 1, Present: 1, Endpoints: 3, Binaries: 2}
	llm := gateway.ProviderProfile{Name: "LLM", Category: "inference", Endpoints: 1, Inference: true}
	both := prof
	both.Binaries, both.Inference = 1, true
	tests := []struct {
		name string
		p    gateway.Provider
		want DashboardProvider
	}{
		{"profile", gateway.Provider{Name: "p", Type: "github", Keys: 1, Profile: &prof},
			DashboardProvider{Name: "p", Profile: "GitHub", Category: "source control", Credentials: "1/1 required", CredentialKeys: "1 key",
				Endpoints: "3 endpoints", Binaries: "2 binaries"}},
		{"nothing required, no binaries", gateway.Provider{Name: "p", Type: "llm", Keys: 2, Profile: &llm},
			DashboardProvider{Name: "p", Profile: "LLM", Category: "inference", Credentials: "none required", CredentialKeys: "2 keys",
				Endpoints: "1 endpoint", Binaries: "inference"}},
		{"keys not read", gateway.Provider{Name: "p", Type: "github", KeysErr: "no CLI", Profile: &both},
			DashboardProvider{Name: "p", Profile: "GitHub", Category: "source control", CredentialErr: "no CLI",
				Endpoints: "3 endpoints", Binaries: "1 binary · inference"}},
		{"profiles not read", gateway.Provider{Name: "p", Type: "github", Keys: 1, ProfileErr: "boom"},
			DashboardProvider{Name: "p", Profile: "github", ProfileErr: "boom", CredentialKeys: "1 key"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := dashboardProvider(tt.p); got != tt.want {
				t.Errorf("dashboardProvider =\n%+v\nwant\n%+v", got, tt.want)
			}
		})
	}
}

func TestCreatedLabel(t *testing.T) {
	at := func(y int, m time.Month, d, h, min int) time.Time {
		return time.Date(y, m, d, h, min, 0, 0, time.Local)
	}
	now, newYear := at(2026, 11, 11, 10, 42), at(2027, 1, 1, 8, 0)
	tests := []struct {
		now, t time.Time
		want   string
	}{
		{now, at(2026, 11, 11, 0, 0), "Today, 00:00"},
		{now, at(2026, 11, 11, 9, 12), "Today, 09:12"},
		{now, at(2026, 11, 10, 23, 59), "Yesterday, 23:59"},
		{now, at(2026, 11, 10, 0, 0), "Yesterday, 00:00"},
		{now, at(2026, 11, 9, 23, 59), "9 Nov, 23:59"},
		{now, at(2026, 1, 3, 9, 12), "3 Jan, 09:12"},
		{now, at(2025, 12, 31, 18, 40), "31 Dec 2025, 18:40"},
		{now, at(2026, 11, 12, 8, 0), "12 Nov, 08:00"},          // clock skew: in the future
		{now, at(2026, 11, 11, 9, 12).UTC(), "Today, 09:12"},    // shown in local time
		{newYear, at(2026, 12, 31, 18, 40), "Yesterday, 18:40"}, // across new year
	}
	for _, tt := range tests {
		if got := createdLabel(tt.t, tt.now); got != tt.want {
			t.Errorf("createdLabel(%v, now %v) = %q, want %q", tt.t, tt.now, got, tt.want)
		}
	}
}

func TestActionError(t *testing.T) {
	stale := &v1.StatusError{Code: v1.ErrorConflict, GRPCCode: 9,
		Message: "review token does not match the fetched proposal; refetch and review again"}
	tests := []struct {
		err  error
		want string
	}{
		{nil, ""},
		{fmt.Errorf("wrapped: %w", stale),
			"Approve failed: gateway returned “review token does not match the fetched proposal; refetch and review again”. Try again."},
		{&v1.StatusError{Code: v1.ErrorDeadlineExceeded, Message: "context deadline exceeded"},
			"Approve failed: the gateway did not answer in time. Try again."},
		{errors.New("gateway config: no active gateway"), "Approve failed: gateway config: no active gateway. Try again."},
	}
	for _, tt := range tests {
		if got := actionError("Approve", tt.err); got != tt.want {
			t.Errorf("actionError(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
}

func TestRestartError(t *testing.T) {
	refused := &v1.StatusError{Code: v1.ErrorConflict, Message: "refused"}
	tests := []struct {
		err  error
		want string
	}{
		{nil, ""},
		{refused, "Restart failed: gateway returned “refused”. Try again."},
		{&gateway.NotStartedError{Stopped: true, Err: refused},
			"Restart failed: the sandbox stopped, but the start failed: gateway returned “refused”. Use Start."},
		{&gateway.NotStartedError{Err: errors.New("the sandbox is gone; it was not started")},
			"Restart failed: the sandbox is gone; it was not started."},
	}
	for _, tt := range tests {
		if got := restartError(tt.err); got != tt.want {
			t.Errorf("restartError(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
}
