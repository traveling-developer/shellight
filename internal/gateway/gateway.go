// Package gateway polls the active gateway of the openshell CLI through
// the OpenShell Go SDK, and the CLI's port forwards through the CLI.
package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"
	sdkgw "github.com/ai-openshell/sdk-go/openshell/v1/gateway"
)

const (
	pollEvery    = 5 * time.Second
	pollBackoff  = 30 * time.Second // after quickRetries failed rounds
	quickRetries = 6                // failed rounds retried at pollEvery
	fetchTimeout = 5 * time.Second
)

// Status is the result of one poll round.
type Status struct {
	Name     string // active gateway; empty if the CLI config cannot be read
	Endpoint string // as in the CLI config, e.g. https://127.0.0.1:17690
	AuthMode string // as in the CLI config: mtls, plaintext, none, ...
	// Type is local or remote as the CLI registered the gateway; empty if
	// the CLI config does not say.
	Type   string
	Source string // where the CLI config has the gateway: user or system
	Info   Info
	Err    error // reading the config, connecting or fetching failed
	// Round is the number of the poll round, counted from 1 by Poll; 0
	// outside Poll. It is not part of Equal.
	Round uint64
	// ForwardErr is set if listing the port forwards failed; the gateway
	// status is still valid then.
	ForwardErr error
	// ProviderErr is set if reading the providers failed; the gateway
	// status is still valid then, but no workspace has providers.
	ProviderErr error
	// OtherForwards are running forwards to sandboxes the gateway does not
	// list, e.g. of another gateway: the CLI keeps the forwards of all
	// gateways together. Sorted by workspace, sandbox, then port.
	OtherForwards []Forward
	// LastSeen is when the last round succeeded; set only if Err is set,
	// zero if no round has succeeded since start.
	LastSeen time.Time
	// Retry is the wait until the next round; set only if Err is set.
	Retry time.Duration
}

// Info is what shellight shows about the gateway.
type Info struct {
	Version string
	// Health is the gateway's own health: Healthy, Degraded, Unhealthy or
	// Unknown.
	Health    string
	Drivers   []string   // compute drivers
	Sandboxes []Sandbox  // sorted by workspace, then name
	Providers []Provider // sorted by workspace, then name
}

// Sandbox is one sandbox of any workspace.
type Sandbox struct {
	Name      string
	Workspace string
	Phase     string // as the gateway sends it: Provisioning, Ready, Error, ...
	State     State
	// Reason says why the sandbox failed if State is StateError, or what
	// holds it up if State is StateBusy; it may be empty then. Always empty
	// otherwise.
	Reason string
	// ExitCode is the exit code of its main process; nil if the gateway
	// gives none.
	ExitCode *int32
	// MainProcessFailed says that the gateway gives a failed main process
	// as why it is not ready (condition Ready False for reason
	// MainProcessFailed).
	MainProcessFailed bool
	Image             string // of its template; empty if the gateway names none
	Created           time.Time
	PolicyVersion     uint32
	Forwards          []Forward        // running ones, sorted by port
	Proposals         []PolicyProposal // pending ones, newest first
	// Decided are the approved and the rejected policy proposals, the
	// latest decision first.
	Decided []DecidedProposal
	// ProposalErr is set if reading the policy proposals of this sandbox
	// failed; it then has neither Proposals nor Decided. It is the error's
	// text, so that two rounds with the same error compare equal.
	ProposalErr string
	// Providers are the names of the providers it uses, as the gateway
	// lists them.
	Providers []string
}

