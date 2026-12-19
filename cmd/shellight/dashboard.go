package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/dock"

	"github.com/traveling-developer/shellight/internal/gateway"
	"github.com/traveling-developer/shellight/internal/terminal"
)

// statusEvent carries a DashboardStatus to the dashboard after every poll
// round that changed something.
const statusEvent = "dashboard:status"

// selectEvent carries a Selection to an open dashboard to select that
// sandbox on its tab.
const selectEvent = "dashboard:select"

// logsEvent carries a DashboardLogs to the dashboard while its Logs tab
// follows a sandbox.
const logsEvent = "dashboard:logs"

func init() {
	application.RegisterEvent[DashboardStatus](statusEvent)
	application.RegisterEvent[Selection](selectEvent)
	application.RegisterEvent[DashboardLogs](logsEvent)
}

// SandboxKey identifies a sandbox.
type SandboxKey struct {
	Workspace string `json:"workspace"`
	Name      string `json:"name"`
}

// The tabs a Selection opens a sandbox on.
const (
	tabOverview  = "overview"
	tabProposals = "proposals"
)

// Selection is a sandbox to select in the dashboard and the tab to open it
// on. The dashboard opens Overview for a tab it does not know.
type Selection struct {
	Workspace string `json:"workspace"`
	Name      string `json:"name"`
	Tab       string `json:"tab"`
}

// DashboardStatus is what the dashboard shows of a poll round.
type DashboardStatus struct {
	Gateway DashboardGateway `json:"gateway"`
	Problem string           `json:"problem"` // what is wrong with the gateway, else empty
	Hint    string           `json:"hint"`    // what the user can do about Problem
	// Endpoint is that of the active gateway, empty if not known. Name and
	// Endpoint tell gateways apart, as in Poll.
	Endpoint string `json:"endpoint"`
	Detail   string `json:"detail"` // the error behind Problem
	// Round is the number of the poll round shown; 0 before the first.
	Round uint64 `json:"round"`
	// VersionHint is the banner about an untested gateway version, else empty.
	VersionHint string               `json:"versionHint"`
	Workspaces  []DashboardWorkspace `json:"workspaces"`
	// ForwardErr is set if listing the port forwards failed; then no
	// sandbox has forwards.
	ForwardErr string `json:"forwardErr"`
	// ProviderErr is set if reading the providers failed; then no
	// workspace has providers.
	ProviderErr string `json:"providerErr"`
}

// DashboardGateway is the active gateway in the sidebar head and the
// gateway view. Only Name is
// set while the gateway has a Problem, and only if it is known.
type DashboardGateway struct {
	Name string `json:"name"`
	// Health is Healthy, Degraded, Unhealthy or Unknown.
	Health string `json:"health"`
	// HealthState picks the shape and colour of Health: ok, busy, error, or
	// none for no result yet.
	HealthState string `json:"healthState"`
	Type        string `json:"type"`     // local or remote, empty if unknown
	Source      string `json:"source"`   // of its CLI config: user or system
	Version     string `json:"version"`  // without a leading "v"
	AuthMode    string `json:"authMode"` // mTLS, plaintext or none
	// SDKVersion is the OpenShell SDK version shellight is built with,
	// without a leading "v"; empty if unknown.
	SDKVersion string `json:"sdkVersion"`
	// Untested says that Version differs from SDKVersion in major or minor.
	Untested bool `json:"untested"`
}

// DashboardWorkspace is a workspace with its sandboxes and its providers,
// both sorted by name. A workspace shows if it has either.
type DashboardWorkspace struct {
	Name      string              `json:"name"`
	Sandboxes []DashboardSandbox  `json:"sandboxes"`
	Providers []DashboardProvider `json:"providers"`
}

