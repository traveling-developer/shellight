package gateway

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"
	sdkgw "github.com/ai-openshell/sdk-go/openshell/v1/gateway"
	"github.com/ai-openshell/sdk-go/openshell/v1/types"
)

func TestLogLine(t *testing.T) {
	at := time.Date(2026, 12, 16, 14, 29, 36, 0, time.UTC)
	log := func(l v1.LogLine) *v1.WatchLogEvent {
		l.Timestamp = at
		return &v1.WatchLogEvent{Kind: v1.WatchLogKindLog, Log: &l}
	}
	for _, tc := range []struct {
		name string
		in   *v1.WatchLogEvent
		want LogLine
		skip bool
	}{
		{name: "fields sorted, empty ones dropped",
			in: log(v1.LogLine{Source: "sandbox", Level: "INFO", Target: "openshell_sandbox", Message: "Flushed",
				Fields: map[string]string{"summaries": "1", "proposals": "2", "reason": ""}}),
			want: LogLine{Time: at, Source: "sandbox", Level: "INFO", Target: "openshell_sandbox", Message: "Flushed",
				Fields: []LogField{{"proposals", "2"}, {"summaries", "1"}}}},
		{name: "no source is the gateway",
			in:   log(v1.LogLine{Level: "INFO", Message: "m"}),
			want: LogLine{Time: at, Source: "gateway", Level: "INFO", Message: "m"}},
		{name: "command lines in fields",
			in: log(v1.LogLine{Source: "sandbox", Level: "INFO", Message: "Starting sandbox supervision",
				Fields: map[string]string{"command": `["sh", "-c", "TOKEN=x run"]`, "cmdline": "run --token x"}}),
			want: LogLine{Time: at, Source: "sandbox", Level: "INFO", Message: "Starting sandbox supervision"}},
		{name: "command line of a process event",
			in:   log(v1.LogLine{Source: "sandbox", Level: "OCSF", Message: "PROC:LAUNCH [INFO] python3(42) [cmd:python3 app.py [x] --token y]"}),
			want: LogLine{Time: at, Source: "sandbox", Level: "OCSF", Message: "PROC:LAUNCH [INFO] python3(42)"}},
		{name: "warning",
			in:   &v1.WatchLogEvent{Kind: v1.WatchLogKindWarning, Warning: "skipped 3 events"},
			want: LogLine{Notice: true, Message: "skipped 3 events"}},
		{name: "platform event", in: &v1.WatchLogEvent{Kind: v1.WatchLogKindEvent, Event: &v1.PlatformEvent{}}, skip: true},
		{name: "nil", skip: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := logLine(tc.in)
			if ok == tc.skip || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("logLine = %+v, %v, want %+v", got, ok, tc.want)
			}
		})
	}
}

// logStreams is a gateway whose nth WatchLogs call is answered by the nth
// script; a call after the last one hangs until its context is done.
type logStreams struct {
	scripts []logScript
	opts    []v1.WatchLogsOptions
}

// logScript sends events, then end if it is set, and then closes the
// stream unless it is to stay open. openErr fails the call itself.
type logScript struct {
	openErr error
	events  []*v1.WatchLogEvent
	end     error
	open    bool
}

type logWatch struct {
	ch chan v1.Event[*v1.WatchLogEvent]
}

func (w logWatch) ResultChan() <-chan v1.Event[*v1.WatchLogEvent] { return w.ch }
func (w logWatch) Stop()                                          {}

func (g *logStreams) WatchLogs(ctx context.Context, _, _ string, opts ...v1.WatchLogsOptions) (v1.WatchInterface[*v1.WatchLogEvent], error) {
	g.opts = append(g.opts, opts[0])
	if len(g.opts) > len(g.scripts) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	s := g.scripts[len(g.opts)-1]
	if s.openErr != nil {
		return nil, s.openErr
	}
	ch := make(chan v1.Event[*v1.WatchLogEvent], len(s.events)+1)
	for _, e := range s.events {
		ch <- v1.Event[*v1.WatchLogEvent]{Type: v1.EventAdded, Object: e}
	}
	if s.end != nil {
		ch <- v1.Event[*v1.WatchLogEvent]{Type: v1.EventError, Err: s.end}
	}
	if !s.open {
		close(ch)
	}
	return logWatch{ch}, nil
}

