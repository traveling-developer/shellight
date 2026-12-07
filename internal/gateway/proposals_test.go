package gateway

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"
	"github.com/ai-openshell/sdk-go/openshell/v1/fake"
	"github.com/ai-openshell/sdk-go/openshell/v1/types"
)

// withDrafts wraps an SDK client (the fake's GetDraft is unimplemented) so
// that GetDraft returns the chunks of drafts["workspace/name"] that match
// the status filter (shellight sets none), or NotFound. GetDraft of the
// sandbox named fail fails; that of a sandbox whose name starts with "hang"
// blocks until its context is done.
type withDrafts struct {
	v1.ClientInterface
	drafts map[string][]v1.PolicyChunk
	fail   string
	// running counts the GetDraft calls under way, most the highest count
	// so far; both may be nil.
	running, most *atomic.Int32
}

func (c withDrafts) Policy() v1.PolicyInterface {
	return draftPolicy{c.ClientInterface.Policy(), c}
}

type draftPolicy struct {
	v1.PolicyInterface
	withDrafts
}

func (p draftPolicy) GetDraft(ctx context.Context, workspace, name string, opts ...v1.GetDraftOption) (*v1.DraftPolicy, error) {
	if p.running != nil {
		n := p.running.Add(1)
		defer p.running.Add(-1)
		for m := p.most.Load(); n > m && !p.most.CompareAndSwap(m, n); m = p.most.Load() {
		}
	}
	if name == p.fail {
		return nil, &types.StatusError{Code: types.ErrorUnavailable, Message: "down"}
	}
	if strings.HasPrefix(name, "hang") {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	chunks, ok := p.drafts[workspace+"/"+name]
	if !ok {
		return nil, &types.StatusError{Code: types.ErrorNotFound, Message: "sandbox not found"}
	}
	cfg := types.ApplyGetDraftOptions(opts)
	draft := &v1.DraftPolicy{}
	for _, c := range chunks {
		if f := cfg.StatusFilter(); f == "" || c.Status == f {
			draft.Chunks = append(draft.Chunks, c)
		}
	}
	return draft, nil
}

// chunk is a draft chunk as the test gateway proposes it after apt-get
// was denied.
func chunk(id, status, host string, port uint32, binary string) v1.PolicyChunk {
	return v1.PolicyChunk{
		ID:     id,
		Status: status,
		Binary: binary,
		ProposedRule: &v1.NetworkPolicyRule{
			Endpoints: []v1.PolicyNetworkEndpoint{{Host: host, Port: port, Ports: []uint32{port}}},
		},
	}
}

// l4 are endpoints of L4 rules.
func l4(hostPorts ...string) []ProposalEndpoint {
	var eps []ProposalEndpoint
	for _, hp := range hostPorts {
		eps = append(eps, ProposalEndpoint{HostPort: hp, Layer: "L4", TransportOnly: true})
	}
	return eps
}

func TestProposalFields(t *testing.T) {
	seen := time.Date(2026, 11, 27, 14, 2, 0, 0, time.UTC)
	c := chunk("a", "pending", "api.github.com", 443, "/usr/bin/gh")
	c.RuleName = "allow_api_github_com_443"
	c.HitCount = 22
	c.FirstSeen, c.LastSeen = seen, seen.Add(time.Hour)
	c.Confidence = 0.65
	c.Rationale = " The CLI read repository metadata.\n"
	c.ValidationResult = "prover: no new findings\n"
	got := proposals([]v1.PolicyChunk{c})
	want := []PolicyProposal{{
		ID: "a", RuleName: "allow_api_github_com_443", Endpoints: l4("api.github.com:443"), Binary: "/usr/bin/gh",
		Hits: 22, FirstSeen: seen, LastSeen: seen.Add(time.Hour), Confidence: 65,
		Rationale:   "The CLI read repository metadata.",
		ReviewLabel: "review required", ReviewDetail: "Requires review · no additional risk detected",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("proposals =\n%+v\nwant\n%+v", got, want)
	}
}

// l7Fields is an endpoint a.example:80 with protocol and every field that
// only an L7 endpoint uses.
func l7Fields(protocol string) v1.PolicyNetworkEndpoint {
	return v1.PolicyNetworkEndpoint{Host: "a.example", Port: 80, Protocol: protocol, Path: "/orders/**",
		Access:    v1.NetworkAccessPresetReadOnly,
		Rules:     []v1.L7Rule{{Allow: &types.L7Allow{Method: "GET", Path: "/orders"}}},
		DenyRules: []types.L7DenyRule{{Method: "DELETE", Path: "/orders"}},
	}
}

func TestEndpoints(t *testing.T) {
	glob := map[string]types.L7QueryMatcher{"ref": {Glob: "main"}, "page": {}}
	tests := []struct {
		name string
		ep   v1.PolicyNetworkEndpoint
		want []ProposalEndpoint
	}{
		{"port and ports", v1.PolicyNetworkEndpoint{Host: "a.example", Port: 443, Ports: []uint32{80, 443}},
			l4("a.example:443", "a.example:80")},
		{"no port", v1.PolicyNetworkEndpoint{Host: "a.example", Protocol: "tcp"}, l4("a.example")},
		// A transport-only endpoint allows all traffic on its port: its path
		// scope, L7 rules and access preset do not apply, as in openshell term.
		{"no protocol with L7 fields", l7Fields(""), l4("a.example:80")},
		{"tcp with L7 fields", l7Fields("tcp"), l4("a.example:80")},
		{"TCP with L7 fields", l7Fields("TCP"), l4("a.example:80")},
		{"rest with L7 fields", l7Fields("rest"), []ProposalEndpoint{{HostPort: "a.example:80",
			Layer: "L7 REST · read-only", Path: "/orders/**", Allow: []string{"GET /orders"}, Deny: []string{"DELETE /orders"}}}},
		{"rest with preset", v1.PolicyNetworkEndpoint{Host: "registry.npmjs.org", Port: 443, Protocol: "REST",
			Access: v1.NetworkAccessPresetReadOnly},
			[]ProposalEndpoint{{HostPort: "registry.npmjs.org:443", Layer: "L7 REST · read-only"}}},
		{"unknown protocol", v1.PolicyNetworkEndpoint{Host: "a.example", Port: 1, Protocol: "grpc",
			Access: v1.NetworkAccessPresetFull},
			[]ProposalEndpoint{{HostPort: "a.example:1", Layer: "L7 grpc · full"}}},
		{"rules", v1.PolicyNetworkEndpoint{Host: "api.github.com", Port: 443, Protocol: "graphql", Path: "/graphql",
			Access: v1.NetworkAccessPresetReadWrite,
			Rules: []v1.L7Rule{
				{Allow: &types.L7Allow{Method: "GET", Path: "/repos/**", Query: glob}},
				{Allow: &types.L7Allow{OperationType: "query", Fields: []string{"viewer", "repository"}}},
				{Allow: &types.L7Allow{Command: "SELECT", Params: map[string]types.L7QueryMatcher{"db": {Any: []string{"a", "b"}}}}},
				{Allow: &types.L7Allow{}},
				{},
			},
			DenyRules: []types.L7DenyRule{{Path: "/admin"}},
		}, []ProposalEndpoint{{HostPort: "api.github.com:443", Layer: "L7 GraphQL · read-write", Path: "/graphql",
			Allow: []string{
				"GET /repos/**; query page=*, ref=main",
				"graphql query *; fields viewer,repository",
				"command SELECT; params db in [a,b]",
				"*",
			},
			Deny: []string{"* /admin"},
		}}},
	}
	for _, tt := range tests {
		if got := endpoints(tt.ep); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: endpoints =\n%+v\nwant\n%+v", tt.name, got, tt.want)
		}
	}
}

func TestReview(t *testing.T) {
	tests := []struct {
		appErr, validation string
		label, detail      string
	}{
		{"", "", "", ""},
		{"", " \n", "", ""},
		{"", "prover: no new findings", "review required", "Requires review · no additional risk detected"},
		{"", "prover: 2 findings\n credential_reach: token can write\ncredential_reach: again\n\ndata_exfiltration: open host\nno colon",
			"review required", "Requires review · possible issues: credential reach, data exfiltration"},
		{"", "prover: timed out", "review required", "Requires review · possible issues: prover: timed out"},
		{"policy version changed", "prover: no new findings", "application blocked",
			"Candidate cannot be applied: policy version changed"},
	}
	for _, tt := range tests {
		if label, detail := review(tt.appErr, tt.validation); label != tt.label || detail != tt.detail {
			t.Errorf("review(%q, %q) = %q, %q, want %q, %q", tt.appErr, tt.validation, label, detail, tt.label, tt.detail)
		}
	}
}

func TestProposals(t *testing.T) {
	t0 := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
	at := func(c v1.PolicyChunk, d time.Duration) v1.PolicyChunk {
		c.CreatedAt = t0.Add(d)
		return c
	}
	multi := chunk("b", "pending", "", 0, "/usr/bin/node")
	multi.ProposedRule.Endpoints = []v1.PolicyNetworkEndpoint{
		{Host: "api.example.com", Ports: []uint32{443, 8443}},
		{Host: "::1", Ports: []uint32{80}},
	}
	noted := chunk("e", "pending", "pypi.org", 443, "/usr/bin/python3")
	noted.SecurityNotes = " Destination is a package registry.\n"
	noted.ApplicationError = "\tpolicy version changed "
	noted.ReviewToken = "9369a70aac1c"
	got := proposals([]v1.PolicyChunk{
		at(chunk("c", "pending", "ports.ubuntu.com", 80, "/usr/lib/apt/methods/http"), time.Minute),
		at(multi, 2*time.Minute),
		at(v1.PolicyChunk{ID: "a", Status: "pending", Binary: "/bin/true"}, 0), // no proposed rule
		at(v1.PolicyChunk{ID: "d", Status: "pending", Binary: "/bin/true", SupersedesChunkID: "a0"}, time.Minute),
		at(noted, 3*time.Minute),
	})
	want := []PolicyProposal{ // newest first, then by ID
		{ID: "e", Endpoints: l4("pypi.org:443"), Binary: "/usr/bin/python3", Created: t0.Add(3 * time.Minute),
			SecurityNotes: "Destination is a package registry.", ApplicationError: "policy version changed",
			ReviewLabel: "application blocked", ReviewDetail: "Candidate cannot be applied: policy version changed",
			ReviewToken: "9369a70aac1c"},
		{ID: "b", Endpoints: l4("api.example.com:443", "api.example.com:8443", "[::1]:80"), Binary: "/usr/bin/node",
			Created: t0.Add(2 * time.Minute)},
		{ID: "c", Endpoints: l4("ports.ubuntu.com:80"), Binary: "/usr/lib/apt/methods/http", Created: t0.Add(time.Minute)},
		{ID: "d", Binary: "/bin/true", Supersedes: "a0", Created: t0.Add(time.Minute)},
		{ID: "a", Binary: "/bin/true", Created: t0},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("proposals =\n%+v\nwant\n%+v", got, want)
	}
}

func TestAttachProposals(t *testing.T) {
	ctx := context.Background()
	apt := chunk("c1", "pending", "ports.ubuntu.com", 80, "/usr/lib/apt/methods/http")
	c := withDrafts{ClientInterface: fake.NewClient(), drafts: map[string][]v1.PolicyChunk{
		"default/a": {apt, chunk("c2", "rejected", "evil.example", 443, "/usr/bin/curl")},
	}}

	t.Run("pending and decided, sandbox gone", func(t *testing.T) {
		sbs := []Sandbox{{Name: "a", Workspace: "default"}, {Name: "gone", Workspace: "default"}}
		attachProposals(ctx, c, sbs)
		want := []Sandbox{
			{Name: "a", Workspace: "default",
				Proposals: []PolicyProposal{{ID: "c1", Endpoints: l4("ports.ubuntu.com:80"), Binary: apt.Binary}},
				Decided:   []DecidedProposal{{ID: "c2", Destination: "evil.example:443", Binary: "/usr/bin/curl"}}},
			{Name: "gone", Workspace: "default"},
		}
		if !reflect.DeepEqual(sbs, want) {
			t.Errorf("sandboxes =\n%+v\nwant\n%+v", sbs, want)
		}
	})
	t.Run("failed read leaves the other sandboxes theirs", func(t *testing.T) {
		c := c
		c.fail = "b"
		sbs := []Sandbox{{Name: "a", Workspace: "default"}, {Name: "b", Workspace: "default"}}
		attachProposals(ctx, c, sbs)
		if len(sbs[0].Proposals) != 1 || len(sbs[0].Decided) != 1 || sbs[0].ProposalErr != "" {
			t.Errorf("sandbox a = %+v", sbs[0])
		}
		if sbs[1].Proposals != nil || sbs[1].Decided != nil || !strings.HasPrefix(sbs[1].ProposalErr, "policy draft of default/b: ") {
			t.Errorf("sandbox b = %+v", sbs[1])
		}
	})
	t.Run("slow read has its own timeout", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			sbs := []Sandbox{{Name: "hang", Workspace: "default"}, {Name: "a", Workspace: "default"}}
			start := time.Now()
			attachProposals(ctx, c, sbs)
			if took := time.Since(start); took != fetchTimeout {
				t.Errorf("took %v, want %v", took, fetchTimeout)
			}
			if !strings.Contains(sbs[0].ProposalErr, context.DeadlineExceeded.Error()) {
				t.Errorf("sandbox hang: error %q", sbs[0].ProposalErr)
			}
			if len(sbs[1].Proposals) != 1 || sbs[1].ProposalErr != "" {
				t.Errorf("sandbox a = %+v", sbs[1])
			}
		})
	})
	t.Run("at most maxDraftReads at a time, each with a full timeout", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := c
			c.running, c.most = new(atomic.Int32), new(atomic.Int32)
			sbs := make([]Sandbox, maxDraftReads+1, maxDraftReads+2)
			for i := range sbs {
				sbs[i] = Sandbox{Name: fmt.Sprint("hang", i), Workspace: "default"}
			}
			sbs = append(sbs, Sandbox{Name: "a", Workspace: "default"})
			start := time.Now()
			attachProposals(ctx, c, sbs)
			if took := time.Since(start); took != 2*fetchTimeout {
				t.Errorf("took %v, want %v", took, 2*fetchTimeout)
			}
			if most := c.most.Load(); most != maxDraftReads {
				t.Errorf("%d reads at a time, want %d", most, maxDraftReads)
			}
			// The last hanging read waited for a free place and still
			// ran into its timeout, not into one that was used up.
			if err := sbs[maxDraftReads].ProposalErr; !strings.Contains(err, context.DeadlineExceeded.Error()) {
				t.Errorf("last hanging sandbox: error %q", err)
			}
			if last := sbs[len(sbs)-1]; len(last.Proposals) != 1 || last.ProposalErr != "" {
				t.Errorf("sandbox a = %+v", last)
			}
		})
	})
	t.Run("all reads end within draftsTimeout", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			sbs := make([]Sandbox, 3*maxDraftReads)
			for i := range sbs {
				sbs[i] = Sandbox{Name: fmt.Sprint("hang", i), Workspace: "default"}
			}
			start := time.Now()
			attachProposals(ctx, c, sbs)
			if took := time.Since(start); took != draftsTimeout {
				t.Errorf("took %v, want %v", took, draftsTimeout)
			}
			for _, sb := range sbs {
				if !strings.Contains(sb.ProposalErr, context.DeadlineExceeded.Error()) {
					t.Errorf("sandbox %s: error %q", sb.Name, sb.ProposalErr)
				}
			}
		})
	})
}