// Poll fetches from the active gateway of the openshell CLI every 5 s
// until ctx is done; after quickRetries failed rounds in a row it backs off
// to 30 s. A value on kick starts the next round at once, e.g. after an
// action changed what the gateway shows. Poll passes the first result and
// every change to update, so an open menu is not rebuilt for nothing, and
// also every round started by kick, so whoever kicked sees the round even
// if nothing changed: update compares with Equal what it does not need to
// redo for such a round. Poll counts the rounds it starts in rounds and sets
// Round of each: a round numbered above a value read from rounds started
// after that read.
func Poll(ctx context.Context, kick <-chan struct{}, rounds *atomic.Uint64, update func(Status)) {
	var last *Status
	var h history
	kicked := false
	for {
		round := rounds.Add(1)
		s := poll(ctx)
		s.Round = round
		wait := h.note(&s, time.Now())
		if last == nil || kicked || !s.Equal(*last) {
			update(s)
			last = &s
		}
		kicked = false
		select {
		case <-ctx.Done():
			return
		case <-kick:
			kicked = true
		case <-time.After(wait):
		}
	}
}

// history is what Poll remembers of the rounds before, for the active
// gateway only: a switch to another gateway starts it over.
type history struct {
	name, endpoint string    // of the active gateway
	lastSeen       time.Time // last round that succeeded, zero if none
	failures       int       // failed rounds in a row
}

// note records round s at now, sets s.LastSeen and s.Retry if s failed,
// and returns the wait until the next round.
func (h *history) note(s *Status, now time.Time) time.Duration {
	if s.Name != h.name || s.Endpoint != h.endpoint {
		*h = history{name: s.Name, endpoint: s.Endpoint}
	}
	if s.Err == nil {
		h.failures, h.lastSeen = 0, now
		return pollEvery
	}
	h.failures++
	s.LastSeen, s.Retry = h.lastSeen, retryAfter(h.failures)
	return s.Retry
}

// retryAfter is the wait after the given number of failed rounds in a row.
func retryAfter(failures int) time.Duration {
	if failures <= quickRetries {
		return pollEvery
	}
	return pollBackoff
}

// Equal reports whether s and o would show the same; Round is not part
// of it.
func (s Status) Equal(o Status) bool {
	return s.Name == o.Name && s.Endpoint == o.Endpoint && s.AuthMode == o.AuthMode &&
		s.Type == o.Type && s.Source == o.Source &&
		errText(s.Err) == errText(o.Err) && errText(s.ForwardErr) == errText(o.ForwardErr) &&
		errText(s.ProviderErr) == errText(o.ProviderErr) &&
		reflect.DeepEqual(s.Info, o.Info) && reflect.DeepEqual(s.OtherForwards, o.OtherForwards) &&
		s.LastSeen.Equal(o.LastSeen) && s.Retry == o.Retry
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// poll runs one round. It reads the CLI config and connects anew each time,
// so it follows a gateway switch and picks up new certificates.
func poll(ctx context.Context) Status {
	cfg, err := loadConfig()
	if err != nil {
		return Status{Err: err}
	}
	s := Status{Name: cfg.Name, Endpoint: cfg.Endpoint, AuthMode: string(cfg.AuthMode),
		Type: gatewayType(cfg.Dir), Source: string(cfg.Source)}
	sdk, err := connect(cfg)
	if err != nil {
		s.Err = err
		return s
	}
	defer sdk.Close()

	fctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	s.Info, s.Err = fetch(fctx, sdk)
	if s.Err != nil {
		return s
	}

	// Proposals and forwards only show under their sandbox, and
	// providers under their workspace, so skip them when the gateway is
	// unreachable. They run side by side, each within fetchTimeout, so a
	// slow gateway holds up a round by fetchTimeout once, not per call.
	// There are two exceptions. fetchProviders reads in two steps with a
	// fetchTimeout each. attachProposals gives the draft read of each
	// sandbox its own fetchTimeout and runs maxDraftReads of them at a
	// time, so with more sandboxes than that a slow gateway holds it up
	// by fetchTimeout per batch, up to draftsTimeout. It only writes the
	// proposals of each sandbox; the rest is attached after all are done.
	var (
		wg   sync.WaitGroup
		fwds []Forward
	)
	within := func(f func(context.Context)) {
		wg.Go(func() {
			cctx, cancel := context.WithTimeout(ctx, fetchTimeout)
			defer cancel()
			f(cctx)
		})
	}
	wg.Go(func() { attachProposals(ctx, sdk, s.Info.Sandboxes) })
	wg.Go(func() { s.Info.Providers, s.ProviderErr = fetchProviders(ctx, sdk, s.Name) })
	within(func(c context.Context) { fwds, s.ForwardErr = listForwards(c) })
	wg.Wait()

	if s.ForwardErr == nil {
		s.OtherForwards = attachForwards(s.Info.Sandboxes, fwds)
	}
	return s
}

// loadConfig reads the active gateway from the openshell CLI config.
func loadConfig() (*sdkgw.Config, error) {
	cfg, err := sdkgw.LoadConfig("")
	if err != nil {
		return nil, fmt.Errorf("gateway config: %w", err)
	}
	return cfg, nil
}

// ErrSwitched says that the active gateway is not the one shown: an action
// on a sandbox shown would go to another gateway, maybe to a sandbox of the
// same name there.
var ErrSwitched = errors.New("the active gateway has changed; wait until shellight shows it")

// CheckActive returns ErrSwitched if the active gateway in the CLI config is
// not name at endpoint, as a poll round showed it. An action that follows
// reads the config again, so a switch in between still slips through.
func CheckActive(name, endpoint string) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if cfg.Name != name || cfg.Endpoint != endpoint {
		return ErrSwitched
	}
	return nil
}

