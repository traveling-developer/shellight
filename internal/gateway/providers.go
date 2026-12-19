package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"
)

// Provider is a provider of a workspace. It deliberately holds no
// credential or config values, and of the credentials' keys only counts.
type Provider struct {
	Name      string
	Workspace string
	Type      string // the ID of its provider profile
	// ExpiresAt is when the first of its credentials expires; zero if none
	// has an expiry.
	ExpiresAt time.Time
	// Profile is its provider profile; nil if it has none, or if reading
	// the profiles failed, which ProfileErr then says. The errors are
	// texts, so that two rounds with the same error compare equal.
	Profile    *ProviderProfile
	ProfileErr string
	// Keys is the number of its credentials. Keys and Profile.Present are 0
	// if KeysErr says that reading the keys failed.
	Keys    int
	KeysErr string
}

// ProviderProfile is what shellight shows of a provider's profile.
type ProviderProfile struct {
	Name      string // display name, else the ID
	Category  string // e.g. "source control", "other"
	Required  int    // credentials the profile requires
	Present   int    // those of them the provider has
	Endpoints int
	Binaries  int
	Inference bool // inference capable
}

// fetchProviders reads the providers of all workspaces, sorted by
// workspace, then name, with their profiles and the number of their
// credentials. gateway is the name of the gateway sdk is connected to. Only
// a failure to list the providers is an error; what else fails is noted in
// the providers it concerns. Listing the providers and reading the rest each
// get their own fetchTimeout, so a slow list does not use up the time of
// the calls after it.
func fetchProviders(ctx context.Context, sdk v1.ClientInterface, gateway string) ([]Provider, error) {
	lctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	ps, err := sdk.Providers().ListAll(lctx, "", v1.ListOptions{AllWorkspaces: true})
	if err != nil {
		return nil, fmt.Errorf("providers: %w", err)
	}
	if len(ps) == 0 {
		return []Provider{}, nil
	}

	ctx, cancel = context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	var (
		wg       sync.WaitGroup
		profiles profileSet
		keys     map[providerKey][]string
		keysErr  error
	)
	wg.Go(func() { profiles = fetchProfiles(ctx, sdk, ps) })
	wg.Go(func() { keys, keysErr = listCredentialKeys(ctx, gateway) })
	wg.Wait()

	out := make([]Provider, 0, len(ps))
	for _, p := range ps {
		o := Provider{
			Name:      p.Name,
			Workspace: p.Workspace,
			Type:      p.Type,
			ExpiresAt: firstExpiry(p.Spec.CredentialExpiresAt),
			KeysErr:   errText(keysErr),
		}
		have, ok := keys[providerKey{p.Workspace, p.Name}]
		if keysErr == nil && !ok { // created between the two reads
			o.KeysErr = "openshell provider list: provider not listed"
		}
		o.Keys = len(have)
		prof, err := profiles.of(p)
		o.ProfileErr = errText(err)
		if prof != nil {
			o.Profile = providerProfile(prof, have)
		}
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b Provider) int {
		return cmp.Or(cmp.Compare(a.Workspace, b.Workspace), cmp.Compare(a.Name, b.Name))
	})
	return out, nil
}

// providerProfile copies what shellight shows of p for a provider with the
// credential keys have. A required credential is present if the provider
// has any of its env vars, as in `openshell term`.
func providerProfile(p *v1.ProviderProfile, have []string) *ProviderProfile {
	o := &ProviderProfile{
		Name:      cmp.Or(p.DisplayName, p.ID),
		Category:  categoryLabel(p.Category),
		Endpoints: len(p.Endpoints),
		Binaries:  len(p.Binaries),
		Inference: p.InferenceCapable,
	}
	for _, c := range p.Credentials {
		if !c.Required {
			continue
		}
		o.Required++
		if slices.ContainsFunc(c.EnvVars, func(v string) bool { return slices.Contains(have, v) }) {
			o.Present++
		}
	}
	return o
}

func categoryLabel(c v1.ProfileCategory) string {
	switch c {
	case "":
		return "other"
	case v1.ProfileCategorySourceControl:
		return "source control"
	}
	return strings.ToLower(string(c))
}

// profileScopeWorkspace is the scope of a profile that belongs to one
// workspace; all others are the platform's.
const profileScopeWorkspace = "workspace"