// DashboardProvider is a provider of a workspace; it never carries
// credential or config values.
type DashboardProvider struct {
	Name string `json:"name"`
	// Profile is the name of its provider profile, or its type marked as
	// unprofiled; the bare type if the profiles could not be read, which
	// ProfileErr then says.
	Profile    string `json:"profile"`
	ProfileErr string `json:"profileErr"`
	Category   string `json:"category"` // of the profile, else empty
	// Credentials says how many required credentials it has, e.g. "1/1
	// required", and CredentialKeys how many in all, e.g. "1 key".
	// Credentials is empty without a profile. Both are empty if
	// CredentialErr says that counting them failed.
	Credentials    string `json:"credentials"`
	CredentialKeys string `json:"credentialKeys"`
	CredentialErr  string `json:"credentialErr"`
	// Endpoints and Binaries say what its profile brings into a policy,
	// e.g. "3 endpoints" and "2 binaries · inference"; empty without a
	// profile, Binaries also if there is nothing to say.
	Endpoints string `json:"endpoints"`
	Binaries  string `json:"binaries"`
	// ExpiresAt is when its first credential expires, in RFC 3339; empty
	// if none expires. The dashboard says how long until then, so the
	// text keeps up with the clock between poll rounds.
	ExpiresAt string `json:"expiresAt"`
}

// DashboardSandbox is a sandbox in the dashboard sidebar and its details.
type DashboardSandbox struct {
	Name      string `json:"name"`
	Workspace string `json:"workspace"`
	Phase     string `json:"phase"`
	State     string `json:"state"`  // ok, busy, error, stopped or suspended: its status shape
	Reason    string `json:"reason"` // why it failed (error) or what holds it up (busy), else empty
	// ExitCode is the exit code of its main process, in the phases it
	// describes: Error, Completed and Stopped. Else nil, also if there is
	// none.
	ExitCode *int32 `json:"exitCode"`
	// CanStop and CanStart say whether Stop and Start are offered in its
	// phase.
	CanStop       bool               `json:"canStop"`
	CanStart      bool               `json:"canStart"`
	Image         string             `json:"image"`   // of its template, else empty
	Created       string             `json:"created"` // RFC 3339; the dashboard formats it
	PolicyVersion uint32             `json:"policyVersion"`
	Forwards      []DashboardForward `json:"forwards"` // running ones, sorted by port
	// Proposals are the pending policy proposals, newest first.
	Proposals []DashboardProposal `json:"proposals"`
	// Decided are the approved and the rejected policy proposals, the
	// latest decision first.
	Decided []DashboardDecided `json:"decided"`
	// ProposalErr is set if reading the policy proposals of this sandbox
	// failed; then it has neither Proposals nor Decided.
	ProposalErr string `json:"proposalErr"`
	// Providers are the names of the providers it uses.
	Providers []string `json:"providers"`
}

// DashboardProposal is a pending policy proposal of a sandbox.
type DashboardProposal struct {
	ID       string `json:"id"`
	RuleName string `json:"ruleName"`
	// Endpoints are the endpoints of the proposed rule, one per port; the
	// first is the proposal's destination.
	Endpoints        []DashboardEndpoint `json:"endpoints"`
	Binary           string              `json:"binary"`
	Created          string              `json:"created"`          // RFC 3339
	Hits             int                 `json:"hits"`             // denied connections
	FirstSeen        string              `json:"firstSeen"`        // RFC 3339, empty if unknown
	LastSeen         string              `json:"lastSeen"`         // RFC 3339, empty if unknown
	Confidence       int                 `json:"confidence"`       // percent, 0 if the gateway gives none
	Rationale        string              `json:"rationale"`        // empty if none
	SecurityNotes    string              `json:"securityNotes"`    // empty if none
	ApplicationError string              `json:"applicationError"` // why the gateway cannot apply it, else empty
	ReviewLabel      string              `json:"reviewLabel"`      // e.g. "review required", empty if none
	ReviewDetail     string              `json:"reviewDetail"`     // the label in full, empty if none
	ReviewToken      string              `json:"reviewToken"`      // pass it back to ApproveProposal
}

