package gateway

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"
	"github.com/ai-openshell/sdk-go/openshell/v1/types"
)

// PolicyProposal is a pending chunk of a sandbox's policy draft: a rule the
// gateway suggests after the sandbox's policy denied network requests.
type PolicyProposal struct {
	ID       string // chunk ID
	RuleName string // the key the rule would get in the policy
	// Endpoints are the endpoints of the proposed rule, one per port. The
	// first is the proposal's destination, as in openshell term.
	Endpoints []ProposalEndpoint
	Binary    string // the binary that made the request
	// Supersedes is the ID of the chunk this refined chunk replaces, else
	// empty.
	Supersedes string
	Created    time.Time
	// Hits counts the denied connections behind the proposal; FirstSeen
	// and LastSeen are when the first and the latest were seen.
	Hits      int
	FirstSeen time.Time
	LastSeen  time.Time
	// Confidence is the gateway's confidence in the rule in percent; 0 if
	// it gives none.
	Confidence int
	Rationale  string // why the gateway proposes the rule, else empty
	// SecurityNotes are the gateway's security concerns about the proposed
	// rule, else empty.
	SecurityNotes string
	// ApplicationError is why the gateway cannot apply the proposed rule,
	// else empty.
	ApplicationError string
	// ReviewLabel and ReviewDetail say in short and in full what the
	// gateway's checks found, as openshell term words it; empty before
	// the checks ran.
	ReviewLabel  string
	ReviewDetail string
	// ReviewToken binds an approval to the proposal as this poll round
	// read it: the gateway refuses an approval with an outdated token.
	ReviewToken string
}

// ProposalEndpoint is one endpoint of a proposed rule.
type ProposalEndpoint struct {
	HostPort string // host:port; the host alone if the rule names no port
	// Layer is "L4", or "L7" with the protocol, e.g. "L7 REST"; an access
	// preset follows as in "L7 REST · read-only".
	Layer string
	Path  string // the path the L7 rules are limited to, else empty
	// Allow and Deny are the endpoint's L7 rules, e.g. "GET /repos/**".
	Allow []string
	Deny  []string
}

// attachProposals reads the pending policy proposals of each sandbox. If
// one read fails, no sandbox gets proposals.
func attachProposals(ctx context.Context, sdk v1.ClientInterface, sbs []Sandbox) error {
	all := make([][]PolicyProposal, len(sbs))
	for i, sb := range sbs {
		ps, err := fetchProposals(ctx, sdk, sb.Workspace, sb.Name)
		if err != nil {
			return err
		}
		all[i] = ps
	}
	for i := range sbs {
		sbs[i].Proposals = all[i]
	}
	return nil
}

// fetchProposals reads the pending draft chunks of a sandbox. A sandbox
// deleted since it was listed has none.
func fetchProposals(ctx context.Context, sdk v1.ClientInterface, workspace, name string) ([]PolicyProposal, error) {
	draft, err := sdk.Policy().GetDraft(ctx, workspace, name, v1.WithStatusFilter("pending"))
	if v1.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("policy draft of %s/%s: %w", workspace, name, err)
	}
	return proposals(draft.Chunks), nil
}

// proposals turns chunks into proposals, newest first; chunks created at
// the same time are sorted by ID, so that a poll round with the same chunks
// compares equal.
func proposals(chunks []v1.PolicyChunk) []PolicyProposal {
	var props []PolicyProposal
	for _, c := range chunks {
		prop := PolicyProposal{
			ID:               c.ID,
			RuleName:         c.RuleName,
			Binary:           c.Binary,
			Supersedes:       c.SupersedesChunkID,
			Created:          c.CreatedAt,
			Hits:             int(c.HitCount),
			FirstSeen:        c.FirstSeen,
			LastSeen:         c.LastSeen,
			Confidence:       int(math.Round(float64(c.Confidence) * 100)),
			Rationale:        strings.TrimSpace(c.Rationale),
			SecurityNotes:    strings.TrimSpace(c.SecurityNotes),
			ApplicationError: strings.TrimSpace(c.ApplicationError),
			ReviewToken:      c.ReviewToken,
		}
		prop.ReviewLabel, prop.ReviewDetail = review(prop.ApplicationError, c.ValidationResult)
		if c.ProposedRule != nil {
			for _, ep := range c.ProposedRule.Endpoints {
				prop.Endpoints = append(prop.Endpoints, endpoints(ep)...)
			}
		}
		props = append(props, prop)
	}
	slices.SortFunc(props, func(a, b PolicyProposal) int {
		return cmp.Or(b.Created.Compare(a.Created), cmp.Compare(a.ID, b.ID))
	})
	return props
}