// profileKey is the ID of a provider profile and the workspace it belongs
// to, empty for one of the platform.
type profileKey struct{ workspace, id string }

// profileSet holds the provider profiles of some workspaces, and for each
// workspace they could not be read of, why.
type profileSet struct {
	profiles map[profileKey]*v1.ProviderProfile
	errs     map[string]error
}

// profileWorkspace is the workspace through which the profile of p is
// read; empty if the gateway names none.
func profileWorkspace(p *v1.Provider) string {
	return cmp.Or(p.Spec.ProfileWorkspace, p.Workspace)
}

// of returns the profile of p, or nil if it has none: that of its
// workspace, else that of the platform, as in `openshell term`. It is an
// error if there may be one that could not be read.
func (s profileSet) of(p *v1.Provider) (*v1.ProviderProfile, error) {
	ws := profileWorkspace(p)
	if err := s.errs[ws]; err != nil {
		return nil, err
	}
	if prof := s.profiles[profileKey{ws, p.Type}]; prof != nil {
		return prof, nil
	}
	return s.profiles[profileKey{"", p.Type}], nil
}

// fetchProfiles reads the profiles for ps, one list per workspace, side by
// side.
func fetchProfiles(ctx context.Context, sdk v1.ClientInterface, ps []*v1.Provider) profileSet {
	s := profileSet{profiles: map[profileKey]*v1.ProviderProfile{}, errs: map[string]error{}}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		seen = map[string]bool{"": true} // "" would ask for the platform's alone
	)
	for _, p := range ps {
		ws := profileWorkspace(p)
		if seen[ws] {
			continue
		}
		seen[ws] = true
		wg.Go(func() {
			list, err := sdk.Providers().Profiles().ListAll(ctx, ws)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				s.errs[ws] = fmt.Errorf("provider profiles of %s: %w", ws, err)
				return
			}
			for _, prof := range list {
				k := profileKey{id: prof.ID}
				if prof.Scope == profileScopeWorkspace {
					k.workspace = ws
				}
				s.profiles[k] = prof
			}
		})
	}
	wg.Wait()
	return s
}

type providerKey struct{ workspace, name string }

// listCredentialKeys returns the names of the credentials of every provider
// on gateway, from `openshell provider list -o json`, which prints no
// values. The SDK (0.1.12) leaves the credentials out of the providers it
// reads.
func listCredentialKeys(ctx context.Context, gateway string) (map[providerKey][]string, error) {
	bin, err := cliPath()
	if err != nil {
		return nil, err
	}
	// The CLI prefers this variable to --gateway; the SDK ignores it.
	env := slices.DeleteFunc(os.Environ(), func(v string) bool {
		return strings.HasPrefix(v, "OPENSHELL_GATEWAY_ENDPOINT=")
	})
	keys := map[providerKey][]string{}
	for token := ""; ; {
		args := []string{"provider", "list", "--gateway=" + gateway, "--all-workspaces", "--output=json"}
		if token != "" {
			args = append(args, "--page-token="+token)
		}
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Env = env
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("openshell provider list: %w", withStderr(err))
		}
		var page struct {
			Next      string `json:"next_page_token"`
			Providers []struct {
				Name      string `json:"name"`
				Workspace string `json:"workspace"`
				// A pointer, so a CLI that leaves the field out does not
				// pass for a provider without credentials.
				Keys *[]string `json:"credential_keys"`
			} `json:"providers"`
		}
		if err := json.Unmarshal(out, &page); err != nil {
			return nil, fmt.Errorf("openshell provider list: %w", err)
		}
		for _, p := range page.Providers {
			if p.Keys == nil {
				return nil, errors.New("openshell provider list: no credential_keys")
			}
			keys[providerKey{p.Workspace, p.Name}] = *p.Keys
		}
		if page.Next == "" {
			return keys, nil
		}
		if page.Next == token {
			return nil, errors.New("openshell provider list: the same page again")
		}
		token = page.Next
	}
}

// firstExpiry returns the earliest non-zero time in expires, or zero.
func firstExpiry(expires map[string]time.Time) time.Time {
	var first time.Time
	for _, t := range expires {
		if !t.IsZero() && (first.IsZero() || t.Before(first)) {
			first = t
		}
	}
	return first
}