// DashboardDecided is a decided policy proposal of a sandbox.
type DashboardDecided struct {
	ID          string `json:"id"`
	RuleName    string `json:"ruleName"`    // the key the rule has, or had, in the policy
	Approved    bool   `json:"approved"`    // else rejected
	Destination string `json:"destination"` // host:port, empty without an endpoint
	Binary      string `json:"binary"`
	// DecidedAt is RFC 3339 with the gateway's fraction of a second, so two
	// decisions within one second differ; empty if unknown.
	DecidedAt string `json:"decidedAt"`
	// Label is "auto-approved" or "reviewed" for an approved proposal the
	// gateway's checks said something about, else empty.
	Label string `json:"label"`
	Note  string `json:"note"` // the note sent with the reject, empty if none or approved
	// Blocked says that the gateway cannot apply the proposal, so it
	// refuses to approve it.
	Blocked     bool   `json:"blocked"`
	ReviewToken string `json:"reviewToken"` // pass it back to ApproveProposal
}

// DashboardEndpoint is one endpoint of a proposed rule.
type DashboardEndpoint struct {
	HostPort string `json:"hostPort"` // the host alone if the rule names no port
	Layer    string `json:"layer"`    // e.g. "L4", "L7 REST · read-only"
	// TransportOnly: the endpoint allows all traffic on its port and has
	// no path scope and no L7 rules.
	TransportOnly bool     `json:"transportOnly"`
	Path          string   `json:"path"`  // the path the L7 rules are limited to, else empty
	Allow         []string `json:"allow"` // L7 allow rules, e.g. "GET /repos/**"
	Deny          []string `json:"deny"`  // L7 deny rules
}

// DashboardForward is a running port forward to a sandbox. The CLI
// forwards a local port to the same port in the sandbox.
type DashboardForward struct {
	HostPort string `json:"hostPort"` // what to open, e.g. localhost:5173
	URL      string `json:"url"`
	Port     int    `json:"port"`
}

// dashboardStatus turns a poll result into what the dashboard shows at
// now; s is nil before the first poll result.
func dashboardStatus(s *gateway.Status, now time.Time) DashboardStatus {
	ds := DashboardStatus{Workspaces: []DashboardWorkspace{}}
	if s != nil {
		ds.Round = s.Round
	}
	switch {
	case s == nil:
		ds.Problem = connecting
		return ds
	case s.Err != nil:
		ds.Gateway.Name = s.Name
		ds.Problem, ds.Hint = edgeLines(*s, now)
		ds.Endpoint, ds.Detail = s.Endpoint, s.Err.Error()
		return ds
	}
	ds.Endpoint = s.Endpoint
	ds.Gateway = DashboardGateway{
		Name:        s.Name,
		Health:      cmp.Or(s.Info.Health, string(v1.ServiceStatusUnknown)),
		HealthState: healthState(s.Info.Health),
		Type:        s.Type,
		Source:      s.Source,
		Version:     s.Info.Version,
		AuthMode:    authLabel(s.AuthMode),
		SDKVersion:  strings.TrimPrefix(sdkVersion, "v"),
		Untested:    untestedVersion(s.Info.Version, sdkVersion),
	}
	ds.VersionHint = versionHint(s.Info.Version, sdkVersion)
	if s.ForwardErr != nil {
		ds.ForwardErr = s.ForwardErr.Error()
	}
	if s.ProviderErr != nil {
		ds.ProviderErr = s.ProviderErr.Error()
	}
	idx := map[string]int{}
	workspace := func(name string) *DashboardWorkspace {
		i, ok := idx[name]
		if !ok {
			i = len(ds.Workspaces)
			idx[name] = i
			ds.Workspaces = append(ds.Workspaces, DashboardWorkspace{Name: name})
		}
		return &ds.Workspaces[i]
	}
	for _, sb := range s.Info.Sandboxes { // sorted by workspace, then name
		ws := workspace(sb.Workspace)
		ws.Sandboxes = append(ws.Sandboxes, dashboardSandbox(sb))
	}
	for _, p := range s.Info.Providers { // sorted by workspace, then name
		ws := workspace(p.Workspace)
		ws.Providers = append(ws.Providers, dashboardProvider(p))
	}
	slices.SortFunc(ds.Workspaces, func(a, b DashboardWorkspace) int { return cmp.Compare(a.Name, b.Name) })
	return ds
}