// ActiveName returns the name of the active gateway in the CLI config, or
// "" if the config cannot be read.
func ActiveName() string {
	cfg, err := loadConfig()
	if err != nil {
		return ""
	}
	return cfg.Name
}

// gatewayType reads from metadata.json in the gateway's config directory dir
// whether the gateway is local or remote; the SDK config leaves it out. It
// is empty if the file does not say or cannot be read.
func gatewayType(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "metadata.json"))
	if err != nil {
		return ""
	}
	var meta struct {
		IsRemote *bool `json:"is_remote"`
	}
	if err := json.Unmarshal(data, &meta); err != nil || meta.IsRemote == nil {
		return ""
	}
	if *meta.IsRemote {
		return "remote"
	}
	return "local"
}

// connect returns a client of the gateway in cfg; the connection opens on
// the first call. Close the client after use.
func connect(cfg *sdkgw.Config) (v1.ClientInterface, error) {
	conf, err := clientConfig(cfg)
	if err != nil {
		return nil, err
	}
	sdk, err := v1.NewClient(conf)
	if err != nil {
		return nil, fmt.Errorf("gateway %q: %w", cfg.Name, err)
	}
	return sdk, nil
}

// UnsupportedAuthModeError says that the active gateway uses an auth mode
// shellight does not support: only those of a local gateway are (ADR 0001).
type UnsupportedAuthModeError struct {
	Mode string // oidc, cloudflare_jwt
}

func (e *UnsupportedAuthModeError) Error() string {
	return fmt.Sprintf("shellight supports the auth modes mtls, plaintext and none, not %s", e.Mode)
}

// clientConfig maps the auth mode of cfg to an SDK client config. mtls
// uses the CLI's client bundle. plaintext and none connect without client
// credentials; the CLI registers them for http:// endpoints.
func clientConfig(cfg *sdkgw.Config) (v1.Config, error) {
	conf := v1.Config{Address: cfg.Endpoint}
	switch cfg.AuthMode {
	case sdkgw.AuthModeMTLS:
		// The CLI keeps the client mTLS bundle next to metadata.json; the
		// SDK does not load it for auth mode mtls.
		mtls := filepath.Join(cfg.Dir, "mtls")
		conf.TLS = &v1.TLSConfig{
			CAFile:   filepath.Join(mtls, "ca.crt"),
			CertFile: filepath.Join(mtls, "tls.crt"),
			KeyFile:  filepath.Join(mtls, "tls.key"),
		}
	case sdkgw.AuthModePlaintext, sdkgw.AuthModeNone:
	default:
		return v1.Config{}, &UnsupportedAuthModeError{Mode: string(cfg.AuthMode)}
	}
	return conf, nil
}

