package main

import (
	"errors"
	"reflect"
	"testing"

	"github.com/traveling-developer/shellight/internal/gateway"
)

// proposal is a policy proposal for ports.ubuntu.com:80.
func proposal(id, supersedes string) gateway.PolicyProposal {
	return gateway.PolicyProposal{ID: id, Endpoints: []gateway.ProposalEndpoint{{HostPort: "ports.ubuntu.com:80", Layer: "L4", TransportOnly: true}}, Supersedes: supersedes}
}

// withProposals is a status of gateway gw whose sandbox team/fwtest has ps.
func withProposals(gw string, ps ...gateway.PolicyProposal) gateway.Status {
	return gateway.Status{Name: gw, Info: gateway.Info{Sandboxes: []gateway.Sandbox{
		{Workspace: "team", Name: "fwtest", Proposals: ps},
	}}}
}

// withDecided is a status of gateway gw whose sandbox team/fwtest has no
// pending proposals and the decided ones ds.
func withDecided(gw string, ds ...gateway.DecidedProposal) gateway.Status {
	s := withProposals(gw)
	s.Info.Sandboxes[0].Decided = ds
	return s
}

// read is a sandbox whose policy proposals were read as ps; unread is one
// whose read failed.
func read(ps ...gateway.PolicyProposal) gateway.Sandbox {
	return gateway.Sandbox{Proposals: ps}
}

var unread = gateway.Sandbox{ProposalErr: "policy draft: down"}

// twoSandboxes is a status of gateway gw with the sandboxes a and b of
// workspace team.
func twoSandboxes(a, b gateway.Sandbox) gateway.Status {
	a.Workspace, a.Name = "team", "a"
	b.Workspace, b.Name = "team", "b"
	return gateway.Status{Name: "gw", Info: gateway.Info{Sandboxes: []gateway.Sandbox{a, b}}}
}

// ids returns the proposal IDs per sandbox of notices.
func ids(notices []notice) map[string][]string {
	if len(notices) == 0 {
		return nil
	}
	m := make(map[string][]string)
	for _, n := range notices {
		for _, p := range n.Proposals {
			m[n.Sandbox] = append(m[n.Sandbox], p.ID)
		}
	}
	return m
}

func TestProposalTracker(t *testing.T) {
	type round struct {
		s    gateway.Status
		want map[string][]string
	}
	tests := []struct {
		name   string
		rounds []round
	}{
		{"pending at start does not notify", []round{
			{withProposals("gw", proposal("c1", "")), nil},
			{withProposals("gw", proposal("c1", "")), nil},
		}},
		{"a decided proposal does not notify, also when it is revoked", []round{
			{withProposals("gw", proposal("c1", "")), nil},
			{withDecided("gw", gateway.DecidedProposal{ID: "c1", Approved: true}), nil},
			{withDecided("gw", gateway.DecidedProposal{ID: "c1"}), nil},
		}},
		{"new proposals notify once, bundled per sandbox", []round{
			{withProposals("gw", proposal("c1", "")), nil},
			{withProposals("gw", proposal("c1", ""), proposal("c2", ""), proposal("c3", "")),
				map[string][]string{"fwtest": {"c2", "c3"}}},
			{withProposals("gw", proposal("c1", ""), proposal("c2", ""), proposal("c3", "")), nil},
		}},
		{"one notice per sandbox", []round{
			{gateway.Status{Name: "gw"}, nil},
			{gateway.Status{Name: "gw", Info: gateway.Info{Sandboxes: []gateway.Sandbox{
				{Name: "a", Proposals: []gateway.PolicyProposal{proposal("c1", "")}},
				{Name: "b", Proposals: []gateway.PolicyProposal{proposal("c2", "")}},
			}}}, map[string][]string{"a": {"c1"}, "b": {"c2"}}},
		}},
		{"refined chunk of a known one does not notify", []round{
			{withProposals("gw", proposal("c1", "")), nil},
			{withProposals("gw", proposal("c2", "c1")), nil},
		}},
		{"second refinement of a known one does not notify", []round{
			{withProposals("gw", proposal("c1", "")), nil},
			{withProposals("gw", proposal("c2", "c1")), nil},
			{withProposals("gw", proposal("c3", "c1")), nil},
		}},
		{"refined chunk of an unknown one notifies", []round{
			{withProposals("gw"), nil},
			{withProposals("gw", proposal("c2", "c1")), map[string][]string{"fwtest": {"c2"}}},
		}},
		{"error round changes nothing", []round{
			{withProposals("gw"), nil},
			{gateway.Status{Name: "gw", Err: errors.New("down")}, nil},
			{withProposals("gw", proposal("c1", "")), map[string][]string{"fwtest": {"c1"}}},
		}},
		{"failed read of a sandbox forgets nothing and holds up no other sandbox", []round{
			{twoSandboxes(read(proposal("c1", "")), read()), nil},
			{twoSandboxes(unread, read(proposal("c2", ""))), map[string][]string{"b": {"c2"}}},
			{twoSandboxes(unread, read(proposal("c2", ""))), nil},
			{twoSandboxes(read(proposal("c1", ""), proposal("c3", "")), read(proposal("c2", ""))),
				map[string][]string{"a": {"c3"}}},
		}},
		{"IDs are forgotten once every sandbox is read again", []round{
			{twoSandboxes(read(proposal("c1", "")), read()), nil},
			{twoSandboxes(unread, read()), nil},
			{twoSandboxes(read(), read()), nil},
			{twoSandboxes(read(proposal("c1", "")), read()), map[string][]string{"a": {"c1"}}},
		}},
		{"failed read of a sandbox does not keep the IDs of another", []round{
			{twoSandboxes(read(proposal("c1", "")), read()), nil},
			{twoSandboxes(read(), unread), nil},
			{twoSandboxes(read(proposal("c1", "")), unread), map[string][]string{"a": {"c1"}}},
		}},
		{"read that fails from the first round on only remembers when it works", []round{
			{twoSandboxes(unread, read()), nil},
			{twoSandboxes(unread, read()), nil},
			{twoSandboxes(read(proposal("c1", "")), read()), nil},
			{twoSandboxes(read(proposal("c1", ""), proposal("c2", "")), read()), map[string][]string{"a": {"c2"}}},
		}},
		{"new sandbox whose first read fails notifies when it works", []round{
			{withProposals("gw"), nil},
			{twoSandboxes(unread, read()), nil},
			{twoSandboxes(read(proposal("c1", "")), read()), map[string][]string{"a": {"c1"}}},
		}},
		{"first round is an error", []round{
			{gateway.Status{Err: errors.New("no config")}, nil},
			{withProposals("gw", proposal("c1", "")), nil},
		}},
		{"gateway switch does not notify", []round{
			{withProposals("gw"), nil},
			{withProposals("other", proposal("c1", "")), nil},
			{withProposals("other", proposal("c1", ""), proposal("c2", "")), map[string][]string{"fwtest": {"c2"}}},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var tr proposalTracker
			for i, r := range tt.rounds {
				if got := ids(tr.update(r.s)); !reflect.DeepEqual(got, r.want) {
					t.Errorf("round %d: new = %v, want %v", i+1, got, r.want)
				}
			}
		})
	}
}

