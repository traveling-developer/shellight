package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"
	"github.com/ai-openshell/sdk-go/openshell/v1/fake"
	"github.com/ai-openshell/sdk-go/openshell/v1/types"
)

// profileClient is a fake client with provider profiles, which the SDK's
// fake does not support: those of each workspace, or an error.
type profileClient struct {
	v1.ClientInterface
	profiles map[string][]*types.ProviderProfile
	errs     map[string]error
}

func (c profileClient) Providers() v1.ProviderInterface {
	return profileProviders{c.ClientInterface.Providers(), c}
}

type profileProviders struct {
	v1.ProviderInterface
	c profileClient
}

func (p profileProviders) Profiles() v1.ProfileInterface {
	return profileLists{p.ProviderInterface.Profiles(), p.c}
}

type profileLists struct {
	v1.ProfileInterface
	c profileClient
}

func (p profileLists) ListAll(_ context.Context, workspace string, _ ...v1.ListOptions) ([]*types.ProviderProfile, error) {
	return p.c.profiles[workspace], p.c.errs[workspace]
}

const providerListArgs = "provider list --gateway=gw --all-workspaces --output=json"

func TestFetchProviders(t *testing.T) {
	soon := time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)
	later := soon.Add(48 * time.Hour)
	f := fake.NewClient()
	add := func(ws, name, typ string, spec types.ProviderSpec) {
		f.AddProvider(ws, &types.Provider{Name: name, Workspace: ws, Type: typ, Spec: spec})
	}
	// A later SDK may fill in the values: they must not get through.
	add("team", "github", "github", types.ProviderSpec{
		Credentials:         map[string]string{"GITHUB_TOKEN": "ghp_secret", "GH_APP_KEY": "app_secret"},
		Config:              map[string]string{"org": "config_secret"},
		CredentialExpiresAt: map[string]time.Time{"GITHUB_TOKEN": later, "GH_APP_KEY": soon},
	})
	add("default", "llm", "anthropic", types.ProviderSpec{ProfileWorkspace: "default"})
	add("default", "aws", "aws", types.ProviderSpec{})
	add("down", "x", "github", types.ProviderSpec{})

	platform := &types.ProviderProfile{ID: "github", DisplayName: "GitHub", Category: types.ProfileCategorySourceControl, Scope: "platform",
		Credentials: []types.ProfileCredential{
			{Name: "token", EnvVars: []string{"GH_TOKEN", "GITHUB_TOKEN"}, Required: true},
			{Name: "app", EnvVars: []string{"OTHER"}, Required: true},
			{Name: "optional", EnvVars: []string{"GH_APP_KEY"}},
		},
		Endpoints: make([]types.NetworkEndpoint, 3), Binaries: make([]types.NetworkBinary, 2)}
	sdk := profileClient{ClientInterface: f,
		profiles: map[string][]*types.ProviderProfile{
			"team": {platform},
			"default": {
				{ID: "anthropic", DisplayName: "Platform's", Scope: "platform"},
				{ID: "anthropic", Scope: "workspace", Category: types.ProfileCategoryInference, InferenceCapable: true},
			},
		},
		errs: map[string]error{"down": errors.New("boom")},
	}
	fakeCLI(t, providerListArgs, `{"next_page_token":"","providers":[`+
		`{"name":"github","workspace":"team","credential_keys":["GITHUB_TOKEN","GH_APP_KEY"]},`+
		`{"name":"llm","workspace":"default","credential_keys":["ANTHROPIC_API_KEY"]},`+
		`{"name":"x","workspace":"down","credential_keys":["K"]}]}`, "", 0)

	got, err := fetchProviders(context.Background(), sdk, "gw")
	if err != nil {
		t.Fatal(err)
	}
	want := []Provider{ // sorted by workspace, then name
		{Name: "aws", Workspace: "default", Type: "aws", KeysErr: "openshell provider list: provider not listed"},
		{Name: "llm", Workspace: "default", Type: "anthropic", Keys: 1,
			Profile: &ProviderProfile{Name: "anthropic", Category: "inference", Inference: true}}, // the workspace's before the platform's
		{Name: "x", Workspace: "down", Type: "github", Keys: 1, ProfileErr: "provider profiles of down: boom"},
		{Name: "github", Workspace: "team", Type: "github", ExpiresAt: soon, Keys: 2,
			Profile: &ProviderProfile{Name: "GitHub", Category: "source control", Required: 2, Present: 1, Endpoints: 3, Binaries: 2}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("fetchProviders =\n%+v\nwant\n%+v", got, want)
	}
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "secret") {
		t.Errorf("a credential or config value got through: %s", b)
	}
}

func TestFetchProvidersWithoutCLI(t *testing.T) {
	f := fake.NewClient()
	f.AddProvider("team", &types.Provider{Name: "p", Workspace: "team", Type: "t"})
	fakeCLI(t, providerListArgs, "", "boom", 1)
	got, err := fetchProviders(context.Background(), profileClient{ClientInterface: f}, "gw")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.Contains(got[0].KeysErr, "boom") || got[0].ProfileErr != "" {
		t.Errorf("fetchProviders = %+v, want the provider with stderr in KeysErr", got)
	}
}