func dashboardProvider(p gateway.Provider) DashboardProvider {
	d := DashboardProvider{
		Name:          p.Name,
		ProfileErr:    p.ProfileErr,
		CredentialErr: p.KeysErr,
		ExpiresAt:     rfc3339(p.ExpiresAt),
	}
	if p.KeysErr == "" {
		d.CredentialKeys = count(p.Keys, "key", "keys")
	}
	switch prof := p.Profile; {
	case prof != nil:
		d.Profile, d.Category = prof.Name, prof.Category
		d.Endpoints = count(prof.Endpoints, "endpoint", "endpoints")
		var more []string
		if prof.Binaries > 0 {
			more = append(more, count(prof.Binaries, "binary", "binaries"))
		}
		if prof.Inference {
			more = append(more, "inference")
		}
		d.Binaries = strings.Join(more, " · ")
		switch {
		case p.KeysErr != "":
		case prof.Required == 0:
			d.Credentials = "none required"
		default:
			d.Credentials = fmt.Sprintf("%d/%d required", prof.Present, prof.Required)
		}
	case p.ProfileErr != "":
		d.Profile = p.Type
	default:
		d.Profile = p.Type + " (unprofiled)"
	}
	return d
}

// count is n with the word for it: "1 key", "2 keys".
func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// shownExitCode returns the exit code of sb if its phase is one the code
// describes, else nil: a gateway (0.1.10) clears the code on a start, but
// a sandbox in an automatic restart may still carry that of its last run.
func shownExitCode(sb gateway.Sandbox) *int32 {
	switch v1.SandboxPhase(sb.Phase) {
	case v1.SandboxError, v1.SandboxCompleted, v1.SandboxStopped:
		return sb.ExitCode
	}
	return nil
}

// rfc3339 formats t for the dashboard, which shows it in local time; a zero
// t is empty.
func rfc3339(t time.Time) string {
	return formatTime(t, time.RFC3339)
}

// formatTime formats t in UTC with layout; a zero t is empty.
func formatTime(t time.Time, layout string) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(layout)
}

func dashboardSandbox(sb gateway.Sandbox) DashboardSandbox {
	d := DashboardSandbox{
		Name:          sb.Name,
		Workspace:     sb.Workspace,
		Phase:         sb.Phase,
		State:         string(sb.State),
		Reason:        sb.Reason,
		ExitCode:      shownExitCode(sb),
		CanStop:       sb.CanStop(),
		CanStart:      sb.CanStart(),
		Image:         sb.Image,
		Created:       rfc3339(sb.Created),
		PolicyVersion: sb.PolicyVersion,
		ProposalErr:   sb.ProposalErr,
		Providers:     sb.Providers,
	}
	for _, f := range sb.Forwards {
		hostPort, url := forwardTarget(f)
		d.Forwards = append(d.Forwards, DashboardForward{HostPort: hostPort, URL: url, Port: f.Port})
	}
	for _, p := range sb.Proposals {
		dp := DashboardProposal{
			ID:               p.ID,
			RuleName:         p.RuleName,
			Binary:           p.Binary,
			Created:          rfc3339(p.Created),
			Hits:             p.Hits,
			FirstSeen:        rfc3339(p.FirstSeen),
			LastSeen:         rfc3339(p.LastSeen),
			Confidence:       p.Confidence,
			Rationale:        p.Rationale,
			SecurityNotes:    p.SecurityNotes,
			ApplicationError: p.ApplicationError,
			ReviewLabel:      p.ReviewLabel,
			ReviewDetail:     p.ReviewDetail,
			ReviewToken:      p.ReviewToken,
		}
		for _, ep := range p.Endpoints {
			dp.Endpoints = append(dp.Endpoints, DashboardEndpoint(ep))
		}
		d.Proposals = append(d.Proposals, dp)
	}
	for _, p := range sb.Decided {
		d.Decided = append(d.Decided, DashboardDecided{
			ID:          p.ID,
			RuleName:    p.RuleName,
			Approved:    p.Approved,
			Destination: p.Destination,
			Binary:      p.Binary,
			DecidedAt:   formatTime(p.Decided, time.RFC3339Nano),
			Label:       p.Label,
			Note:        p.Note,
			Blocked:     p.ApplicationError != "",
			ReviewToken: p.ReviewToken,
		})
	}
	return d
}