// to is a policy proposal whose destination is hostPort.
func to(hostPort string) gateway.PolicyProposal {
	return gateway.PolicyProposal{Endpoints: []gateway.ProposalEndpoint{{HostPort: hostPort}}}
}

func TestNoticeText(t *testing.T) {
	tests := []struct {
		name      string
		ps        []gateway.PolicyProposal
		wantTitle string
		wantBody  string
	}{
		{"one", []gateway.PolicyProposal{proposal("c1", "")},
			"fwtest: new policy proposal", "ports.ubuntu.com:80"},
		{"one without endpoint", []gateway.PolicyProposal{{ID: "c1"}},
			"fwtest: new policy proposal", "Click to review in shellight"},
		{"two", []gateway.PolicyProposal{to("api.github.com:443"), to("docs.expo.dev:443")},
			"fwtest: 2 new policy proposals", "api.github.com and docs.expo.dev"},
		{"three", []gateway.PolicyProposal{to("api.github.com:443"), to("docs.expo.dev:443"), to("registry.npmjs.org:443")},
			"fwtest: 3 new policy proposals", "api.github.com, docs.expo.dev and 1 more"},
		{"five", []gateway.PolicyProposal{to("e:1"), to("d:1"), to("c:1"), to("b:1"), to("a:1")},
			"fwtest: 5 new policy proposals", "e, d and 3 more"},
		{"same host on two ports", []gateway.PolicyProposal{to("x.example:80"), to("x.example:443")},
			"fwtest: 2 new policy proposals", "x.example"},
		{"same host among others", []gateway.PolicyProposal{to("a:80"), to("b:443"), to("a:443")},
			"fwtest: 3 new policy proposals", "a and b"},
		{"only the first endpoint is the destination", []gateway.PolicyProposal{
			{Endpoints: []gateway.ProposalEndpoint{{HostPort: "a:80"}, {HostPort: "z:80"}}}, to("b:443")},
			"fwtest: 2 new policy proposals", "a and b"},
		{"proposals without endpoint are left out", []gateway.PolicyProposal{{ID: "c1"}, to("a:443"), {ID: "c3"}},
			"fwtest: 3 new policy proposals", "a"},
		{"several without endpoint", []gateway.PolicyProposal{{ID: "c1"}, {ID: "c2"}},
			"fwtest: 2 new policy proposals", "Click to review in shellight"},
		{"host without port and IPv6", []gateway.PolicyProposal{to("plain.example"), to("[2001:db8::1]:443")},
			"fwtest: 2 new policy proposals", "plain.example and [2001:db8::1]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := notice{Workspace: "default", Sandbox: "fwtest", Proposals: tt.ps}
			if got := n.title(); got != tt.wantTitle {
				t.Errorf("title = %q, want %q", got, tt.wantTitle)
			}
			if got := n.body(); got != tt.wantBody {
				t.Errorf("body = %q, want %q", got, tt.wantBody)
			}
		})
	}
}

// TestClickTarget follows a notice from the tracker through the data of its
// notification back to the sandbox and tab to select.
func TestClickTarget(t *testing.T) {
	var tr proposalTracker
	tr.update(withProposals("gw"))
	ns := tr.update(withProposals("gw", proposal("c1", "")))
	if len(ns) != 1 {
		t.Fatalf("notices = %+v, want one", ns)
	}
	want := Selection{Workspace: "team", Name: "fwtest", Tab: tabProposals}
	if got, ok := clickTarget(ns[0].data()); !ok || got != want {
		t.Errorf("clickTarget = %v, %v; want %v, true", got, ok, want)
	}
	// Notifications from builds before the tab open Overview.
	want.Tab = tabOverview
	if got, ok := clickTarget(map[string]any{"workspace": "team", "name": "fwtest"}); !ok || got != want {
		t.Errorf("clickTarget without tab = %v, %v; want %v, true", got, ok, want)
	}
	// Notifications from builds before data carry no user info.
	if got, ok := clickTarget(nil); ok {
		t.Errorf("clickTarget(nil) = %v, true; want ok false", got)
	}
}
