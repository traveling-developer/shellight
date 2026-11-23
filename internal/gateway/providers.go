package gateway

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"
)

// Provider is a provider of a workspace. It deliberately holds no
// credential or config values, not even their keys: the gateway sends the
// credentials in clear with every provider, and shellight never shows them.
type Provider struct {
	Name      string
	Workspace string
	Type      string
	// ExpiresAt is when the first of its credentials expires; zero if none
	// has an expiry.
	ExpiresAt time.Time
}

// fetchProviders reads the providers of all workspaces in one call,
// sorted by workspace, then name.
func fetchProviders(ctx context.Context, sdk v1.ClientInterface) ([]Provider, error) {
	ps, err := sdk.Providers().ListAll(ctx, "", v1.ListOptions{AllWorkspaces: true})
	if err != nil {
		return nil, fmt.Errorf("providers: %w", err)
	}
	out := make([]Provider, 0, len(ps))
	for _, p := range ps {
		out = append(out, Provider{
			Name:      p.Name,
			Workspace: p.Workspace,
			Type:      p.Type,
			ExpiresAt: firstExpiry(p.Spec.CredentialExpiresAt),
		})
	}
	slices.SortFunc(out, func(a, b Provider) int {
		return cmp.Or(cmp.Compare(a.Workspace, b.Workspace), cmp.Compare(a.Name, b.Name))
	})
	return out, nil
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
