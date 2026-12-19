package gateway

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"
	"github.com/ai-openshell/sdk-go/openshell/v1/fake"
	sdkgw "github.com/ai-openshell/sdk-go/openshell/v1/gateway"
	"github.com/ai-openshell/sdk-go/openshell/v1/types"
)

func TestFetch(t *testing.T) {
	created := time.Date(2026, 11, 8, 14, 20, 0, 0, time.UTC)
	f := fake.NewClient(fake.WithGatewayInfo(&types.GatewayInfo{
		Status:         types.ServiceStatusHealthy,
		Version:        "0.1.8",
		ComputeDrivers: []types.ComputeDriverInfo{{Name: "podman"}},
	}))
	f.AddSandbox("default", &types.Sandbox{
		Name: "ok", Workspace: "default", CreatedAt: created,
		Spec: types.SandboxSpec{Providers: []string{"github", "anthropic"},
			Template: &types.SandboxTemplate{Image: "ghcr.io/example/web:3"}},
		Status: types.SandboxStatus{Phase: types.SandboxReady, CurrentPolicyVersion: 2},
	})
	// As the test gateway reports a sandbox whose main process failed.
	f.AddSandbox("team", &types.Sandbox{
		Name: "broken", Workspace: "team", CreatedAt: created,
		Status: types.SandboxStatus{
			Phase: types.SandboxError,
			Conditions: []types.SandboxCondition{
				{Type: "Ready", Status: "False", Reason: "MainProcessFailed", Message: "Canonical main process exited with status 3"},
				{Type: "ConfigurationReady", Status: "True", Reason: "ConfigurationAccepted"},
			},
			CurrentPolicyVersion: 1,
			ExitCode:             new(int32(3)),
		},
	})
	f.AddSandbox("default", &types.Sandbox{
		Name: "another", Workspace: "default", CreatedAt: created,
		Status: types.SandboxStatus{Phase: types.SandboxProvisioning},
	})
	info, err := fetch(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	want := Info{
		Version: "0.1.8",
		Health:  "Healthy",
		Drivers: []string{"podman"},
		Sandboxes: []Sandbox{ // sorted by workspace, then name
			{Name: "another", Workspace: "default", Phase: "Provisioning", State: StateBusy, Created: created},
			{Name: "ok", Workspace: "default", Phase: "Ready", State: StateOK, Created: created, PolicyVersion: 2,
				Image: "ghcr.io/example/web:3", Providers: []string{"github", "anthropic"}},
			{Name: "broken", Workspace: "team", Phase: "Error", State: StateError, Created: created, PolicyVersion: 1,
				Reason: "Canonical main process exited with status 3", ExitCode: new(int32(3)), MainProcessFailed: true},
		},
	}
	if !reflect.DeepEqual(info, want) {
		t.Errorf("fetch =\n%+v\nwant\n%+v", info, want)
	}
}

func TestFetchError(t *testing.T) {
	f := fake.NewClient()
	f.Close() // a closed fake fails every call as unavailable
	if _, err := fetch(context.Background(), f); err == nil {
		t.Error("fetch: no error")
	}
}

func TestStatusEqual(t *testing.T) {
	base := Status{Name: "gw", Info: Info{Version: "0.1.8", Sandboxes: []Sandbox{{Name: "a", Phase: "Ready"}}}}
	same := Status{Name: "gw", Info: Info{Version: "0.1.8", Sandboxes: []Sandbox{{Name: "a", Phase: "Ready"}}}}
	if !base.Equal(same) {
		t.Error("equal statuses differ")
	}
	phase := same
	phase.Info.Sandboxes = []Sandbox{{Name: "a", Phase: "Error"}}
	if base.Equal(phase) {
		t.Error("phase change not seen")
	}
	down := Status{Name: "gw", Err: errors.New("down")}
	if base.Equal(down) || !down.Equal(Status{Name: "gw", Err: errors.New("down")}) {
		t.Error("errors compared wrongly")
	}
	fwdErr := same
	fwdErr.ForwardErr = errors.New("openshell CLI not found")
	if base.Equal(fwdErr) {
		t.Error("forward error not seen")
	}
	backoff := down
	backoff.Retry = pollBackoff
	if down.Equal(backoff) {
		t.Error("retry interval change not seen")
	}
	seen := down
	seen.LastSeen = time.Date(2026, 11, 11, 10, 38, 0, 0, time.UTC)
	if down.Equal(seen) || !seen.Equal(Status{Name: "gw", Err: errors.New("down"), LastSeen: seen.LastSeen.Local()}) {
		t.Error("last seen compared wrongly")
	}
}

func TestRetryAfter(t *testing.T) {
	for failures, want := range map[int]time.Duration{
		1: 5 * time.Second, 6: 5 * time.Second, 7: 30 * time.Second, 100: 30 * time.Second,
	} {
		if got := retryAfter(failures); got != want {
			t.Errorf("retryAfter(%d) = %v, want %v", failures, got, want)
		}
	}
}

func TestHistory(t *testing.T) {
	seen := time.Date(2026, 11, 11, 10, 38, 0, 0, time.UTC)
	down := errors.New("connection refused")
	var h history
	h.note(&Status{Name: "local", Endpoint: "https://127.0.0.1:17690"}, seen)
	for range quickRetries {
		h.note(&Status{Name: "local", Endpoint: "https://127.0.0.1:17690", Err: down}, seen)
	}
	s := Status{Name: "local", Endpoint: "https://127.0.0.1:17690", Err: down}
	if wait := h.note(&s, seen); wait != pollBackoff || s.Retry != pollBackoff || !s.LastSeen.Equal(seen) {
		t.Errorf("same gateway: wait %v, status %v / %v; want %v, last seen %v", wait, s.Retry, s.LastSeen, pollBackoff, seen)
	}

	// After a switch, the old gateway's contact and failures do not count.
	s = Status{Name: "corp", Endpoint: "https://corp.example:8080", Err: down}
	if wait := h.note(&s, seen); wait != pollEvery || s.Retry != pollEvery || !s.LastSeen.IsZero() {
		t.Errorf("switched gateway: wait %v, status %v / %v; want %v, no last seen", wait, s.Retry, s.LastSeen, pollEvery)
	}
}

func TestStateOf(t *testing.T) {
	cond := func(typ, status, reason, msg string) types.SandboxCondition {
		return types.SandboxCondition{Type: typ, Status: status, Reason: reason, Message: msg}
	}
	accepted := cond("ConfigurationReady", "True", "ConfigurationAccepted", "")
	// As gateways since 0.1.7 report a configuration they reject.
	rejectedMsg := "credentialed endpoint api.example.com:443\n  requires L7 inspection"
	rejected := []types.SandboxCondition{
		cond("Ready", "False", "ConfigurationInvalid", rejectedMsg),
		cond("ConfigurationReady", "False", "ConfigurationInvalid", rejectedMsg),
	}
	tests := []struct {
		name       string
		phase      types.SandboxPhase
		conds      []types.SandboxCondition
		state      State
		wantReason string
	}{
		{"error with message", types.SandboxError,
			[]types.SandboxCondition{accepted, cond("Ready", "False", "MainProcessFailed", "Canonical main process exited with status 3")},
			StateError, "Canonical main process exited with status 3"},
		{"error without message", types.SandboxError,
			[]types.SandboxCondition{cond("Ready", "False", "MainProcessFailed", "")},
			StateError, "MainProcessFailed"},
		{"error, all conditions true", types.SandboxError, []types.SandboxCondition{accepted}, StateError, ""},
		{"error without conditions", types.SandboxError, nil, StateError, ""},
		{"rejected configuration", types.SandboxProvisioning, rejected,
			StateError, "credentialed endpoint api.example.com:443 requires L7 inspection"},
		{"status in lower case", types.SandboxProvisioning,
			[]types.SandboxCondition{cond("ConfigurationReady", "true", "ConfigurationAccepted", "accepted"),
				cond("Ready", "false", "ConfigurationInvalid", "bad endpoint")},
			StateError, "bad endpoint"},
		{"true in lower case is no reason", types.SandboxStarting,
			[]types.SandboxCondition{cond("ConfigurationReady", "true", "ConfigurationAccepted", "accepted")},
			StateBusy, ""},
		// As the test gateway reports a stopped sandbox, started again with a
		// configuration it now rejects.
		{"rejected configuration while starting", types.SandboxStarting,
			[]types.SandboxCondition{
				cond("Ready", "False", "SupervisorNotConnected", "Backend ready; waiting for supervisor session"),
				cond("ConfigurationReady", "False", "ConfigurationInvalid", rejectedMsg),
			},
			StateError, "credentialed endpoint api.example.com:443 requires L7 inspection"},
		{"rejected configuration, only Ready", types.SandboxProvisioning, rejected[:1],
			StateError, "credentialed endpoint api.example.com:443 requires L7 inspection"},
		{"configuration not yet checked", types.SandboxProvisioning,
			[]types.SandboxCondition{cond("ConfigurationReady", "False", "ConfigurationPending",
				"Waiting for effective configuration validation before workload activation")},
			StateBusy, "Waiting for effective configuration validation before workload activation"},
		{"crash loop", types.SandboxStarting,
			[]types.SandboxCondition{accepted, cond("Ready", "False", "MainProcessRestartBackoff",
				"Canonical main process exited; restart 3 scheduled in 40 seconds")},
			StateBusy, "Canonical main process exited; restart 3 scheduled in 40 seconds"},
		{"busy, condition without message", types.SandboxProvisioning,
			[]types.SandboxCondition{cond("Ready", "False", "DependenciesNotReady", "")},
			StateBusy, ""},
		{"busy without conditions", types.SandboxStopping, nil, StateBusy, ""},
		{"starting", types.SandboxStarting, nil, StateBusy, ""},
		{"suspending", types.SandboxSuspending, nil, StateBusy, ""},
		{"deleting", types.SandboxDeleting, nil, StateBusy, ""},
		{"unknown phase", types.SandboxUnknown, nil, StateBusy, ""},
		{"ready ignores conditions", types.SandboxReady,
			[]types.SandboxCondition{cond("Ready", "False", "Whatever", "not shown")},
			StateOK, ""},
		{"stopped", types.SandboxStopped, nil, StateStopped, ""},
		{"completed", types.SandboxCompleted, nil, StateStopped, ""},
		{"suspended", types.SandboxSuspended, nil, StateSuspended, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state, reason := stateOf(types.SandboxStatus{Phase: tt.phase, Conditions: tt.conds})
			if state != tt.state || reason != tt.wantReason {
				t.Errorf("stateOf = %q, %q; want %q, %q", state, reason, tt.state, tt.wantReason)
			}
		})
	}
}

