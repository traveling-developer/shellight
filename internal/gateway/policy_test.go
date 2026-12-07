package gateway

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"
	"github.com/ai-openshell/sdk-go/openshell/v1/fake"
	"github.com/ai-openshell/sdk-go/openshell/v1/types"
)

// The cases of openshell-policy's provider_rule_name_sanitizes_provider_names,
// and more.
func TestProviderRuleName(t *testing.T) {
	for in, want := range map[string]string{
		"my-github":     "_provider_my_github",
		"Work GitHub!":  "_provider_work_github",
		"...":           "_provider_unnamed",
		"":              "_provider_unnamed",
		"__a__b__":      "_provider_a__b",
		"Ärger-1":       "_provider_rger_1", // one "_" per character, not per byte
		"proptest-key":  "_provider_proptest_key",
		"x.y_z":         "_provider_x_y_z",
		"ZZ top":        "_provider_zz_top",
		"émile":         "_provider_mile",
		"a b":           "_provider_a_b",
		"tab\tand\nnew": "_provider_tab_and_new",
	} {
		if got := providerRuleName(in); got != want {
			t.Errorf("providerRuleName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProviderRules(t *testing.T) {
	for _, tc := range []struct {
		name      string
		keys      []string
		providers []string
		want      map[string]string
	}{
		{
			name:      "one each",
			keys:      []string{"_provider_github", "_provider_anthropic", "agent_llm"},
			providers: []string{"anthropic", "github"},
			want:      map[string]string{"_provider_github": "github", "_provider_anthropic": "anthropic"},
		},
		{
			// my-github and my_github both sanitise to my_github; the
			// gateway gives the second the suffix _2.
			name:      "collision",
			keys:      []string{"_provider_my_github", "_provider_my_github_2"},
			providers: []string{"my-github", "my_github"},
			want:      map[string]string{"_provider_my_github": "my-github", "_provider_my_github_2": "my_github"},
		},
		{
			// One of the two has no rule, and which one cannot be told:
			// the key goes to neither.
			name:      "collision with a provider without a rule",
			keys:      []string{"_provider_my_github", "agent_llm"},
			providers: []string{"my-github", "my_github"},
			want:      map[string]string{},
		},
		{
			// expo has no rule; github's key is certain, the shared ones
			// are not.
			name:      "some without a rule",
			keys:      []string{"_provider_github", "_provider_a", "agent_llm"},
			providers: []string{"github", "expo", "a", "A"},
			want:      map[string]string{"_provider_github": "github"},
		},
		{
			// a_2 is a provider's base key and the suffixed key of the
			// shared a: whose it is cannot be told once a rule is missing.
			name:      "base key in a shared series",
			keys:      []string{"_provider_a", "_provider_a_2"},
			providers: []string{"a", "A", "a_2"},
			want:      map[string]string{},
		},
		{
			name:      "base key in a shared series, all with a rule",
			keys:      []string{"_provider_a", "_provider_a_2", "_provider_a_2_2"},
			providers: []string{"a", "A", "a_2"},
			want:      map[string]string{"_provider_a": "a", "_provider_a_2": "A", "_provider_a_2_2": "a_2"},
		},
		{
			name:      "three in a row",
			keys:      []string{"_provider_a", "_provider_a_2", "_provider_a_3"},
			providers: []string{"a", "A", "a!"},
			want:      map[string]string{"_provider_a": "a", "_provider_a_2": "A", "_provider_a_3": "a!"},
		},
		{
			name:      "no providers",
			keys:      []string{"_provider_github"},
			providers: nil,
			want:      map[string]string{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := providerRules(tc.keys, tc.providers); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("providerRules = %v, want %v", got, tc.want)
			}
		})
	}
}

// testPolicy has a provider rule, an approved
// proposal, a rule of the initial policy with L7 allow rules, one with an
// access preset, a hostless one and one without endpoints.
func testPolicy() *v1.SandboxPolicy {
	return &v1.SandboxPolicy{
		Filesystem: &v1.FilesystemPolicy{ReadOnly: []string{"/usr", "/etc"}, ReadWrite: []string{"/sandbox", "/tmp"}},
		NetworkPolicies: map[string]v1.NetworkPolicyRule{
			"_provider_expo_dev": {Name: "_provider_expo_dev",
				Endpoints: []v1.PolicyNetworkEndpoint{{Host: "api.expo.dev", Port: 443, Protocol: "graphql",
					Access: v1.NetworkAccessPresetReadOnly, ProviderCredentialed: true}},
				Binaries: []v1.PolicyNetworkBinary{{Path: "/usr/local/bin/node"}}},
			"allow_github_com_443": {Endpoints: []v1.PolicyNetworkEndpoint{{Host: "github.com", Port: 443}},
				Binaries: []v1.PolicyNetworkBinary{{Path: "/usr/bin/git"}, {Path: "/usr/local/bin/node"}}},
			"agent_llm": {Endpoints: []v1.PolicyNetworkEndpoint{{Host: "api.example-llm.com", Port: 443, Protocol: "rest",
				Access: v1.NetworkAccessPresetFull,
				Rules: []v1.L7Rule{
					{Allow: &v1.L7Allow{Method: "POST", Path: "/v1/messages"}},
					{Allow: &v1.L7Allow{Method: "GET", Path: "/v1/models"}},
				},
				DenyRules: []v1.L7DenyRule{{Method: "DELETE"}}}}},
			"docs": {Endpoints: []v1.PolicyNetworkEndpoint{{Host: "docs.example.dev", Ports: []uint32{80, 443},
				Protocol: "rest", Access: v1.NetworkAccessPresetReadOnly}}},
			"any_dns":                {Endpoints: []v1.PolicyNetworkEndpoint{{Port: 53, Protocol: "tcp"}, {}}},
			"empty":                  {},
			"_provider_proptest_key": {},
		},
	}
}

func TestPolicyOf(t *testing.T) {
	got := policyOf(testPolicy(), []string{"proptest-key", "expo-dev"}, []string{"allow_github_com_443", "gone"})
	want := Policy{
		ReadOnly:  []string{"/usr", "/etc"},
		ReadWrite: []string{"/sandbox", "/tmp"},
		Rules: []PolicyRule{ // sorted by name, without the rules without endpoints
			{Name: "_provider_expo_dev", Origin: OriginProvider, Provider: "expo-dev",
				Endpoints: []RuleEndpoint{{HostPort: "api.expo.dev:443", Layer: "L7 GraphQL · read-only"}},
				Binaries:  []string{"/usr/local/bin/node"}},
			{Name: "agent_llm", Origin: OriginInitial,
				Endpoints: []RuleEndpoint{{HostPort: "api.example-llm.com:443", Layer: "L7 REST · POST /v1/messages, GET /v1/models"}}},
			{Name: "allow_github_com_443", Origin: OriginProposal,
				Endpoints: []RuleEndpoint{{HostPort: "github.com:443", Layer: "L4"}},
				Binaries:  []string{"/usr/bin/git", "/usr/local/bin/node"}},
			{Name: "any_dns", Origin: OriginInitial,
				Endpoints: []RuleEndpoint{{HostPort: "*:53", Layer: "L4"}, {HostPort: "*", Layer: "L4"}}},
			{Name: "docs", Origin: OriginInitial,
				Endpoints: []RuleEndpoint{
					{HostPort: "docs.example.dev:80", Layer: "L7 REST · read-only"},
					{HostPort: "docs.example.dev:443", Layer: "L7 REST · read-only"},
				}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("policyOf =\n%+v\nwant\n%+v", got, want)
	}
}

// Without the approved proposals the origin of a rule that is not a
// provider's is unknown; a provider rule no provider matches still says
// provider.
func TestPolicyOfUnknownOrigins(t *testing.T) {
	got := policyOf(testPolicy(), nil, nil)
	for _, r := range got.Rules {
		want := ""
		if r.Name == "_provider_expo_dev" {
			want = OriginProvider
		}
		if r.Origin != want || r.Provider != "" {
			t.Errorf("rule %s: origin %q, provider %q; want origin %q, no provider", r.Name, r.Origin, r.Provider, want)
		}
	}
}

func TestPolicyOfCedar(t *testing.T) {
	sp := &v1.SandboxPolicy{
		CedarPolicy: &types.CedarPolicy{Source: "permit(principal, action, resource);"},
		ProviderCredentialRules: map[string]v1.NetworkPolicyRule{
			"_provider_github": {Endpoints: []v1.PolicyNetworkEndpoint{{Host: "api.github.com", Port: 443}}},
		},
	}
	if got, want := policyOf(sp, []string{"github"}, []string{}), (Policy{Cedar: true}); !reflect.DeepEqual(got, want) {
		t.Errorf("policyOf = %+v, want %+v", got, want)
	}
}

// withConfig wraps an SDK client (the fake's Config().GetSandbox is
// unimplemented) so that it returns cfg, or err if set.
type withConfig struct {
	v1.ClientInterface
	cfg *v1.SandboxConfig
	err error
}

func (c withConfig) Config() v1.ConfigInterface { return sandboxConfig{c.ClientInterface.Config(), c} }

type sandboxConfig struct {
	v1.ConfigInterface
	withConfig
}

func (c sandboxConfig) GetSandbox(context.Context, string, string) (*v1.SandboxConfig, error) {
	return c.cfg, c.err
}

func TestReadPolicy(t *testing.T) {
	loaded := time.Date(2026, 12, 7, 14, 12, 0, 0, time.UTC)
	f := fake.NewClient()
	f.AddRevision("default", "webdev", types.SandboxPolicyRevision{Version: 12, Status: types.PolicyLoadStatusSuperseded, LoadedAt: loaded.Add(-time.Hour)})
	f.AddRevision("default", "webdev", types.SandboxPolicyRevision{Version: 13, Status: types.PolicyLoadStatusLoaded, LoadedAt: loaded})
	f.AddRevision("default", "webdev", types.SandboxPolicyRevision{Version: 14, Status: types.PolicyLoadStatusPending})
	sdk := withConfig{ClientInterface: f, cfg: &v1.SandboxConfig{Policy: testPolicy(), PolicyVersion: 13}}
	of := PolicyOf{Workspace: "default", Name: "webdev", Version: 13, Approved: []string{}}
	read := func() Policy {
		t.Helper()
		p, err := readPolicy(context.Background(), sdk, of)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	if p := read(); p.Global || p.Version != 13 || p.Pending || !p.LastChange.Equal(loaded) || len(p.Rules) != 5 {
		t.Errorf("readPolicy = %+v, want v13 loaded at %v, 5 rules", p, loaded)
	}

	// The config returns version 14, not loaded yet: its rules show as
	// pending, without the last change of version 13.
	sdk.cfg.PolicyVersion = 14
	if p := read(); p.Version != 14 || !p.Pending || !p.LastChange.IsZero() {
		t.Errorf("readPolicy of a pending version = %+v, want v14 pending, no last change", p)
	}

	// Without a revision for the version the policy still shows.
	sdk.cfg.PolicyVersion, of.Version = 99, 99
	if p := read(); p.Version != 99 || p.Pending || !p.LastChange.IsZero() || len(p.Rules) != 5 {
		t.Errorf("readPolicy of an unknown version = %+v; want v99, no last change, 5 rules", p)
	}

	// Under a global policy the global version shows, with no last change.
	sdk.cfg.PolicyVersion, of.Version = 14, 13
	sdk.cfg.PolicySource, sdk.cfg.GlobalPolicyVersion = v1.PolicySourceGlobal, 7
	if p := read(); !p.Global || p.Version != 7 || p.Pending || !p.LastChange.IsZero() {
		t.Errorf("readPolicy of a global policy = %+v, want global v7, not pending, no last change", p)
	}

	sdk.cfg.Policy = nil
	if _, err := readPolicy(context.Background(), sdk, of); err == nil {
		t.Error("readPolicy without a policy did not fail")
	}

	sdk.err = &types.StatusError{Code: types.ErrorUnavailable, Message: "down"}
	if _, err := readPolicy(context.Background(), sdk, of); err == nil || !strings.Contains(err.Error(), "default/webdev") {
		t.Errorf("readPolicy error = %v, want one naming default/webdev", err)
	}
}

// TestLivePolicy reads the policy of each sandbox on the mTLS test gateway
// (scripts/test-gateway.sh propose).
func TestLivePolicy(t *testing.T) {
	s := livePoll(t, "test-gateway", "shellight-test", "mtls")
	if len(s.Info.Sandboxes) == 0 {
		t.Skip("no sandbox; run scripts/test-gateway.sh propose")
	}
	for _, sb := range s.Info.Sandboxes {
		p, err := ReadPolicy(context.Background(), PolicyOf{Workspace: sb.Workspace, Name: sb.Name,
			Version: sb.PolicyVersion, Providers: sb.Providers, Approved: []string{}})
		if err != nil {
			t.Errorf("%s: %v", sb.Name, err)
			continue
		}
		if sb.State == StateOK && !p.Global && !p.Pending && p.LastChange.IsZero() {
			t.Errorf("%s: no last change for loaded version %d", sb.Name, sb.PolicyVersion)
		}
		if len(p.ReadWrite) == 0 {
			t.Errorf("%s: no read-write paths", sb.Name)
		}
		t.Logf("%s v%d (runs v%d): %+v", sb.Name, p.Version, sb.PolicyVersion, p)
	}
}
