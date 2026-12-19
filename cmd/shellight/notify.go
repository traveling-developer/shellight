package main

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"regexp"
	"slices"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/traveling-developer/shellight/internal/gateway"
)

// gatewayRef tells gateways apart as Poll does: a gateway whose name keeps
// another endpoint counts as another gateway.
type gatewayRef struct{ name, endpoint string }

// refOf is the gateway of round s.
func refOf(s gateway.Status) gatewayRef {
	return gatewayRef{name: s.Name, endpoint: s.Endpoint}
}

// proposalTracker finds the policy proposals that are new since the last
// poll round.
type proposalTracker struct {
	gateway gatewayRef // the gateway the seen IDs belong to
	// seen holds the chunk IDs per sandbox; nil before the first round.
	seen map[SandboxKey]map[string]bool
	// unread are the sandboxes whose proposals could not be read since the
	// first round: what they have pending was never remembered.
	unread map[SandboxKey]bool
}

// notice is one notification: the new policy proposals of one sandbox.
type notice struct {
	Workspace string
	Sandbox   string
	Gateway   string // the name of the gateway of the sandbox
	Proposals []gateway.PolicyProposal
}

// update returns the new policy proposals of s, one notice per sandbox. The
// first round, and the first round after a gateway switch (also to another
// endpoint under the same name), only remember
// what is pending. A refined chunk that replaces a known one is not new;
// it names the initial chunk, so that ID stays known while the refined one
// is pending. A round with an error changes nothing.
//
// A sandbox whose proposals could not be read says nothing about them: its
// IDs are kept until the read works, so its proposals are not new again
// then; the IDs of the other sandboxes are forgotten as usual. If the read
// failed from the first round on, the first read that works only remembers,
// like a first round.
func (t *proposalTracker) update(s gateway.Status) []notice {
	if s.Err != nil {
		return nil
	}
	first := t.seen == nil || t.gateway != refOf(s)
	seen := make(map[SandboxKey]map[string]bool)
	unread := make(map[SandboxKey]bool)
	var notices []notice
	for _, sb := range s.Info.Sandboxes {
		key := SandboxKey{Workspace: sb.Workspace, Name: sb.Name}
		quiet := first || t.unread[key]
		was := t.seen[key] // chunk IDs are unique on the gateway
		if sb.ProposalErr != "" {
			if quiet {
				unread[key] = true
			} else if was != nil {
				seen[key] = was
			}
			continue
		}
		now := make(map[string]bool)
		var fresh []gateway.PolicyProposal
		for _, p := range sb.Proposals {
			now[p.ID] = true
			if p.Supersedes != "" {
				now[p.Supersedes] = true
			}
			if !quiet && !was[p.ID] && (p.Supersedes == "" || !was[p.Supersedes]) {
				fresh = append(fresh, p)
			}
		}
		seen[key] = now
		if len(fresh) > 0 {
			notices = append(notices, notice{Workspace: sb.Workspace, Sandbox: sb.Name, Gateway: s.Name, Proposals: fresh})
		}
	}
	t.gateway, t.seen, t.unread = refOf(s), seen, unread
	return notices
}

// title is the notification title, e.g. "fwtest: 3 new policy proposals".
func (n notice) title() string {
	if len(n.Proposals) > 1 {
		return fmt.Sprintf("%s: %d new policy proposals", n.Sandbox, len(n.Proposals))
	}
	return n.Sandbox + ": new policy proposal"
}

// reviewHint is the body of a notification that names no endpoint.
const reviewHint = "Click to review in shellight"

// body is the notification text: the destination (host:port) of a single
// proposal, else the hosts of the destinations, each once, in the order of
// the poll round: "a", "a and b" or "a, b and 2 more". It is a hint to
// click if no proposal has an endpoint.
func (n notice) body() string {
	if len(n.Proposals) == 1 {
		if eps := n.Proposals[0].Endpoints; len(eps) > 0 {
			return eps[0].HostPort
		}
	}
	var hosts []string
	seen := make(map[string]bool)
	for _, p := range n.Proposals {
		if len(p.Endpoints) == 0 {
			continue
		}
		// The first endpoint is the destination, as in the Proposals tab.
		h := host(p.Endpoints[0].HostPort)
		if !seen[h] {
			seen[h] = true
			hosts = append(hosts, h)
		}
	}
	switch len(hosts) {
	case 0:
		return reviewHint
	case 1:
		return hosts[0]
	case 2:
		return hosts[0] + " and " + hosts[1]
	default:
		return fmt.Sprintf("%s, %s and %d more", hosts[0], hosts[1], len(hosts)-2)
	}
}

