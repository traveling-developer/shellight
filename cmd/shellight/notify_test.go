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
		{"another endpoint under the same name is a gateway switch", []round{
			{withProposals("gw"), nil},
			{moved(withProposals("gw", proposal("c1", ""))), nil},
			{moved(withProposals("gw", proposal("c1", ""), proposal("c2", ""))), map[string][]string{"fwtest": {"c2"}}},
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
	if got, ok := clickTarget(ns[0].data(), "gw"); !ok || got != want {
		t.Errorf("clickTarget = %v, %v; want %v, true", got, ok, want)
	}
	// A sandbox of the same name on another gateway is not selected.
	if got, ok := clickTarget(ns[0].data(), "other"); ok {
		t.Errorf("clickTarget on another gateway = %v, true; want ok false", got)
	}
	// Notifications from builds before the tab open Overview.
	want.Tab = tabOverview
	if got, ok := clickTarget(map[string]any{"workspace": "team", "name": "fwtest", "gateway": "gw"}, "gw"); !ok || got != want {
		t.Errorf("clickTarget without tab = %v, %v; want %v, true", got, ok, want)
	}
	// Notifications from builds before the gateway may be of another one.
	if got, ok := clickTarget(map[string]any{"workspace": "team", "name": "fwtest", "tab": tabProposals}, "gw"); ok {
		t.Errorf("clickTarget without gateway = %v, true; want ok false", got)
	}
	// Notifications from builds before data carry no user info.
	if got, ok := clickTarget(nil, "gw"); ok {
		t.Errorf("clickTarget(nil) = %v, true; want ok false", got)
	}
}

// sandbox is a sandbox of workspace team in state st.
func sandbox(name string, st gateway.State) gateway.Sandbox {
	return gateway.Sandbox{Workspace: "team", Name: name, State: st}
}

// moved is s with the gateway at another endpoint.
func moved(s gateway.Status) gateway.Status {
	s.Endpoint = "https://127.0.0.1:9999"
	return s
}

// sandboxes is a status of gateway gw with sbs.
func sandboxes(gw string, sbs ...gateway.Sandbox) gateway.Status {
	return gateway.Status{Name: gw, Info: gateway.Info{Sandboxes: sbs}}
}

// eventNames returns the sandbox events as "name failed" or "name gone".
func eventNames(es []sandboxEvent) []string {
	var out []string
	for _, e := range es {
		if e.Gone {
			out = append(out, e.Sandbox+" gone")
		} else {
			out = append(out, e.Sandbox+" failed")
		}
	}
	return out
}

func TestSandboxTracker(t *testing.T) {
	const (
		ok      = gateway.StateOK
		busy    = gateway.StateBusy
		failed  = gateway.StateError
		stopped = gateway.StateStopped
	)
	down := gateway.Status{Name: "gw", Err: errors.New("down")}
	type round struct {
		s    gateway.Status
		want []string
	}
	tests := []struct {
		name   string
		rounds []round
	}{
		{"failed at start does not notify", []round{
			{sandboxes("gw", sandbox("a", failed)), nil},
			{sandboxes("gw", sandbox("a", failed)), nil},
		}},
		{"entering the error state notifies once", []round{
			{sandboxes("gw", sandbox("a", ok)), nil},
			{sandboxes("gw", sandbox("a", failed)), []string{"a failed"}},
			{sandboxes("gw", sandbox("a", failed)), nil},
		}},
		{"a new reason in the error state does not notify", []round{
			{sandboxes("gw", sandbox("a", busy)), nil},
			{sandboxes("gw", gateway.Sandbox{Workspace: "team", Name: "a", State: failed, Reason: "x"}), []string{"a failed"}},
			{sandboxes("gw", gateway.Sandbox{Workspace: "team", Name: "a", State: failed, Reason: "y"}), nil},
		}},
		{"failing again after a restart notifies again", []round{
			{sandboxes("gw", sandbox("a", failed)), nil},
			{sandboxes("gw", sandbox("a", busy)), nil},
			{sandboxes("gw", sandbox("a", failed)), []string{"a failed"}},
		}},
		{"stopping and a crash loop do not notify", []round{
			{sandboxes("gw", sandbox("a", ok), sandbox("b", ok)), nil},
			{sandboxes("gw", sandbox("a", busy), sandbox("b", busy)), nil},
			{sandboxes("gw", sandbox("a", stopped), sandbox("b", busy)), nil},
		}},
		{"a new sandbox already failed notifies", []round{
			{sandboxes("gw"), nil},
			{sandboxes("gw", sandbox("a", failed)), []string{"a failed"}},
		}},
		{"a disappeared sandbox notifies once", []round{
			{sandboxes("gw", sandbox("a", ok), sandbox("b", failed)), nil},
			{sandboxes("gw"), []string{"a gone", "b gone"}},
			{sandboxes("gw"), nil},
		}},
		{"the same name in another workspace is another sandbox", []round{
			{sandboxes("gw", sandbox("a", ok)), nil},
			{sandboxes("gw", gateway.Sandbox{Workspace: "other", Name: "a", State: ok}), []string{"a gone"}},
		}},
		{"an unreachable gateway does not notify, what changed meanwhile does after", []round{
			{sandboxes("gw", sandbox("a", ok), sandbox("b", ok)), nil},
			{down, nil},
			{down, nil},
			{sandboxes("gw", sandbox("a", failed)), []string{"a failed", "b gone"}},
		}},
		{"first round is an error", []round{
			{gateway.Status{Err: errors.New("no config")}, nil},
			{sandboxes("gw", sandbox("a", failed)), nil},
		}},
		{"gateway switch does not notify", []round{
			{sandboxes("gw", sandbox("a", ok)), nil},
			{sandboxes("other", sandbox("b", failed)), nil},
			{sandboxes("other"), []string{"b gone"}},
		}},
		{"another endpoint under the same name is a gateway switch", []round{
			{sandboxes("gw", sandbox("a", ok)), nil},
			{moved(sandboxes("gw", sandbox("b", failed))), nil},
			{moved(sandboxes("gw")), []string{"b gone"}},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var tr sandboxTracker
			for i, r := range tt.rounds {
				if got := eventNames(tr.update(r.s)); !reflect.DeepEqual(got, r.want) {
					t.Errorf("round %d: events = %v, want %v", i+1, got, r.want)
				}
			}
		})
	}
}

func TestSandboxEventNotification(t *testing.T) {
	code := int32(137)
	tests := []struct {
		name string
		e    sandboxEvent
		want notification
	}{
		{"failed with reason",
			sandboxEvent{Workspace: "team", Sandbox: "scraper", Gateway: "openshell", Reason: "image pull failed: ghcr.io/example/scraper:latest", ExitCode: &code},
			notification{ID: "failed-openshell/team/scraper", Title: "scraper failed", Body: "image pull failed: ghcr.io/example/scraper:latest",
				Data: map[string]any{"workspace": "team", "name": "scraper", "gateway": "openshell", "tab": tabOverview}}},
		{"failed with exit code only",
			sandboxEvent{Workspace: "team", Sandbox: "scraper", Gateway: "openshell", ExitCode: &code},
			notification{ID: "failed-openshell/team/scraper", Title: "scraper failed", Body: "Its main process exited with code 137",
				Data: map[string]any{"workspace": "team", "name": "scraper", "gateway": "openshell", "tab": tabOverview}}},
		{"failed without reason",
			sandboxEvent{Workspace: "team", Sandbox: "scraper", Gateway: "openshell"},
			notification{ID: "failed-openshell/team/scraper", Title: "scraper failed", Body: "Click to see it in shellight",
				Data: map[string]any{"workspace": "team", "name": "scraper", "gateway": "openshell", "tab": tabOverview}}},
		{"gone",
			sandboxEvent{Workspace: "team", Sandbox: "old-test", Gone: true, Gateway: "openshell"},
			notification{ID: "gone-openshell/team/old-test", Title: "old-test is gone", Body: "It no longer exists on gateway openshell"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.e.notification(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("notification = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// TestSandboxClickTarget follows sandbox events through the data of their
// notifications to what a click opens: a failed sandbox on Overview, for a
// gone one only the dashboard.
func TestSandboxClickTarget(t *testing.T) {
	var tr sandboxTracker
	tr.update(sandboxes("gw", sandbox("a", gateway.StateOK), sandbox("b", gateway.StateOK)))
	es := tr.update(sandboxes("gw", sandbox("a", gateway.StateError)))
	if len(es) != 2 {
		t.Fatalf("events = %+v, want two", es)
	}
	want := Selection{Workspace: "team", Name: "a", Tab: tabOverview}
	if got, ok := clickTarget(es[0].notification().Data, "gw"); !ok || got != want {
		t.Errorf("failed: clickTarget = %v, %v; want %v, true", got, ok, want)
	}
	if got, ok := clickTarget(es[1].notification().Data, "gw"); ok {
		t.Errorf("gone: clickTarget = %v, true; want ok false", got)
	}
}
