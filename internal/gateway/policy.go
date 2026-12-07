package gateway

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"
)

// Policy is the effective policy of a sandbox, read only: what it may read
// and write, and where it may connect.
type Policy struct {
	Global bool // the gateway's global policy applies, else the sandbox's own
	// Version is the version of the policy shown: the sandbox's latest
	// policy version, which may not be loaded yet, or for a global policy
	// the global version (0 if the gateway does not say).
	Version uint32
	// Pending says that Version is newer than the version the sandbox runs:
	// the policy shown is not enforced yet. Never set for a global policy.
	Pending bool
	// LastChange is when the sandbox loaded Version; zero if the gateway
	// does not say, if Version is pending or for a global policy.
	LastChange time.Time
	// Cedar says that the policy is written in Cedar: shellight shows
	// neither its filesystem access nor its rules then.
	Cedar     bool
	ReadOnly  []string
	ReadWrite []string
	// Rules are the network rules with at least one endpoint, sorted by
	// name, as openshell term lists them.
	Rules []PolicyRule
}

// The origins of a network rule.
const (
	OriginProvider = "provider" // composed in from a provider of the sandbox
	OriginProposal = "proposal" // an approved policy proposal
	OriginInitial  = "initial"  // part of the policy the sandbox was given
)

// PolicyRule is a network rule of a sandbox's policy. It holds no
// credential settings.
type PolicyRule struct {
	Name string // its key in the policy
	// Origin is where the rule came from: OriginProvider, OriginProposal
	// or OriginInitial; empty if unknown because the policy proposals of
	// the sandbox could not be read.
	Origin string
	// Provider is the provider an OriginProvider rule came from; empty if
	// no provider of the sandbox matches it.
	Provider  string
	Endpoints []RuleEndpoint
	Binaries  []string
}

// RuleEndpoint is one endpoint of a network rule, one per port.
type RuleEndpoint struct {
	HostPort string // host:port, *:port without a host, the host alone, or *
	// Layer is "L4", or "L7" with the protocol and either its allow rules
	// ("L7 REST · POST /v1/messages") or its access preset ("L7 REST ·
	// read-only").
	Layer string
}

// PolicyOf says what ReadPolicy needs to know about a sandbox from the
// poll round: its loaded policy version, its providers and the rule names
// of its approved policy proposals (nil if they could not be read).
type PolicyOf struct {
	Workspace, Name string
	Version         uint32
	Providers       []string
	Approved        []string
}

// ReadPolicy reads the effective policy of a sandbox from the active
// gateway, as openshell term and `openshell policy get` do.
func ReadPolicy(ctx context.Context, sb PolicyOf) (Policy, error) {
	var p Policy
	err := onGateway(ctx, func(ctx context.Context, sdk v1.ClientInterface) error {
		var err error
		p, err = readPolicy(ctx, sdk, sb)
		return err
	})
	return p, err
}

func readPolicy(ctx context.Context, sdk v1.ClientInterface, sb PolicyOf) (Policy, error) {
	cfg, err := sdk.Config().GetSandbox(ctx, sb.Workspace, sb.Name)
	if err != nil {
		return Policy{}, fmt.Errorf("policy of %s/%s: %w", sb.Workspace, sb.Name, err)
	}
	if cfg.Policy == nil {
		return Policy{}, errors.New("the sandbox has no active policy")
	}
	p := policyOf(cfg.Policy, sb.Providers, sb.Approved)
	// As openshell term: the version of the policy the config returns, the
	// sandbox's latest, or the global version under a global policy.
	if cfg.PolicySource == v1.PolicySourceGlobal {
		p.Global, p.Version = true, cfg.GlobalPolicyVersion
		return p, nil
	}
	p.Version = cfg.PolicyVersion
	p.Pending = sb.Version > 0 && p.Version > sb.Version
	// When the version was loaded is secondary: the policy shows without
	// it.
	if p.Version > 0 && p.Version == sb.Version {
		if st, err := sdk.Policy().GetStatus(ctx, sb.Workspace, sb.Name, v1.WithVersion(p.Version)); err == nil && st != nil {
			p.LastChange = st.Revision.LoadedAt
		}
	}
	return p, nil
}

