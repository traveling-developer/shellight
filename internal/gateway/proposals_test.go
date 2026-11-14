package gateway

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	v1 "github.com/NVIDIA/OpenShell/sdk/go/openshell/v1"
	"github.com/NVIDIA/OpenShell/sdk/go/openshell/v1/fake"
	"github.com/NVIDIA/OpenShell/sdk/go/openshell/v1/types"
)

// withDrafts wraps an SDK client (the fake's GetDraft is unimplemented) so
// that GetDraft returns the chunks of drafts["workspace/name"] that match
// the status filter, or NotFound. GetDraft of the sandbox named fail fails.
type withDrafts struct {
	v1.ClientInterface
	drafts map[string][]v1.PolicyChunk
	fail   string
}

func (c withDrafts) Policy() v1.PolicyInterface {
	return draftPolicy{c.ClientInterface.Policy(), c.drafts, c.fail}
}

type draftPolicy struct {
	v1.PolicyInterface
	drafts map[string][]v1.PolicyChunk
	fail   string
}

func (p draftPolicy) GetDraft(_ context.Context, workspace, name string, opts ...v1.GetDraftOption) (*v1.DraftPolicy, error) {
	if name == p.fail {
		return nil, &types.StatusError{Code: types.ErrorUnavailable, Message: "down"}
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
		{ID: "e", Endpoints: []string{"pypi.org:443"}, Binary: "/usr/bin/python3", Created: t0.Add(3 * time.Minute),
			SecurityNotes: "Destination is a package registry.", ApplicationError: "policy version changed",
			ReviewToken: "9369a70aac1c"},
		{ID: "b", Endpoints: []string{"api.example.com:443", "api.example.com:8443", "[::1]:80"}, Binary: "/usr/bin/node",
			Created: t0.Add(2 * time.Minute)},
		{ID: "c", Endpoints: []string{"ports.ubuntu.com:80"}, Binary: "/usr/lib/apt/methods/http", Created: t0.Add(time.Minute)},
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

	t.Run("pending only, sandbox gone", func(t *testing.T) {
		sbs := []Sandbox{{Name: "a", Workspace: "default"}, {Name: "gone", Workspace: "default"}}
		if err := attachProposals(ctx, c, sbs); err != nil {
			t.Fatal(err)
		}
		want := []Sandbox{
			{Name: "a", Workspace: "default", Proposals: []PolicyProposal{{ID: "c1", Endpoints: []string{"ports.ubuntu.com:80"}, Binary: apt.Binary}}},
			{Name: "gone", Workspace: "default"},
		}
		if !reflect.DeepEqual(sbs, want) {
			t.Errorf("sandboxes =\n%+v\nwant\n%+v", sbs, want)
		}
	})
	t.Run("error leaves all sandboxes without proposals", func(t *testing.T) {
		c := c
		c.fail = "b"
		sbs := []Sandbox{{Name: "a", Workspace: "default"}, {Name: "b", Workspace: "default"}}
		if err := attachProposals(ctx, c, sbs); err == nil || sbs[0].Proposals != nil {
			t.Errorf("attachProposals = %v, sandboxes %+v", err, sbs)
		}
	})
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

// TestLiveRejectUnknown rejects a proposal that no sandbox on the mTLS
// test gateway has.
func TestLiveRejectUnknown(t *testing.T) {
	s := livePoll(t, "test-gateway", "shellight-test", "mtls")
	if len(s.Info.Sandboxes) == 0 {
		t.Skip("no sandbox; run scripts/test-gateway.sh propose")
	}
	sb := s.Info.Sandboxes[0]
	err := Reject(context.Background(), sb.Workspace, sb.Name, "00000000-0000-0000-0000-000000000000")
	if !v1.IsNotFound(err) {
		t.Fatalf("Reject of an unknown proposal = %v, want NotFound", err)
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