// fetch reads the gateway info and the sandboxes of all workspaces.
func fetch(ctx context.Context, sdk v1.ClientInterface) (Info, error) {
	gi, err := sdk.Health().GetGatewayInfo(ctx)
	if err != nil {
		return Info{}, fmt.Errorf("gateway info: %w", err)
	}
	sbs, err := sdk.Sandboxes().ListAll(ctx, "", v1.ListOptions{AllWorkspaces: true})
	if err != nil {
		return Info{}, fmt.Errorf("sandboxes: %w", err)
	}

	info := Info{Version: gi.Version, Health: string(gi.Status)}
	for _, d := range gi.ComputeDrivers {
		info.Drivers = append(info.Drivers, d.Name)
	}
	for _, s := range sbs {
		state, reason := stateOf(s.Status)
		image := ""
		if s.Spec.Template != nil {
			image = s.Spec.Template.Image
		}
		info.Sandboxes = append(info.Sandboxes, Sandbox{
			Name:              s.Name,
			Workspace:         s.Workspace,
			Phase:             string(s.Status.Phase),
			State:             state,
			Reason:            reason,
			ExitCode:          s.Status.ExitCode,
			MainProcessFailed: mainProcessFailed(s.Status.Conditions),
			Image:             image,
			Created:           s.CreatedAt,
			PolicyVersion:     s.Status.CurrentPolicyVersion,
			Providers:         s.Spec.Providers,
		})
	}
	slices.SortFunc(info.Sandboxes, func(a, b Sandbox) int {
		return cmp.Or(cmp.Compare(a.Workspace, b.Workspace), cmp.Compare(a.Name, b.Name))
	})
	return info, nil
}

// State sorts a sandbox into what picks the shape and colour of its
// status.
type State string

const (
	StateOK        State = "ok"        // Ready
	StateBusy      State = "busy"      // between phases
	StateError     State = "error"     // failed: phase Error or a rejected configuration
	StateStopped   State = "stopped"   // Stopped or Completed
	StateSuspended State = "suspended" // Suspended
)

// stateOf derives the state of a sandbox and its reason from its phase and
// conditions. Since 0.1.7 a gateway keeps a sandbox whose configuration it
// rejects in phase Provisioning (Starting after a start), with condition
// ConfigurationReady (older gateways: Ready) False for reason
// ConfigurationInvalid; like openshell term, shellight looks for both. A
// running sandbox keeps its last good configuration and stays Ready.
func stateOf(st v1.SandboxStatus) (State, string) {
	switch st.Phase {
	case v1.SandboxError:
		if c := firstNotTrue(st.Conditions); c != nil {
			return StateError, cmp.Or(oneLine(c.Message), c.Reason)
		}
		return StateError, ""
	case v1.SandboxReady:
		return StateOK, ""
	case v1.SandboxStopped, v1.SandboxCompleted:
		return StateStopped, ""
	case v1.SandboxSuspended:
		return StateSuspended, ""
	}
	// Provisioning, Starting, Stopping, Deleting, Suspending, Unknown
	for _, c := range st.Conditions {
		if (c.Type == "ConfigurationReady" || c.Type == "Ready") &&
			strings.EqualFold(c.Status, "False") && c.Reason == "ConfigurationInvalid" {
			return StateError, cmp.Or(oneLine(c.Message), c.Reason)
		}
	}
	if c := firstNotTrue(st.Conditions); c != nil {
		return StateBusy, oneLine(c.Message)
	}
	return StateBusy, ""
}

// firstNotTrue returns the first condition whose status is not "True", or
// nil. Like everywhere in this package, the status counts in any case.
func firstNotTrue(conds []v1.SandboxCondition) *v1.SandboxCondition {
	for i := range conds {
		if !strings.EqualFold(conds[i].Status, "True") {
			return &conds[i]
		}
	}
	return nil
}

// oneLine joins the words of a condition message with single spaces.
func oneLine(msg string) string {
	return strings.Join(strings.Fields(msg), " ")
}