func TestDecided(t *testing.T) {
	t0 := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	c := func(id, status string, decided time.Duration, edit func(*v1.PolicyChunk)) v1.PolicyChunk {
		c := chunk(id, status, "api.github.com", 443, "/usr/bin/gh")
		c.DecidedAt = t0.Add(decided)
		c.ReviewToken = "t-" + id
		c.RuleName = "rule_" + id
		if edit != nil {
			edit(&c)
		}
		return c
	}
	gh := func(d DecidedProposal, decided time.Duration) DecidedProposal {
		d.Destination, d.Binary, d.Decided, d.ReviewToken = "api.github.com:443", "/usr/bin/gh", t0.Add(decided), "t-"+d.ID
		d.RuleName = "rule_" + d.ID
		return d
	}
	got := decided([]v1.PolicyChunk{
		c("plain", "approved", time.Minute, nil),
		c("pending", "pending", 0, nil),
		c("other", "superseded", 0, nil),
		c("auto", "approved", 3*time.Minute, func(c *v1.PolicyChunk) { c.ValidationResult = " prover: no new findings\n" }),
		c("reviewed", "approved", 2*time.Minute, func(c *v1.PolicyChunk) {
			c.ValidationResult = "prover: 1 finding\ncredential_reach_expansion: gh"
			c.RejectionReason = "an older note" // kept by the gateway, stale
		}),
		c("noted", "rejected", 5*time.Minute, func(c *v1.PolicyChunk) {
			c.RejectionReason = " use the read-only\n rule instead "
			c.ValidationResult = "prover: no new findings"
		}),
		c("blocked", "rejected", 4*time.Minute, func(c *v1.PolicyChunk) { c.ApplicationError = " policy version changed " }),
		c("b", "rejected", time.Minute, nil),
		{ID: "bare", Status: "approved", ApplicationError: "x", ValidationResult: "prover: no new findings"}, // no rule, never decided
	})
	want := []DecidedProposal{ // latest decision first, then by ID
		gh(DecidedProposal{ID: "noted", Note: "use the read-only rule instead"}, 5*time.Minute),
		gh(DecidedProposal{ID: "blocked", ApplicationError: "policy version changed"}, 4*time.Minute),
		gh(DecidedProposal{ID: "auto", Approved: true, Label: "auto-approved"}, 3*time.Minute),
		gh(DecidedProposal{ID: "reviewed", Approved: true, Label: "reviewed"}, 2*time.Minute),
		gh(DecidedProposal{ID: "b"}, time.Minute),
		gh(DecidedProposal{ID: "plain", Approved: true}, time.Minute),
		{ID: "bare", Approved: true, ApplicationError: "x"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("decided =\n%+v\nwant\n%+v", got, want)
	}
}

// TestLiveApproveOutdatedToken approves a proposal on the mTLS test gateway
// with an outdated review token: the gateway refuses, and the proposal
// stays pending. It never approves for real: a proposal without a review
// token would be approved without a check, so it only picks one that has
// a token.
func TestLiveApproveOutdatedToken(t *testing.T) {
	s := livePoll(t, "test-gateway", "shellight-test", "mtls")
	sb, p, ok := liveProposal(s)
	if !ok {
		t.Skip("no pending policy proposal with a review token; run scripts/test-gateway.sh propose")
	}
	err := Approve(context.Background(), sb.Workspace, sb.Name, p.ID, "outdated-"+p.ReviewToken)
	var se *v1.StatusError
	if !errors.As(err, &se) || se.GRPCCode != 9 || !strings.Contains(se.Message, "review token") {
		t.Fatalf("Approve with an outdated token = %v, want FAILED_PRECONDITION about the review token", err)
	}
	t.Logf("gateway: %s", se.Message)
	again := poll(context.Background())
	if !hasProposalID(again, p.ID) {
		t.Errorf("proposal %s is no longer pending", p.ID)
	}
}

func TestRejectNote(t *testing.T) {
	long := strings.Repeat("ä", maxRejectNote-1) + " bc"
	for in, want := range map[string]string{
		"":                               "",
		" \n\t ":                         "",
		"  use the read-only rule  ":     "use the read-only rule",
		"too broad\r\n  use L7\tinstead": "too broad use L7 instead",
		long:                             strings.Repeat("ä", maxRejectNote-1),
		"no\x00 \x1b[31mred\u0085here":   "no [31mred here",
		"a\u202eb\u2066c\u200fd":         "abcd",
		"👩\u200d💻 ok":                    "👩\u200d💻 ok",
	} {
		if got := rejectNote(in); got != want {
			t.Errorf("rejectNote(%q) = %q, want %q", in, got, want)
		}
	}
	// An empty reason would leave an earlier reject's note on the proposal.
	if got := rejectNote(revokeNote); got != revokeNote {
		t.Errorf("rejectNote(revokeNote) = %q, want it unchanged", got)
	}
}

// TestLiveRejectUnknown rejects a proposal that no sandbox on the mTLS
// test gateway has, with a note.
func TestLiveRejectUnknown(t *testing.T) {
	s := livePoll(t, "test-gateway", "shellight-test", "mtls")
	if len(s.Info.Sandboxes) == 0 {
		t.Skip("no sandbox; run scripts/test-gateway.sh propose")
	}
	sb := s.Info.Sandboxes[0]
	err := Reject(context.Background(), sb.Workspace, sb.Name, "00000000-0000-0000-0000-000000000000", "  live test note  ")
	if !v1.IsNotFound(err) {
		t.Fatalf("Reject of an unknown proposal = %v, want NotFound", err)
	}
}

// TestLiveRevokeUnknown revokes a proposal that no sandbox on the mTLS test
// gateway has.
func TestLiveRevokeUnknown(t *testing.T) {
	s := livePoll(t, "test-gateway", "shellight-test", "mtls")
	if len(s.Info.Sandboxes) == 0 {
		t.Skip("no sandbox; run scripts/test-gateway.sh propose")
	}
	sb := s.Info.Sandboxes[0]
	err := Revoke(context.Background(), sb.Workspace, sb.Name, "00000000-0000-0000-0000-000000000000")
	if !v1.IsNotFound(err) {
		t.Fatalf("Revoke of an unknown proposal = %v, want NotFound", err)
	}
}

// hasProposalID reports whether a sandbox in s has the proposal id.
func hasProposalID(s Status, id string) bool {
	for _, sb := range s.Info.Sandboxes {
		for _, p := range sb.Proposals {
			if p.ID == id {
				return true
			}
		}
	}
	return false
}