// createdLabel formats a time in now's time zone: "Today, 09:12",
// "Yesterday, 18:40", "3 Nov, 09:12", or "3 Nov 2025, 09:12" if not in
// now's year.
func createdLabel(t, now time.Time) string {
	t = t.In(now.Location())
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	tomorrow, yesterday := today.AddDate(0, 0, 1), today.AddDate(0, 0, -1)
	switch {
	case !t.Before(today) && t.Before(tomorrow):
		return "Today, " + t.Format("15:04")
	case !t.Before(yesterday) && t.Before(today):
		return "Yesterday, " + t.Format("15:04")
	case t.Year() == y:
		return t.Format("2 Jan, 15:04")
	default:
		return t.Format("2 Jan 2006, 15:04")
	}
}

// Dashboard owns the dashboard window. Its exported methods are bound to
// the frontend.
type Dashboard struct {
	app  *application.App // set once the app exists
	dock *dock.DockService

	mu     sync.Mutex
	status DashboardStatus
	window *application.WebviewWindow // nil while closed
	// selection is the sandbox and tab to select once a new dashboard has
	// loaded; nil to select the first sandbox.
	selection *Selection
	// logs is the log stream of the Logs tab; its stop is nil without one.
	logs logStream

	// kick asks gateway.Poll for a round at once after an action.
	kick chan struct{}
	// rounds counts the rounds gateway.Poll has started.
	rounds atomic.Uint64
}

// newDashboard returns a dashboard showing "connecting"; set its app before
// the app runs.
func newDashboard() *Dashboard {
	return &Dashboard{dock: dock.New(), status: dashboardStatus(nil, time.Now()), kick: make(chan struct{}, 1)}
}

// Status returns what the dashboard shows now; the frontend calls it when
// it loads and then follows statusEvent.
func (d *Dashboard) Status() DashboardStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.status
}

// update stores s and passes it to an open dashboard.
func (d *Dashboard) update(s DashboardStatus) {
	d.mu.Lock()
	d.status = s
	d.mu.Unlock()
	d.app.Event.Emit(statusEvent, s)
}

// ApproveProposal approves the pending or rejected policy proposal id of
// the sandbox workspace/name with the review token the dashboard got with it. It
// returns why that failed, or "" on success.
func (d *Dashboard) ApproveProposal(workspace, name, id, reviewToken string) string {
	err := d.onShown(func() error { return gateway.Approve(context.Background(), workspace, name, id, reviewToken) })
	d.refresh()
	return actionError("Approve", err)
}

// RejectProposal rejects the policy proposal id of the sandbox
// workspace/name with a note to the agent, which may be empty. It returns
// why that failed, or "" on success.
func (d *Dashboard) RejectProposal(workspace, name, id, note string) string {
	err := d.onShown(func() error { return gateway.Reject(context.Background(), workspace, name, id, note) })
	d.refresh()
	return actionError("Reject", err)
}