func TestClientConfig(t *testing.T) {
	mtls := &v1.TLSConfig{
		CAFile:   "/gw/mtls/ca.crt",
		CertFile: "/gw/mtls/tls.crt",
		KeyFile:  "/gw/mtls/tls.key",
	}
	tests := []struct {
		mode     sdkgw.AuthMode
		endpoint string
		want     v1.Config // zero if unsupported
	}{
		{sdkgw.AuthModeMTLS, "https://127.0.0.1:17690", v1.Config{Address: "https://127.0.0.1:17690", TLS: mtls}},
		{sdkgw.AuthModePlaintext, "http://127.0.0.1:17691", v1.Config{Address: "http://127.0.0.1:17691"}},
		{sdkgw.AuthModeNone, "http://127.0.0.1:8080", v1.Config{Address: "http://127.0.0.1:8080"}},
		{sdkgw.AuthModeOIDC, "https://gw.example:443", v1.Config{}},
		{sdkgw.AuthModeCloudflareJWT, "https://gw.example:443", v1.Config{}},
	}
	for _, tt := range tests {
		t.Run(string(tt.mode)+" "+tt.endpoint, func(t *testing.T) {
			got, err := clientConfig(&sdkgw.Config{Name: "gw", Endpoint: tt.endpoint, AuthMode: tt.mode, Dir: "/gw"})
			var unsupported *UnsupportedAuthModeError
			if tt.want == (v1.Config{}) {
				if !errors.As(err, &unsupported) || unsupported.Mode != string(tt.mode) {
					t.Errorf("err = %v, want unsupported auth mode %s", err, tt.mode)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("config = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// writeConfig writes a CLI config with one active gateway into a temp dir
// and points XDG_CONFIG_HOME at it.
func writeConfig(t *testing.T, metadata string) {
	t.Helper()
	xdg := t.TempDir()
	dir := filepath.Join(xdg, "openshell")
	gw := filepath.Join(dir, "gateways", "gw")
	if err := os.MkdirAll(gw, 0o700); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		filepath.Join(dir, "active_gateway"): "gw",
		filepath.Join(gw, "metadata.json"):   metadata,
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("XDG_CONFIG_HOME", xdg)
}

func TestGatewayType(t *testing.T) {
	tests := []struct {
		name, metadata, want string
	}{
		{"local", `{"gateway_endpoint":"http://127.0.0.1:1","is_remote":false}`, "local"},
		{"remote", `{"gateway_endpoint":"http://127.0.0.1:1","is_remote":true}`, "remote"},
		{"no is_remote", `{"gateway_endpoint":"http://127.0.0.1:1"}`, ""},
		{"null", `{"is_remote":null}`, ""},
		{"not a bool", `{"is_remote":"yes"}`, ""},
		{"no JSON", `is_remote`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "metadata.json"), []byte(tt.metadata), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := gatewayType(dir); got != tt.want {
				t.Errorf("gatewayType = %q, want %q", got, tt.want)
			}
		})
	}
	t.Run("no metadata.json", func(t *testing.T) {
		if got := gatewayType(t.TempDir()); got != "" {
			t.Errorf("gatewayType = %q, want none", got)
		}
	})
}

func TestCheckActive(t *testing.T) {
	writeConfig(t, `{"gateway_endpoint":"http://127.0.0.1:1"}`)
	if err := CheckActive("gw", "http://127.0.0.1:1"); err != nil {
		t.Errorf("CheckActive of the active gateway = %v", err)
	}
	for _, other := range [][2]string{{"other", "http://127.0.0.1:1"}, {"gw", "http://127.0.0.1:2"}, {"", ""}} {
		if err := CheckActive(other[0], other[1]); !errors.Is(err, ErrSwitched) {
			t.Errorf("CheckActive(%q, %q) = %v, want ErrSwitched", other[0], other[1], err)
		}
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := CheckActive("gw", "http://127.0.0.1:1"); err == nil || errors.Is(err, ErrSwitched) {
		t.Errorf("CheckActive without a config = %v, want the config error", err)
	}
}

func TestPollErrors(t *testing.T) {
	t.Run("no CLI config", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		if s := poll(context.Background()); s.Err == nil || s.Name != "" {
			t.Errorf("poll = %+v", s)
		}
	})
	t.Run("auth mode not supported", func(t *testing.T) {
		writeConfig(t, `{"gateway_endpoint":"https://gw.example:443","auth_mode":"oidc"}`)
		s := poll(context.Background())
		var unsupported *UnsupportedAuthModeError
		if !errors.As(s.Err, &unsupported) || s.Name != "gw" {
			t.Errorf("poll = %+v", s)
		}
	})
	t.Run("mTLS bundle missing", func(t *testing.T) {
		writeConfig(t, `{"gateway_endpoint":"https://127.0.0.1:17690","auth_mode":"mtls"}`)
		if s := poll(context.Background()); s.Err == nil || s.Name != "gw" {
			t.Errorf("poll = %+v", s)
		}
	})
}

// TestLive polls the mTLS test gateway (scripts/test-gateway.sh up):
//
//	SHELLIGHT_LIVE=1 go test ./internal/gateway -run Live -v
func TestLive(t *testing.T) {
	s := livePoll(t, "test-gateway", "shellight-test", "mtls")
	if _, _, ok := liveProposal(s); !ok {
		t.Error("no sandbox has a pending policy proposal with a review token; run scripts/test-gateway.sh propose")
	}
	if s.Info.Health != "Healthy" {
		t.Errorf("health = %q, want Healthy", s.Info.Health)
	}
	if !slices.ContainsFunc(s.Info.Sandboxes, func(sb Sandbox) bool { return sb.Image != "" }) {
		t.Error("no sandbox names its image")
	}
	if !usesProvider(s, "proptest-key") {
		t.Error("no sandbox uses a listed provider proptest-key of its workspace; run scripts/test-gateway.sh propose")
	}
	for _, p := range s.Info.Providers {
		if p.KeysErr != "" || p.ProfileErr != "" {
			t.Errorf("provider %s: keys: %s, profile: %s", p.Name, p.KeysErr, p.ProfileErr)
		}
		if p.Name == "proptest-key" && (p.Keys != 1 || p.Profile == nil || p.Profile.Required != 1 || p.Profile.Present != 1) {
			t.Errorf("provider proptest-key = %+v, profile %+v, want 1/1 required and 1 key", p, p.Profile)
		}
	}
}

// usesProvider reports whether s lists the provider name and a sandbox of
// its workspace that uses it.
func usesProvider(s Status, name string) bool {
	for _, p := range s.Info.Providers {
		if p.Name != name || p.Type == "" {
			continue
		}
		for _, sb := range s.Info.Sandboxes {
			if sb.Workspace == p.Workspace && slices.Contains(sb.Providers, name) {
				return true
			}
		}
	}
	return false
}

// TestLivePlaintext polls the test gateway without TLS (auth mode
// plaintext), which scripts/test-gateway.sh up starts next to the mTLS one.
func TestLivePlaintext(t *testing.T) {
	livePoll(t, "test-gateway-plaintext", "shellight-test-plaintext", "plaintext")
}

// livePoll runs one poll round with the CLI config of the test gateway in
// .dev/<dir> and checks that it reached the gateway named name with auth
// mode authMode.
func livePoll(t *testing.T, dir, name, authMode string) Status {
	t.Helper()
	if os.Getenv("SHELLIGHT_LIVE") == "" {
		t.Skip("set SHELLIGHT_LIVE=1 to run against the test gateway")
	}
	xdg, err := filepath.Abs(filepath.Join("../../.dev", dir, "cli-config"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", xdg)

	s := poll(context.Background())
	if s.Err != nil {
		t.Fatal(s.Err)
	}
	if s.Name != name || s.AuthMode != authMode || s.Info.Version == "" || len(s.Info.Drivers) == 0 {
		t.Errorf("status = %+v", s)
	}
	if s.Type != "local" || s.Source != "user" {
		t.Errorf("type = %q, source = %q, want local, user", s.Type, s.Source)
	}
	if s.ForwardErr != nil {
		t.Error(s.ForwardErr)
	}
	for _, sb := range s.Info.Sandboxes {
		if sb.ProposalErr != "" {
			t.Error(sb.ProposalErr)
		}
	}
	if s.ProviderErr != nil {
		t.Error(s.ProviderErr)
	}
	t.Logf("%+v", s)
	return s
}

// liveProposal returns a pending policy proposal that has a review token,
// and its sandbox.
func liveProposal(s Status) (Sandbox, PolicyProposal, bool) {
	for _, sb := range s.Info.Sandboxes {
		for _, p := range sb.Proposals {
			if p.ReviewToken != "" {
				return sb, p, true
			}
		}
	}
	return Sandbox{}, PolicyProposal{}, false
}
