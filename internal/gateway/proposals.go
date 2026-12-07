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
	"sync"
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
	// preset of an L7 endpoint follows as in "L7 REST · read-only".
	Layer string
	// TransportOnly says that the endpoint allows all traffic on its port:
	// it has no protocol or "tcp", so a path scope, L7 rules and an access
	// preset do not apply. Path, Allow and Deny are then empty.
	TransportOnly bool
	Path          string // the path the L7 rules are limited to, else empty
	// Allow and Deny are the endpoint's L7 rules, e.g. "GET /repos/**".
	Allow []string
	Deny  []string
}

// DecidedProposal is an approved or rejected chunk of a sandbox's policy
// draft. It stays in the draft and can be decided again: an approved one
// revoked, a rejected one approved.
type DecidedProposal struct {
	ID       string // chunk ID
	RuleName string // the key the rule has, or had, in the policy
	Approved bool   // else rejected
	// Destination is the host:port of the rule's first endpoint, as in
	// openshell term; empty without an endpoint.
	Destination string
	Binary      string // the binary that made the request
	Decided     time.Time
	// Label says how an approved proposal passed the gateway's checks:
	// "auto-approved", "reviewed", or empty if the checks said nothing.
	// It is openshell term's guess from the prover's result, so a clean
	// proposal a human approved reads "auto-approved" too.
	Label string
	// Note is what the reviewer (or the gateway, for a superseded
	// proposal) told the agent with the reject; empty if approved.
	Note string
	// ApplicationError is why the gateway cannot apply the proposed rule,
	// else empty.
	ApplicationError string
	// ReviewToken binds an approval of a rejected proposal to it as this
	// poll round read it.
	ReviewToken string
}

// maxDraftReads is how many policy drafts attachProposals reads at a time,
// as in openshell term.
const maxDraftReads = 16

// draftsTimeout is how long attachProposals takes at most, so that many
// sandboxes on a slow gateway do not hold up a poll round batch by batch.
const draftsTimeout = 2 * fetchTimeout

// attachProposals reads the pending and the decided policy proposals of
// each sandbox, up to maxDraftReads side by side, each read within its own
// fetchTimeout and all of them within draftsTimeout. A sandbox whose read
// fails, or is not reached in time, gets ProposalErr instead; the others
// keep theirs.
func attachProposals(ctx context.Context, sdk v1.ClientInterface, sbs []Sandbox) {
	ctx, cancel := context.WithTimeout(ctx, draftsTimeout)
	defer cancel()
	var wg sync.WaitGroup
	free := make(chan struct{}, maxDraftReads)
	for i := range sbs {
		sb := &sbs[i]
		select {
		case free <- struct{}{}:
		case <-ctx.Done():
			sb.ProposalErr = fmt.Sprintf("policy draft of %s/%s: not read in this round: %v", sb.Workspace, sb.Name, ctx.Err())
			continue
		}
		wg.Go(func() {
			defer func() { <-free }()
			// The timeout starts with the read, not while it waits.
			ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
			defer cancel()
			var err error
			sb.Proposals, sb.Decided, err = fetchProposals(ctx, sdk, sb.Workspace, sb.Name)
			sb.ProposalErr = errText(err)
		})
	}
	wg.Wait()
}

// fetchProposals reads the draft chunks of a sandbox in one call, as
// openshell term does, and returns the pending and the decided ones. A
// sandbox deleted since it was listed has none.
func fetchProposals(ctx context.Context, sdk v1.ClientInterface, workspace, name string) ([]PolicyProposal, []DecidedProposal, error) {
	draft, err := sdk.Policy().GetDraft(ctx, workspace, name)
	if v1.IsNotFound(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("policy draft of %s/%s: %w", workspace, name, err)
	}
	var pending []v1.PolicyChunk
	for _, c := range draft.Chunks {
		if c.Status == statusPending {
			pending = append(pending, c)
		}
	}
	return proposals(pending), decided(draft.Chunks), nil
}

// The chunk statuses of the gateway.
const (
	statusPending  = "pending"
	statusApproved = "approved"
	statusRejected = "rejected"
)