// RevokeProposal revokes the approved policy proposal id of the sandbox
// workspace/name: the gateway rejects it and takes its rule out of the
// sandbox's policy. It returns why that failed, or "" on success.
func (d *Dashboard) RevokeProposal(workspace, name, id string) string {
	err := d.onShown(func() error { return gateway.Revoke(context.Background(), workspace, name, id) })
	d.refresh()
	return actionError("Revoke", err)
}

// DashboardPolicy is the effective policy of a sandbox, or why it could
// not be read.
type DashboardPolicy struct {
	Error  string `json:"error"`  // why reading it failed; then the rest is empty
	Global bool   `json:"global"` // the gateway's global policy applies
	// Version is the version of the policy shown: the sandbox's latest, or
	// the global one (0 if unknown).
	Version uint32 `json:"version"`
	// Pending says that the sandbox does not run Version yet.
	Pending bool `json:"pending"`
	// LastChange is when the sandbox loaded Version, in RFC 3339; empty if
	// unknown, pending or global.
	LastChange string `json:"lastChange"`
	// Cedar says that the policy is written in Cedar; then it has no paths
	// and no rules.
	Cedar     bool                  `json:"cedar"`
	ReadOnly  []string              `json:"readOnly"`
	ReadWrite []string              `json:"readWrite"`
	Rules     []DashboardPolicyRule `json:"rules"` // with endpoints, sorted by name
}

// DashboardPolicyRule is a network rule of a sandbox's policy.
type DashboardPolicyRule struct {
	Name string `json:"name"`
	// Origin is provider, proposal or initial; empty if unknown.
	Origin    string                  `json:"origin"`
	Provider  string                  `json:"provider"` // for origin provider, empty if unknown
	Endpoints []DashboardRuleEndpoint `json:"endpoints"`
	Binaries  []string                `json:"binaries"`
}

// DashboardRuleEndpoint is one endpoint of a network rule, one per port.
type DashboardRuleEndpoint struct {
	HostPort string `json:"hostPort"` // host:port, *:port, the host alone or *
	Layer    string `json:"layer"`    // e.g. "L4", "L7 REST · POST /v1/messages"
}

// SandboxPolicy reads the effective policy of the sandbox workspace/name
// as the last poll round shows the sandbox: the round gives the loaded
// version, the providers and the approved policy proposals.
func (d *Dashboard) SandboxPolicy(workspace, name string) DashboardPolicy {
	sb, ok := d.sandbox(workspace, name)
	if !ok {
		return DashboardPolicy{Error: "The sandbox is gone."}
	}
	of := gateway.PolicyOf{Workspace: workspace, Name: name, Version: sb.PolicyVersion, Providers: sb.Providers}
	if sb.ProposalErr == "" {
		of.Approved = []string{}
		for _, p := range sb.Decided {
			if p.Approved {
				of.Approved = append(of.Approved, p.RuleName)
			}
		}
	}
	var p gateway.Policy
	err := d.onShown(func() (err error) {
		p, err = gateway.ReadPolicy(context.Background(), of)
		return err
	})
	if err != nil {
		return DashboardPolicy{Error: fmt.Sprintf("Reading the policy failed: %s.", errorCause(err))}
	}
	return dashboardPolicy(p)
}

// sandbox returns the sandbox workspace/name of the status shown.
func (d *Dashboard) sandbox(workspace, name string) (DashboardSandbox, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, ws := range d.status.Workspaces {
		if ws.Name != workspace {
			continue
		}
		for _, sb := range ws.Sandboxes {
			if sb.Name == name {
				return sb, true
			}
		}
	}
	return DashboardSandbox{}, false
}

func dashboardPolicy(p gateway.Policy) DashboardPolicy {
	d := DashboardPolicy{
		Global:     p.Global,
		Version:    p.Version,
		Pending:    p.Pending,
		LastChange: rfc3339(p.LastChange),
		Cedar:      p.Cedar,
		ReadOnly:   p.ReadOnly,
		ReadWrite:  p.ReadWrite,
	}
	for _, r := range p.Rules {
		dr := DashboardPolicyRule{Name: r.Name, Origin: r.Origin, Provider: r.Provider, Binaries: r.Binaries}
		for _, ep := range r.Endpoints {
			dr.Endpoints = append(dr.Endpoints, DashboardRuleEndpoint(ep))
		}
		d.Rules = append(d.Rules, dr)
	}
	return d
}