// endpoints describes ep once per port: Port first, as openshell term
// shows it, then the other Ports.
func endpoints(ep v1.PolicyNetworkEndpoint) []ProposalEndpoint {
	e := ProposalEndpoint{HostPort: ep.Host, Layer: layer(ep), Path: ep.Path}
	for _, r := range ep.Rules {
		if a := r.Allow; a != nil {
			e.Allow = append(e.Allow, l7Rule(a.Method, a.Path, a.Command, a.OperationType, a.OperationName, a.Fields, a.Query, a.Params))
		}
	}
	for _, d := range ep.DenyRules {
		e.Deny = append(e.Deny, l7Rule(d.Method, d.Path, d.Command, d.OperationType, d.OperationName, d.Fields, d.Query, d.Params))
	}
	var ports []uint32
	if ep.Port > 0 {
		ports = append(ports, ep.Port)
	}
	for _, p := range ep.Ports {
		if !slices.Contains(ports, p) {
			ports = append(ports, p)
		}
	}
	if len(ports) == 0 {
		return []ProposalEndpoint{e}
	}
	eps := make([]ProposalEndpoint, len(ports))
	for i, p := range ports {
		eps[i] = e
		eps[i].HostPort = net.JoinHostPort(ep.Host, strconv.FormatUint(uint64(p), 10))
	}
	return eps
}

// l7Protocols are the names shown for the L7 protocols of the gateway.
var l7Protocols = map[string]string{
	"rest":      "REST",
	"graphql":   "GraphQL",
	"sql":       "SQL",
	"websocket": "WebSocket",
	"json-rpc":  "JSON-RPC",
	"mcp":       "MCP",
}

// layer says on which layer the rule for ep works: "L4" without a protocol
// (or "tcp"), else "L7" with the protocol; an access preset follows.
func layer(ep v1.PolicyNetworkEndpoint) string {
	l := "L4"
	if p := strings.ToLower(ep.Protocol); p != "" && p != "tcp" {
		l = "L7 " + cmp.Or(l7Protocols[p], ep.Protocol)
	}
	switch ep.Access {
	case v1.NetworkAccessPresetReadOnly:
		l += " · read-only"
	case v1.NetworkAccessPresetReadWrite:
		l += " · read-write"
	case v1.NetworkAccessPresetFull:
		l += " · full"
	}
	return l
}

// l7Rule words an L7 allow or deny rule as openshell term does, e.g.
// "GET /repos/**; query ref=main"; "*" for a rule without criteria.
func l7Rule(method, path, command, opType, opName string, fields []string, query, params map[string]types.L7QueryMatcher) string {
	var parts []string
	if method != "" || path != "" {
		parts = append(parts, cmp.Or(method, "*")+" "+cmp.Or(path, "*"))
	}
	if command != "" {
		parts = append(parts, "command "+command)
	}
	if opType != "" || opName != "" {
		parts = append(parts, "graphql "+cmp.Or(opType, "*")+" "+cmp.Or(opName, "*"))
	}
	if len(fields) > 0 {
		parts = append(parts, "fields "+strings.Join(fields, ","))
	}
	for _, m := range []struct {
		name     string
		matchers map[string]types.L7QueryMatcher
	}{{"query", query}, {"params", params}} {
		var ms []string
		for _, key := range slices.Sorted(maps.Keys(m.matchers)) {
			if any := m.matchers[key].Any; len(any) > 0 {
				ms = append(ms, key+" in ["+strings.Join(any, ",")+"]")
			} else {
				ms = append(ms, key+"="+cmp.Or(m.matchers[key].Glob, "*"))
			}
		}
		if len(ms) > 0 {
			parts = append(parts, m.name+" "+strings.Join(ms, ", "))
		}
	}
	if len(parts) == 0 {
		return "*"
	}
	return strings.Join(parts, "; ")
}