func TestFollowLogs(t *testing.T) {
	line := func(msg, cursor string) *v1.WatchLogEvent {
		return &v1.WatchLogEvent{Kind: v1.WatchLogKindLog, Log: &v1.LogLine{Message: msg}, Cursor: cursor}
	}
	outOfRange := &types.StatusError{Code: types.ErrorOutOfRange, Message: "gone"}
	internal := &types.StatusError{Code: types.ErrorInternal, Message: "boom"}
	for _, tc := range []struct {
		name    string
		cursor  string // given to followLogs
		scripts []logScript
		want    []string // per batch: its messages joined with ",", or "error: …"
		cursors []string // ResumeAfterCursor per call
	}{
		{name: "lines in one batch",
			scripts: []logScript{{events: []*v1.WatchLogEvent{line("a", "1"), line("b", "2")}, open: true}},
			want:    []string{"a,b"}, cursors: []string{""}},
		{name: "silent sandbox",
			scripts: []logScript{{open: true}},
			want:    []string{""}, cursors: []string{""}},
		{name: "closed stream resumes after its last line",
			scripts: []logScript{{events: []*v1.WatchLogEvent{line("a", "1")}}, {events: []*v1.WatchLogEvent{line("b", "2")}, open: true}},
			want:    []string{"a", "b"}, cursors: []string{"", "1"}},
		{name: "gap starts over with a notice",
			scripts: []logScript{
				{events: []*v1.WatchLogEvent{line("a", "1")}, end: outOfRange},
				{events: []*v1.WatchLogEvent{line("b", "1")}, open: true}},
			want: []string{"a", logGap, "b"}, cursors: []string{"", ""}},
		{name: "errors show and are retried",
			scripts: []logScript{{openErr: internal}, {events: []*v1.WatchLogEvent{line("a", "1")}, end: internal}, {open: true}},
			want:    []string{"error: boom", "a", "error: boom", ""}, cursors: []string{"", "", "1"}},
		{name: "goes on after the cursor of an earlier stream",
			cursor:  "1",
			scripts: []logScript{{events: []*v1.WatchLogEvent{line("b", "2")}, open: true}},
			want:    []string{"b"}, cursors: []string{"1"}},
		{name: "the gateway restarted since the earlier stream",
			cursor:  "7",
			scripts: []logScript{{end: outOfRange}, {events: []*v1.WatchLogEvent{line("a", "1")}, open: true}},
			want:    []string{logGap, "a"}, cursors: []string{"7", ""}},
		{name: "gateway that does not answer",
			want: []string{"error: the gateway did not answer in time"}, cursors: []string{""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				g := &logStreams{scripts: tc.scripts}
				ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
				defer cancel()
				var got []string
				followLogs(ctx, g, "default", "web", tc.cursor, func(b LogBatch) {
					// The cursor is that of the last line, none after a gap.
					if n := len(b.Lines); n > 0 && (b.Cursor == "") != b.Lines[n-1].Notice {
						t.Errorf("cursor %q after %+v", b.Cursor, b.Lines[n-1])
					}
					var se *v1.StatusError
					switch {
					case errors.As(b.Err, &se):
						got = append(got, "error: "+se.Message)
					case b.Err != nil:
						got = append(got, "error: "+b.Err.Error())
					default:
						var msgs []string
						for _, l := range b.Lines {
							msgs = append(msgs, l.Message)
						}
						got = append(got, strings.Join(msgs, ","))
					}
				})
				if !reflect.DeepEqual(got, tc.want) {
					t.Errorf("batches = %q, want %q", got, tc.want)
				}
				var cursors []string
				for _, o := range g.opts {
					cursors = append(cursors, o.ResumeAfterCursor)
					if !o.FollowLogs || o.FollowEvents || o.LogTailLines != logTail {
						t.Errorf("options = %+v", o)
					}
				}
				if !reflect.DeepEqual(cursors, tc.cursors) {
					t.Errorf("cursors = %q, want %q", cursors, tc.cursors)
				}
			})
		})
	}
}

