package gateway

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/ai-openshell/sdk-go/openshell/v1/fake"
	"github.com/ai-openshell/sdk-go/openshell/v1/types"
)

func TestFetchProviders(t *testing.T) {
	soon := time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)
	later := soon.Add(48 * time.Hour)
	f := fake.NewClient()
	f.AddProvider("team", &types.Provider{Name: "github", Workspace: "team", Type: "github",
		Spec: types.ProviderSpec{
			Credentials:         map[string]string{"GITHUB_TOKEN": "ghp_secret", "GH_APP_KEY": "secret"},
			Config:              map[string]string{"org": "acme"},
			CredentialExpiresAt: map[string]time.Time{"GITHUB_TOKEN": later, "GH_APP_KEY": soon},
		}})
	f.AddProvider("default", &types.Provider{Name: "anthropic", Workspace: "default", Type: "anthropic",
		Spec: types.ProviderSpec{Credentials: map[string]string{"ANTHROPIC_API_KEY": "sk-secret"}}})
	f.AddProvider("default", &types.Provider{Name: "aws", Workspace: "default", Type: "aws"})

	got, err := fetchProviders(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	want := []Provider{ // sorted by workspace, then name
		{Name: "anthropic", Workspace: "default", Type: "anthropic"},
		{Name: "aws", Workspace: "default", Type: "aws"},
		{Name: "github", Workspace: "team", Type: "github", ExpiresAt: soon},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("fetchProviders =\n%+v\nwant\n%+v", got, want)
	}
}

func TestFetchProvidersError(t *testing.T) {
	f := fake.NewClient()
	f.Close() // a closed fake fails every call as unavailable
	if _, err := fetchProviders(context.Background(), f); err == nil {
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