// ActionResult is the outcome of an action whose effect only a later poll
// round shows: StopForward, StopSandbox, StartSandbox and RestartSandbox.
type ActionResult struct {
	// Error says why the action failed, or is empty on success.
	Error string `json:"error"`
	// Round is the last poll round started before the action returned:
	// only a status with a higher round shows its effect, e.g. whether the
	// forward still runs or the new phase of the sandbox. The round the
	// action asks for is one of them.
	Round uint64 `json:"round"`
}

// actionResult asks for a poll round at once and returns the outcome of
// the action that ended with err.
func (d *Dashboard) actionResult(action string, err error) ActionResult {
	return d.result(actionError(action, err))
}

// result asks for a poll round at once and returns the outcome of an
// action that failed with the text failure, or succeeded if it is empty.
func (d *Dashboard) result(failure string) ActionResult {
	// Read before the kick, so the round it starts counts above.
	round := d.rounds.Load()
	d.refresh()
	return ActionResult{Error: failure, Round: round}
}

// StopForward stops the running port forward of port to the sandbox
// workspace/name. The command line is never logged.
func (d *Dashboard) StopForward(workspace, name string, port int) ActionResult {
	return d.actionResult("Stop", d.onShown(func() error {
		return gateway.StopForward(context.Background(), workspace, name, port)
	}))
}

// StopSandbox stops the sandbox workspace/name, and then its port
// forwards. It does not wait for phase Stopped.
func (d *Dashboard) StopSandbox(workspace, name string) ActionResult {
	return d.actionResult("Stop", d.onShown(func() error { return gateway.StopSandbox(context.Background(), workspace, name) }))
}

// StartSandbox starts the sandbox workspace/name. It does not wait for
// phase Ready.
func (d *Dashboard) StartSandbox(workspace, name string) ActionResult {
	return d.actionResult("Start", d.onShown(func() error { return gateway.StartSandbox(context.Background(), workspace, name) }))
}

// RestartSandbox stops the sandbox workspace/name, waits until it has
// stopped and starts it, with a poll round once it stops. It returns when
// the start is accepted or a step failed, and runs on if the dashboard
// closes meanwhile; a new dashboard does not know of it. If shellight
// quits between the stop and the start, the sandbox stays Stopped. It
// does not wait for phase Ready.
func (d *Dashboard) RestartSandbox(workspace, name string) ActionResult {
	return d.result(restartError(d.onShown(func() error {
		return gateway.RestartSandbox(context.Background(), workspace, name, d.refresh)
	})))
}

// restartError is the text a failed restart shows in the dashboard, or ""
// if err is nil. Only a restart whose stop failed can be tried again as
// it is.
func restartError(err error) string {
	var ns *gateway.NotStartedError
	switch {
	case !errors.As(err, &ns):
		return actionError("Restart", err)
	case ns.Stopped:
		return fmt.Sprintf("Restart failed: the sandbox stopped, but the start failed: %s. Use Start.", errorCause(ns.Err))
	default:
		return fmt.Sprintf("Restart failed: %v.", ns.Err)
	}
}

// ShellProblem returns why "Open shell" is unavailable, e.g. Ghostty is
// not installed, or "" if it can open a shell. The dashboard asks when it
// loads and whenever it gets the focus, so it notices a new Ghostty.
func (d *Dashboard) ShellProblem() string {
	return terminal.GhosttyProblem(context.Background())
}