// policyOf turns an effective policy into what shellight shows of it.
func policyOf(sp *v1.SandboxPolicy, providers, approved []string) Policy {
	p := Policy{Cedar: sp.CedarPolicy != nil}
	if p.Cedar {
		return p
	}
	if fs := sp.Filesystem; fs != nil {
		p.ReadOnly, p.ReadWrite = fs.ReadOnly, fs.ReadWrite
	}
	byKey := providerRules(slices.Collect(maps.Keys(sp.NetworkPolicies)), providers)
	for name, r := range sp.NetworkPolicies {
		if len(r.Endpoints) == 0 {
			continue
		}
		rule := PolicyRule{Name: name}
		// An approved proposal whose rule name was taken merged into that
		// rule, and one not proposed by the advisor may have folded into a
		// rule with the same host and port: such a rule mixes both origins
		// and is labelled by its key alone. Agent proposals keep their key.
		switch {
		case isProviderRule(name):
			rule.Origin, rule.Provider = OriginProvider, byKey[name]
		case approved == nil:
		case slices.Contains(approved, name):
			rule.Origin = OriginProposal
		default:
			rule.Origin = OriginInitial
		}
		for _, ep := range r.Endpoints {
			rule.Endpoints = append(rule.Endpoints, ruleEndpoints(ep)...)
		}
		for _, b := range r.Binaries {
			rule.Binaries = append(rule.Binaries, b.Path)
		}
		p.Rules = append(p.Rules, rule)
	}
	slices.SortFunc(p.Rules, func(a, b PolicyRule) int { return cmp.Compare(a.Name, b.Name) })
	return p
}

// ruleEndpoints describes ep once per port, with its allow rules in place
// of an access preset, as openshell term shows them; it leaves out the
// deny rules, the path scope, the allowed IPs and all credential settings.
func ruleEndpoints(ep v1.PolicyNetworkEndpoint) []RuleEndpoint {
	var out []RuleEndpoint
	for _, e := range endpoints(ep) {
		re := RuleEndpoint{HostPort: e.HostPort, Layer: e.Layer}
		if ep.Host == "" {
			// endpoints joins an empty host to ":443".
			re.HostPort = "*" + re.HostPort
		}
		if len(e.Allow) > 0 {
			re.Layer = l7Layer(ep) + " · " + strings.Join(e.Allow, ", ")
		}
		out = append(out, re)
	}
	return out
}

// providerRulePrefix starts the key of a rule the gateway composes in from
// a provider (openshell-policy's PROVIDER_RULE_NAME_PREFIX).
const providerRulePrefix = "_provider_"

func isProviderRule(name string) bool {
	return strings.HasPrefix(name, providerRulePrefix)
}

// providerRuleName is the key the gateway gives the rule of a provider
// (openshell-policy's provider_rule_name): the name in lower case, every
// character other than an ASCII letter, digit or "_" made "_", and "_"
// trimmed from both ends.
func providerRuleName(provider string) string {
	var b strings.Builder
	for _, r := range provider {
		switch {
		case r < 0x80 && (r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z'):
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + ('a' - 'A'))
		default:
			b.WriteByte('_')
		}
	}
	name := strings.Trim(b.String(), "_")
	return providerRulePrefix + cmp.Or(name, "unnamed")
}

// providerRules maps the provider rule keys among keys to the provider of
// each, where that is certain. The gateway adds the providers' rules in the
// order the sandbox lists them and gives a rule whose key is taken the
// first free one of key_2, key_3, …; providers without a rule (no profile,
// or one without active endpoints) take no key, and shellight cannot tell
// which those are. So:
//   - if every provider has a rule, the keys are those of that series, and
//     each provider gets its key;
//   - else a provider whose key no other provider can take (no other has
//     the same base key, and its base key is not another's suffixed one)
//     gets its base key if present; the others get none.
func providerRules(keys, providers []string) map[string]string {
	in := map[string]bool{}
	for _, k := range keys {
		if isProviderRule(k) {
			in[k] = true
		}
	}
	all := map[string]string{} // the keys if every provider has a rule
	for _, p := range providers {
		base := providerRuleName(p)
		k := base
		for n := 2; all[k] != ""; n++ {
			k = base + "_" + strconv.Itoa(n)
		}
		all[k] = p
	}
	if len(all) == len(in) && func() bool {
		for k := range all {
			if !in[k] {
				return false
			}
		}
		return true
	}() {
		return all
	}

	bases := map[string]int{}
	for _, p := range providers {
		bases[providerRuleName(p)]++
	}
	owner := map[string]string{}
	for _, p := range providers {
		base := providerRuleName(p)
		if bases[base] > 1 || !in[base] || suffixOfShared(base, bases) {
			continue
		}
		owner[base] = p
	}
	return owner
}

// suffixOfShared says whether key could be the suffixed key (base_N) of a
// base key that more than one provider shares.
func suffixOfShared(key string, bases map[string]int) bool {
	for base, n := range bases {
		if n < 2 {
			continue
		}
		if rest, ok := strings.CutPrefix(key, base+"_"); ok {
			if _, err := strconv.Atoi(rest); err == nil {
				return true
			}
		}
	}
	return false
}