// followLogs returns the cursor of the last line passed on, not of a line
// still collected when ctx is done: a stream after it sends that again.
func TestFollowLogsCursor(t *testing.T) {
	line := func(msg, cursor string) *v1.WatchLogEvent {
		return &v1.WatchLogEvent{Kind: v1.WatchLogKindLog, Log: &v1.LogLine{Message: msg}, Cursor: cursor}
	}
	for _, tc := range []struct {
		after time.Duration
		want  string
	}{
		{logFlush / 2, "1"},
		{2 * logFlush, "2"},
	} {
		synctest.Test(t, func(t *testing.T) {
			g := &logStreams{scripts: []logScript{{events: []*v1.WatchLogEvent{line("b", "2")}, open: true}}}
			ctx, cancel := context.WithTimeout(context.Background(), tc.after)
			defer cancel()
			if got := followLogs(ctx, g, "default", "web", "1", func(LogBatch) {}); got != tc.want {
				t.Errorf("after %v: cursor = %q, want %q", tc.after, got, tc.want)
			}
		})
	}
}

// watchClient restarts only for a new key of the same gateway.
func TestWatchClient(t *testing.T) {
	type check struct {
		name, key string
		err       error
	}
	failed := errors.New("config")
	for _, tc := range []struct {
		name    string
		checks  []check
		restart bool
	}{
		{name: "unchanged", checks: []check{{"gw", "a", nil}, {"gw", "a", nil}}},
		{name: "unreadable config", checks: []check{{"", "", failed}, {"gw", "a", nil}}},
		{name: "another gateway", checks: []check{{"other", "b", nil}}},
		{name: "new key", checks: []check{{"gw", "a", nil}, {"", "", failed}, {"gw", "b", nil}}, restart: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), time.Duration(len(tc.checks))*pollEvery+time.Second)
				defer cancel()
				n, restarted := 0, false
				active := func() (string, string, error) {
					c := tc.checks[n]
					n++
					return c.name, c.key, c.err
				}
				watchClient(ctx, "gw", "a", active, func() { restarted = true })
				if restarted != tc.restart || n != len(tc.checks) {
					t.Errorf("restarted = %v after %d checks, want %v after %d", restarted, n, tc.restart, len(tc.checks))
				}
			})
		})
	}
}