// OpenShell opens a new Ghostty window with a login shell in the sandbox
// workspace/name of the active gateway. It returns why that failed, or ""
// on success. The command line is never logged.
func (d *Dashboard) OpenShell(workspace, name string) string {
	err := d.onShown(func() error {
		command, err := gateway.ShellCommand(workspace, name)
		if err == nil {
			err = terminal.OpenGhostty(context.Background(), command)
		}
		return err
	})
	if err != nil {
		return fmt.Sprintf("Open shell failed: %v.", err)
	}
	return ""
}

// shownGateway returns the name of the gateway of the status shown. Before
// the first poll round, as when a click on a notification launches the app,
// it is the active gateway, which that round shows; empty if the CLI config
// cannot be read.
func (d *Dashboard) shownGateway() string {
	d.mu.Lock()
	name := d.status.Gateway.Name
	d.mu.Unlock()
	if name == "" {
		name = gateway.ActiveName()
	}
	return name
}

// onShown runs do, an action on a sandbox shown, if the active gateway is
// still the one of the status shown (name and endpoint, as in Poll); else
// it returns gateway.ErrSwitched: the action would go to another gateway,
// maybe to a sandbox of the same name there.
func (d *Dashboard) onShown(do func() error) error {
	d.mu.Lock()
	name, endpoint := d.status.Gateway.Name, d.status.Endpoint
	d.mu.Unlock()
	if err := gateway.CheckActive(name, endpoint); err != nil {
		return err
	}
	return do()
}

// refresh asks for a poll round at once, so the dashboard shows the result
// of an action, also of a failed one (the gateway may have refreshed the
// proposal), without waiting for the next round.
func (d *Dashboard) refresh() {
	select {
	case d.kick <- struct{}{}:
	default: // a round is asked for already
	}
}

// actionError is the text a failed action shows in the dashboard, or "" if
// err is nil.
func actionError(action string, err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("%s failed: %s. Try again.", action, errorCause(err))
}

// errorCause says why a gateway call failed with err. Like openshell
// term, it shows the gateway's message as is.
func errorCause(err error) string {
	var se *v1.StatusError
	switch {
	case v1.IsDeadlineExceeded(err):
		return "the gateway did not answer in time"
	case errors.As(err, &se):
		return fmt.Sprintf("gateway returned “%s”", se.Message)
	default:
		return err.Error()
	}
}

// Selection returns the sandbox and tab to select when the dashboard loads,
// or nil for the first sandbox; the frontend calls it once it follows
// selectEvent.
func (d *Dashboard) Selection() *Selection {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.selection
}

// openAt opens the dashboard with the sandbox of sel selected on its tab.
func (d *Dashboard) openAt(sel Selection) {
	d.mu.Lock()
	d.selection = &sel
	d.mu.Unlock()
	// An open dashboard follows the event; a new one asks for Selection.
	d.app.Event.Emit(selectEvent, sel)
	d.show()
}

// open opens the dashboard with its selection as it was, or with the first
// sandbox selected if it is new.
func (d *Dashboard) open() {
	d.mu.Lock()
	d.selection = nil
	d.mu.Unlock()
	d.show()
}

// show opens the dashboard, or brings it to front if it is open. The Dock
// icon shows while the dashboard is open. Closing the window destroys it,
// so a closed dashboard holds no web view.
func (d *Dashboard) show() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.window == nil {
		w := d.app.Window.NewWithOptions(application.WebviewWindowOptions{
			Title:     "shellight",
			Width:     900,
			Height:    600,
			MinWidth:  600,
			MinHeight: 400,
			URL:       "/",
			// No visible title bar: the sidebar runs up under the
			// traffic lights, its top drags the window.
			Mac: application.MacWindow{TitleBar: application.MacTitleBarHiddenInset},
		})
		w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
			d.mu.Lock()
			if d.window == w {
				d.window = nil
				d.stopLogs()
			}
			d.mu.Unlock()
			d.dock.HideAppIcon()
		})
		d.window = w
		d.dock.ShowAppIcon()
	}
	d.window.Show()
	d.window.Focus()
}