// noFindings is the validation result of a rule the gateway's prover has
// nothing against.
const noFindings = "prover: no new findings"

// review words what the gateway's checks say about a pending proposal, in
// short and in full; both are empty before the checks ran.
func review(applicationError, validation string) (label, detail string) {
	if applicationError != "" {
		return "application blocked", "Candidate cannot be applied: " + applicationError
	}
	switch validation = strings.TrimSpace(validation); validation {
	case "":
		return "", ""
	case noFindings:
		return "review required", "Requires review · no additional risk detected"
	}
	return "review required", "Requires review · possible issues: " + issues(validation)
}

// issues names the categories of the prover's findings: the text before
// the colon of every line after the first, each once; the first line if
// there is none.
func issues(validation string) string {
	lines := strings.Split(validation, "\n")
	var cats []string
	for _, line := range lines[1:] {
		cat, _, ok := strings.Cut(strings.TrimSpace(line), ":")
		cat = strings.ReplaceAll(strings.TrimSpace(cat), "_", " ")
		if ok && cat != "" && !slices.Contains(cats, cat) {
			cats = append(cats, cat)
		}
	}
	if len(cats) == 0 {
		return strings.TrimSpace(lines[0])
	}
	return strings.Join(cats, ", ")
}

// Approve approves the policy proposal chunkID of a sandbox on the active
// gateway, with the review token of the poll round that showed it.
func Approve(ctx context.Context, workspace, sandbox, chunkID, reviewToken string) error {
	return onGateway(ctx, func(ctx context.Context, sdk v1.ClientInterface) error {
		_, err := sdk.Policy().ApproveDraftChunk(ctx, workspace, sandbox, chunkID, reviewToken)
		return err
	})
}

// maxRejectNote is the longest note Reject sends, in runes. This is the
// binding limit; the dashboard's input caps the note at as many UTF-16 code
// units, which is the same or stricter, so a note typed there is never cut.
const maxRejectNote = 200

// Reject rejects the policy proposal chunkID of a sandbox on the active
// gateway. note is sent as the reason, which the agent reads back to revise
// its proposal; it may be empty. The gateway writes it to its log, so it
// must hold no secrets, and it must never be logged here.
func Reject(ctx context.Context, workspace, sandbox, chunkID, note string) error {
	reason := rejectNote(note)
	return onGateway(ctx, func(ctx context.Context, sdk v1.ClientInterface) error {
		return sdk.Policy().RejectDraftChunk(ctx, workspace, sandbox, chunkID, reason)
	})
}

// rejectNote is note as one line of at most maxRejectNote runes. The agent
// reads it in a terminal, so control characters (an escape sequence pasted
// along, say) become spaces and the bidi controls, which reorder the text
// shown, are dropped. Other format characters stay: emoji and some scripts
// need the zero width joiners.
func rejectNote(note string) string {
	note = oneLine(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r):
			return ' '
		case unicode.Is(unicode.Bidi_Control, r):
			return -1
		}
		return r
	}, note))
	if r := []rune(note); len(r) > maxRejectNote {
		note = strings.TrimSpace(string(r[:maxRejectNote]))
	}
	return note
}

// onGateway runs do against the active gateway, read anew from the CLI
// config, within fetchTimeout.
func onGateway(ctx context.Context, do func(context.Context, v1.ClientInterface) error) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	sdk, err := connect(cfg)
	if err != nil {
		return err
	}
	defer sdk.Close()
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	return do(ctx, sdk)
}