func TestFetchProvidersWithoutCredentialKeys(t *testing.T) {
	f := fake.NewClient()
	f.AddProvider("team", &types.Provider{Name: "p", Workspace: "team", Type: "t"})
	fakeCLI(t, providerListArgs, `{"providers":[{"name":"p","workspace":"team"}]}`, "", 0)
	got, err := fetchProviders(context.Background(), profileClient{ClientInterface: f}, "gw")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.Contains(got[0].KeysErr, "no credential_keys") {
		t.Errorf("fetchProviders = %+v, want the provider with the missing field in KeysErr", got)
	}
}

// slowClient is a profileClient whose provider and profile lists take delay.
type slowClient struct {
	profileClient
	delay time.Duration
}

func (c slowClient) Providers() v1.ProviderInterface {
	return slowProviders{c.profileClient.Providers(), c.delay}
}

type slowProviders struct {
	v1.ProviderInterface
	delay time.Duration
}

func (p slowProviders) ListAll(ctx context.Context, workspace string, opts ...v1.ListOptions) ([]*types.Provider, error) {
	if err := wait(ctx, p.delay); err != nil {
		return nil, err
	}
	return p.ProviderInterface.ListAll(ctx, workspace, opts...)
}

func (p slowProviders) Profiles() v1.ProfileInterface {
	return slowProfiles{p.ProviderInterface.Profiles(), p.delay}
}

type slowProfiles struct {
	v1.ProfileInterface
	delay time.Duration
}

func (p slowProfiles) ListAll(ctx context.Context, workspace string, opts ...v1.ListOptions) ([]*types.ProviderProfile, error) {
	if err := wait(ctx, p.delay); err != nil {
		return nil, err
	}
	return p.ProfileInterface.ListAll(ctx, workspace, opts...)
}

func wait(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func TestFetchProvidersTimeouts(t *testing.T) {
	fakeCLI(t, providerListArgs, `{"providers":[{"name":"p","workspace":"team","credential_keys":["K"]}]}`, "", 0)
	for _, tc := range []struct {
		name  string
		delay time.Duration
		ok    bool
	}{
		{"each step has its own", fetchTimeout * 3 / 5, true},
		{"a hanging list ends", 2 * fetchTimeout, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := fake.NewClient()
				f.AddProvider("team", &types.Provider{Name: "p", Workspace: "team", Type: "t"})
				got, err := fetchProviders(context.Background(), slowClient{profileClient{ClientInterface: f}, tc.delay}, "gw")
				if !tc.ok {
					if !errors.Is(err, context.DeadlineExceeded) {
						t.Errorf("error = %v, want deadline exceeded", err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if len(got) != 1 || got[0].ProfileErr != "" || got[0].KeysErr != "" || got[0].Keys != 1 {
					t.Errorf("fetchProviders = %+v, want the provider without errors", got)
				}
			})
		})
	}
}

// The CLI would prefer the endpoint in the environment to --gateway.
func TestListCredentialKeysIgnoresEndpointEnv(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
[ -z "${OPENSHELL_GATEWAY_ENDPOINT+x}" ] || { echo "endpoint set" >&2; exit 1; }
[ "$KEPT" = yes ] || { echo "environment lost" >&2; exit 1; }
echo '{"providers":[]}'
`
	if err := os.WriteFile(filepath.Join(dir, "openshell"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("OPENSHELL_GATEWAY_ENDPOINT", "http://127.0.0.1:1")
	t.Setenv("KEPT", "yes")
	if _, err := listCredentialKeys(context.Background(), "gw"); err != nil {
		t.Error(err)
	}
}

func TestListCredentialKeysPages(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
case "$*" in
*--page-token=p2) echo '{"next_page_token":"","providers":[{"name":"b","workspace":"w","credential_keys":[]}]}' ;;
*) echo '{"next_page_token":"p2","providers":[{"name":"a","workspace":"w","credential_keys":["K"]}]}' ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "openshell"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	got, err := listCredentialKeys(context.Background(), "gw")
	if err != nil {
		t.Fatal(err)
	}
	want := map[providerKey][]string{{"w", "a"}: {"K"}, {"w", "b"}: {}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("listCredentialKeys = %v, want %v", got, want)
	}
}

func TestFetchProvidersError(t *testing.T) {
	f := fake.NewClient()
	f.Close() // a closed fake fails every call as unavailable
	if _, err := fetchProviders(context.Background(), f, "gw"); err == nil {
		t.Error("fetchProviders: no error")
	}
}

func TestFirstExpiry(t *testing.T) {
	a := time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)
	b := a.Add(time.Hour)
	for _, tc := range []struct {
		expires map[string]time.Time
		want    time.Time
	}{
		{nil, time.Time{}},
		{map[string]time.Time{"K": {}}, time.Time{}},
		{map[string]time.Time{"K": b, "L": a, "M": {}}, a},
	} {
		if got := firstExpiry(tc.expires); !got.Equal(tc.want) {
			t.Errorf("firstExpiry(%v) = %v, want %v", tc.expires, got, tc.want)
		}
	}
}