// portSuffix matches the port of a host:port, also of a bracketed IPv6
// address; a bare IPv6 address has no port to strip.
var portSuffix = regexp.MustCompile(`(\]|^[^:]*):\d+$`)

// host is hostPort without its port, as host() in the frontend.
func host(hostPort string) string {
	return portSuffix.ReplaceAllString(hostPort, "$1")
}

// data is what a notification carries for the click: the sandbox, its
// gateway and the tab to open it on.
func (n notice) data() map[string]any {
	return map[string]any{"workspace": n.Workspace, "name": n.Sandbox, "gateway": n.Gateway, "tab": tabProposals}
}

// notification is the macOS notification of n.
func (n notice) notification() notification {
	return notification{
		ID:    "proposal-" + n.Proposals[0].ID, // chunk IDs are unique
		Title: n.title(),
		Body:  n.body(),
		Data:  n.data(),
	}
}

// sandboxTracker finds the sandboxes that failed or disappeared since the
// last poll round that reached the gateway.
type sandboxTracker struct {
	gateway gatewayRef // the gateway the states belong to
	// states holds the state of each sandbox; nil before the first round.
	states map[SandboxKey]gateway.State
}

// sandboxEvent is a sandbox that failed or disappeared.
type sandboxEvent struct {
	Workspace string
	Sandbox   string
	Gone      bool   // it disappeared; else it failed
	Gateway   string // the name of the gateway it failed on or disappeared from
	Reason    string // why it failed; may be empty
	ExitCode  *int32 // of its main process if it failed; nil if none
}

// update returns the sandboxes that entered the error state since the last
// round, also new ones that are already in it, and those that the gateway
// no longer lists. The first round, and the first round after a gateway
// switch (also to another endpoint under the same name), only remember the
// states. A round with an error changes nothing:
// the next round that reaches the gateway compares with the last one that
// did, so what changed in between notifies then. A sandbox stopped, or
// completed with exit 0, is not in the error state, so it does not notify.
func (t *sandboxTracker) update(s gateway.Status) []sandboxEvent {
	if s.Err != nil {
		return nil
	}
	first := t.states == nil || t.gateway != refOf(s)
	states := make(map[SandboxKey]gateway.State, len(s.Info.Sandboxes))
	var events []sandboxEvent
	for _, sb := range s.Info.Sandboxes {
		key := SandboxKey{Workspace: sb.Workspace, Name: sb.Name}
		states[key] = sb.State
		if first || sb.State != gateway.StateError {
			continue
		}
		if was, ok := t.states[key]; ok && was == gateway.StateError {
			continue
		}
		events = append(events, sandboxEvent{Workspace: sb.Workspace, Sandbox: sb.Name, Gateway: s.Name, Reason: sb.Reason, ExitCode: sb.ExitCode})
	}
	if !first {
		var gone []SandboxKey
		for key := range t.states {
			if _, ok := states[key]; !ok {
				gone = append(gone, key)
			}
		}
		slices.SortFunc(gone, func(a, b SandboxKey) int {
			return cmp.Or(cmp.Compare(a.Workspace, b.Workspace), cmp.Compare(a.Name, b.Name))
		})
		for _, key := range gone {
			events = append(events, sandboxEvent{Workspace: key.Workspace, Sandbox: key.Name, Gone: true, Gateway: s.Name})
		}
	}
	t.gateway, t.states = refOf(s), states
	return events
}

// title is the notification title: "scraper failed" or "old-test is gone".
func (e sandboxEvent) title() string {
	if e.Gone {
		return e.Sandbox + " is gone"
	}
	return e.Sandbox + " failed"
}

// body is the notification text: where a gone sandbox was, else why it
// failed, its exit code if the gateway gives no reason, or a hint to click.
func (e sandboxEvent) body() string {
	switch {
	case e.Gone:
		return "It no longer exists on gateway " + e.Gateway
	case e.Reason != "":
		return e.Reason
	case e.ExitCode != nil:
		return fmt.Sprintf("Its main process exited with code %d", *e.ExitCode)
	}
	return "Click to see it in shellight"
}