// The key changes with the endpoint and with each mTLS file; a missing
// file is an error.
func TestClientKey(t *testing.T) {
	dir := t.TempDir()
	mtls := filepath.Join(dir, "mtls")
	if err := os.Mkdir(mtls, 0o700); err != nil {
		t.Fatal(err)
	}
	files := []string{"ca.crt", "tls.crt", "tls.key"}
	write := func(file, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(mtls, file), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	key := func(endpoint string) string {
		t.Helper()
		k, err := clientKey(&sdkgw.Config{Name: "gw", Endpoint: endpoint, AuthMode: sdkgw.AuthModeMTLS, Dir: dir})
		if err != nil {
			t.Fatal(err)
		}
		return k
	}

	if _, err := clientKey(&sdkgw.Config{Name: "gw", Endpoint: "https://127.0.0.1:1", AuthMode: sdkgw.AuthModeMTLS, Dir: dir}); err == nil {
		t.Error("no error without mTLS files")
	}
	for _, f := range files {
		write(f, "old")
	}
	seen := map[string]bool{key("https://127.0.0.1:1"): true}
	if key("https://127.0.0.1:1") != key("https://127.0.0.1:1") {
		t.Error("key differs for the same config")
	}
	if k := key("https://127.0.0.1:2"); seen[k] {
		t.Error("same key for another endpoint")
	}
	for _, f := range files {
		write(f, "new")
		k := key("https://127.0.0.1:1")
		if seen[k] {
			t.Errorf("same key after a new %s", f)
		}
		seen[k] = true
	}

	k, err := clientKey(&sdkgw.Config{Name: "gw", Endpoint: "http://127.0.0.1:1", AuthMode: sdkgw.AuthModePlaintext, Dir: dir})
	if err != nil || k != "http://127.0.0.1:1" {
		t.Errorf("plaintext: key %q, %v", k, err)
	}
}

// A config that cannot be read is tried again, as the dashboard says.
func TestFollowLogsRetriesConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*logRetry+time.Second)
		defer cancel()
		n := 0
		FollowLogs(ctx, "gw", "http://127.0.0.1:1", "default", "web", "", func(b LogBatch) {
			if b.Err == nil {
				t.Errorf("batch = %+v, want an error", b)
			}
			n++
		})
		if n != 3 {
			t.Errorf("%d tries, want 3", n)
		}
	})
}

// Another gateway active than the one shown is not followed: its sandbox of
// the same name is another one, and the cursor is not its own.
func TestFollowLogsSwitched(t *testing.T) {
	writeConfig(t, `{"gateway_endpoint":"http://127.0.0.1:1"}`)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), logRetry/2)
		defer cancel()
		FollowLogs(ctx, "other", "http://127.0.0.1:1", "default", "web", "", func(b LogBatch) {
			if !errors.Is(b.Err, ErrSwitched) {
				t.Errorf("batch = %+v, want ErrSwitched", b)
			}
		})
	})
}

// TestLiveLogs follows the logs of sandbox proptest on the mTLS test
// gateway (scripts/test-gateway.sh propose), which start with two denied
// connections.
func TestLiveLogs(t *testing.T) {
	s := livePoll(t, "test-gateway", "shellight-test", "mtls")
	for _, sb := range s.Info.Sandboxes {
		if sb.Name != "proptest" {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		n, denied, cursor := 0, 0, ""
		FollowLogs(ctx, s.Name, s.Endpoint, sb.Workspace, sb.Name, "", func(b LogBatch) {
			if b.Err != nil {
				t.Error(b.Err)
			}
			cursor = b.Cursor
			for _, l := range b.Lines {
				n++
				if l.Level == "OCSF" && strings.Contains(l.Message, "] DENIED") {
					denied++
					t.Logf("%s %s", l.Time.Format(time.RFC3339), l.Message)
				}
				for _, f := range l.Fields {
					if commandFields[f.Key] {
						t.Errorf("field %s is shown", f.Key)
					}
				}
			}
		})
		t.Logf("%d lines", n)
		if n == 0 || denied == 0 {
			t.Errorf("%d lines, %d denied; want some of each", n, denied)
		}

		// Going on after the last line repeats none and is no gap; a few new
		// ones may have come in.
		ctx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		again, notices, answered := 0, 0, false
		FollowLogs(ctx, s.Name, s.Endpoint, sb.Workspace, sb.Name, cursor, func(b LogBatch) {
			if b.Err != nil {
				t.Error(b.Err)
			}
			answered = true
			for _, l := range b.Lines {
				again++
				if l.Notice {
					notices++
				}
			}
		})
		t.Logf("%d lines after the cursor", again)
		if !answered || again >= n || notices > 0 {
			t.Errorf("after the cursor: answered %v, %d of %d lines, %d notices", answered, again, n, notices)
		}
		return
	}
	t.Skip("no sandbox proptest; run scripts/test-gateway.sh propose")
}