// decided turns the approved and the rejected chunks into decided
// proposals, the latest decision first; chunks decided at the same time are
// sorted by ID. Chunks with another status are left out.
func decided(chunks []v1.PolicyChunk) []DecidedProposal {
	var ds []DecidedProposal
	for _, c := range chunks {
		if c.Status != statusApproved && c.Status != statusRejected {
			continue
		}
		d := DecidedProposal{
			ID:               c.ID,
			RuleName:         c.RuleName,
			Approved:         c.Status == statusApproved,
			Binary:           c.Binary,
			Decided:          c.DecidedAt,
			ApplicationError: strings.TrimSpace(c.ApplicationError),
			ReviewToken:      c.ReviewToken,
		}
		if d.Approved {
			d.Label = approvalLabel(d.ApplicationError, c.ValidationResult)
		} else {
			// Only for a rejected chunk: the gateway keeps the reason
			// when the chunk is approved later, and through a later
			// reject without one.
			d.Note = oneLine(c.RejectionReason)
		}
		if r := c.ProposedRule; r != nil && len(r.Endpoints) > 0 {
			d.Destination = endpoints(r.Endpoints[0])[0].HostPort
		}
		ds = append(ds, d)
	}
	slices.SortFunc(ds, func(a, b DecidedProposal) int {
		return cmp.Or(b.Decided.Compare(a.Decided), cmp.Compare(a.ID, b.ID))
	})
	return ds
}

// approvalLabel words how an approved proposal passed the gateway's
// checks, as openshell term does.
func approvalLabel(applicationError, validation string) string {
	switch validation = strings.TrimSpace(validation); {
	case applicationError != "" || validation == "":
		return ""
	case validation == noFindings:
		return "auto-approved"
	}
	return "reviewed"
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
// shows it, then the other Ports. Like openshell term it leaves out what
// does not apply to a transport-only endpoint.
func endpoints(ep v1.PolicyNetworkEndpoint) []ProposalEndpoint {
	e := ProposalEndpoint{HostPort: ep.Host, Layer: layer(ep), TransportOnly: transportOnly(ep)}
	if !e.TransportOnly {
		e.Path = ep.Path
		e.Allow, e.Deny = l7Rules(ep)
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

// l7Rules words the L7 allow and deny rules of ep.
func l7Rules(ep v1.PolicyNetworkEndpoint) (allow, deny []string) {
	for _, r := range ep.Rules {
		if a := r.Allow; a != nil {
			allow = append(allow, l7Rule(a.Method, a.Path, a.Command, a.OperationType, a.OperationName, a.Fields, a.Query, a.Params))
		}
	}
	for _, d := range ep.DenyRules {
		deny = append(deny, l7Rule(d.Method, d.Path, d.Command, d.OperationType, d.OperationName, d.Fields, d.Query, d.Params))
	}
	return allow, deny
}

// transportOnly reports whether ep allows all traffic on its port, as
// openshell term's is_transport_endpoint: no protocol, or "tcp".
func transportOnly(ep v1.PolicyNetworkEndpoint) bool {
	return ep.Protocol == "" || strings.EqualFold(ep.Protocol, "tcp")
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

// layer says on which layer the rule for ep works: "L4" for a
// transport-only endpoint, else "L7" with the protocol and its access
// preset, if any.
func layer(ep v1.PolicyNetworkEndpoint) string {
	if transportOnly(ep) {
		return "L4"
	}
	l := l7Layer(ep)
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

// l7Layer names the layer of an L7 endpoint with its protocol, e.g. "L7
// REST".
func l7Layer(ep v1.PolicyNetworkEndpoint) string {
	return "L7 " + cmp.Or(l7Protocols[strings.ToLower(ep.Protocol)], ep.Protocol)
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

// revokeNote is the reason Revoke sends.
const revokeNote = "Revoked by the reviewer."

// Revoke rejects the approved policy proposal chunkID of a sandbox on the
// active gateway: the gateway takes the proposal's rule out of the sandbox's
// policy. openshell term sends no reason with it, but the gateway (0.1.10)
// then keeps the reason of an earlier reject, which would read as the note
// of this one; so Revoke sends revokeNote.
func Revoke(ctx context.Context, workspace, sandbox, chunkID string) error {
	return Reject(ctx, workspace, sandbox, chunkID, revokeNote)
}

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