// notification is the macOS notification of e. A click on a failed sandbox
// opens it on Overview; a gone sandbox carries no data, so a click only
// opens the dashboard. The ID is per gateway, sandbox and kind, so a
// sandbox that fails again replaces its notification instead of adding
// one, but a sandbox of the same name on another gateway does not.
func (e sandboxEvent) notification() notification {
	n := notification{Title: e.title(), Body: e.body()}
	key := e.Gateway + "/" + e.Workspace + "/" + e.Sandbox
	if e.Gone {
		n.ID = "gone-" + key
	} else {
		n.ID = "failed-" + key
		n.Data = map[string]any{"workspace": e.Workspace, "name": e.Sandbox, "gateway": e.Gateway, "tab": tabOverview}
	}
	return n
}

// notification is one macOS notification.
type notification struct {
	ID          string // a notification with the ID of a shown one replaces it
	Title, Body string
	Data        map[string]any // for the click, see clickTarget; nil if none
}

// clickTarget returns the sandbox and tab a click on a notification is
// for, from what data put into it; ok is false if it names no sandbox, as
// with notifications from builds before data existed. Without a tab, as
// from builds before the tab existed, it is Overview. shown is the name of
// the gateway shown: ok is also false for a sandbox of another gateway, or
// of an unknown one, as from builds before the gateway was put in, so a
// click does not select a sandbox of the same name on the gateway shown.
func clickTarget(userInfo map[string]any, shown string) (sel Selection, ok bool) {
	name, ok := userInfo["name"].(string)
	if gw, _ := userInfo["gateway"].(string); gw == "" || gw != shown {
		ok = false
	}
	ws, _ := userInfo["workspace"].(string)
	tab, _ := userInfo["tab"].(string)
	if tab == "" {
		tab = tabOverview
	}
	return Selection{Workspace: ws, Name: name, Tab: tab}, ok
}

// notifier sends notices as macOS notifications. It starts the Wails
// notification service itself rather than as an app service, so a failure
// is logged instead of stopping the app. macOS asks for permission only
// with the first notice, when there is something to show.
type notifier struct {
	mu      sync.Mutex
	service *notifications.NotificationService // nil until started
}

// start starts the notification service; call it before app.Run, as macOS
// hands a click that launches the app only to a handler set before the
// launch finishes. From then on a click on a notification, also on one from
// an earlier run in Notification Center, calls open with its sandbox and
// tab in its own goroutine, or with ok false if it names no sandbox, as one
// about a gone sandbox, or one of another gateway than shown() names;
// one that carries data but names no sandbox is logged. Starting asks for
// no permission.
func (n *notifier) start(shown func() string, open func(sel Selection, ok bool)) {
	svc := notifications.New()
	if err := svc.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		log.Printf("notifications: %v", err)
		return
	}
	svc.OnNotificationResponse(func(r notifications.NotificationResult) {
		switch {
		case r.Error != nil:
			log.Printf("notifications: %v", r.Error)
		case r.Response.ActionIdentifier == notifications.DefaultActionIdentifier:
			sel, ok := clickTarget(r.Response.UserInfo, shown())
			if _, named := r.Response.UserInfo["name"]; !named && len(r.Response.UserInfo) > 0 {
				log.Print("notifications: clicked notification names no sandbox")
			}
			// macOS calls this on the main thread. Opening the dashboard
			// waits for that thread, and showing the Dock icon from it
			// crashes the app.
			go open(sel, ok)
		}
	})
	n.mu.Lock()
	n.service = svc
	n.mu.Unlock()
}

// send shows the notifications ns. It blocks while macOS asks for
// permission, so call it in its own goroutine.
func (n *notifier) send(ns []notification) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.service == nil {
		return // start failed and logged why
	}
	// Asks only the first time; afterwards macOS answers right away.
	allowed, err := n.service.RequestNotificationAuthorization()
	if err != nil {
		log.Printf("notifications: %v", err)
		return
	}
	if !allowed {
		log.Print("notifications: not allowed in System Settings")
		return
	}
	for _, no := range ns {
		err := n.service.SendNotification(notifications.NotificationOptions{
			ID:    no.ID,
			Title: no.Title,
			Body:  no.Body,
			Data:  no.Data,
		})
		if err != nil {
			log.Printf("notifications: %v", err)
		}
	}
}
