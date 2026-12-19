package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	v1 "github.com/ai-openshell/sdk-go/openshell/v1"
	sdkgw "github.com/ai-openshell/sdk-go/openshell/v1/gateway"
)

const (
	// logTail is how many buffered log lines a stream starts with: all the
	// gateway keeps per sandbox.
	logTail = 2000
	// logFlush is how long lines are collected into one LogBatch.
	logFlush = 100 * time.Millisecond
	// logQuiet is how long an opened stream may stay silent until an empty
	// LogBatch says that there are no lines yet.
	logQuiet = 500 * time.Millisecond
	// logRetry is the wait before a stream that ended is opened again.
	logRetry = 2 * time.Second
)

// logGap is the notice shown where the stream could not resume without a
// gap, e.g. after a gateway restart.
const logGap = "Some log lines may be missing here."

// LogLine is a log line of a sandbox, or a notice about the stream.
type LogLine struct {
	// Notice says that Message is about the stream, e.g. lines that may be
	// missing; then the other fields are empty.
	Notice  bool
	Time    time.Time
	Source  string // gateway or sandbox
	Level   string // INFO, WARN, ERROR, OCSF, …
	Target  string // the module that logged it; "ocsf" for OCSF lines
	Message string
	// Fields are the structured fields with a value, sorted by key. They
	// never hold a command line.
	Fields []LogField
}

// LogField is a structured field of a log line.
type LogField struct {
	Key, Value string
}

// LogBatch is what a log stream has to tell since the batch before: new
// lines, oldest first, or why it is interrupted. A batch without Err says
// that the stream was opened. It may still be down: the SDK reconnects to an
// unavailable gateway without a word; that the gateway is down shows in the
// poll rounds.
type LogBatch struct {
	Lines []LogLine
	// Cursor is where a later FollowLogs goes on after Lines; empty if
	// there is no such place. Not set with Err.
	Cursor string
	Err    error
}

// FollowLogs passes the buffered and then the new log lines of the sandbox
// workspace/name on the active gateway to emit until ctx is done; with the
// cursor of an earlier LogBatch only the lines after that. A stream that
// fails or ends is opened again after its last line; if the gateway cannot
// do that, a notice marks the gap. When the endpoint or the mTLS files of
// the gateway change, it goes on with a new client: the SDK would retry
// the old ones forever without a word. It does not follow a switch to
// another gateway; the dashboard ends the stream then. Until it does, it
// connects only while the active gateway is gw at endpoint, as a poll round
// showed it; else it passes ErrSwitched and tries again, so the lines and
// cursor of another gateway's sandbox of the same name never show.
//
// Unlike openshell term it does not read the history with GetSandboxLogs
// first: the stream sends the buffered lines itself, so none is lost or
// doubled between the two. openshell term does not notice a changed
// endpoint or mTLS files at all.
func FollowLogs(ctx context.Context, gw, endpoint, workspace, name, cursor string, emit func(LogBatch)) {
	for {
		sdk, key, err := connectShown(gw, endpoint)
		if err != nil {
			// E.g. read while the CLI was writing the config.
			emit(LogBatch{Err: err})
			select {
			case <-ctx.Done():
				return
			case <-time.After(logRetry):
			}
			continue
		}
		sctx, cancel := context.WithCancel(ctx)
		go watchClient(sctx, gw, key, activeKey, cancel)
		cursor = followLogs(sctx, sdk.SandboxLogsWatch(), workspace, name, cursor, emit)
		cancel()
		sdk.Close()
		if ctx.Err() != nil {
			return
		}
	}
}

// connectShown returns a client of the active gateway, as connect does,
// and its clientKey; ErrSwitched if that is not gw at endpoint.
func connectShown(gw, endpoint string) (sdk v1.ClientInterface, key string, err error) {
	cfg, err := loadConfig()
	if err != nil {
		return nil, "", err
	}
	if cfg.Name != gw || cfg.Endpoint != endpoint {
		return nil, "", ErrSwitched
	}
	// The key first: if the files change before connect reads them, the
	// next check restarts once for nothing, but misses no change.
	if key, err = clientKey(cfg); err != nil {
		return nil, "", err
	}
	sdk, err = connect(cfg)
	return sdk, key, err
}

// activeKey returns the name of the active gateway and its clientKey.
func activeKey() (name, key string, err error) {
	cfg, err := loadConfig()
	if err != nil {
		return "", "", err
	}
	key, err = clientKey(cfg)
	return cfg.Name, key, err
}

// clientKey returns what a client of the gateway in cfg is set up from:
// its endpoint and a hash of its mTLS files, if it uses them.
func clientKey(cfg *sdkgw.Config) (string, error) {
	conf, err := clientConfig(cfg)
	if err != nil {
		return "", err
	}
	if conf.TLS == nil {
		return conf.Address, nil
	}
	h := sha256.New()
	for _, f := range []string{conf.TLS.CAFile, conf.TLS.CertFile, conf.TLS.KeyFile} {
		data, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		h.Write(data)
	}
	return conf.Address + " " + hex.EncodeToString(h.Sum(nil)), nil
}

// watchClient calls restart and returns once active gives key another
// value for the gateway gw, checking every pollEvery until ctx is done. A
// check that fails or finds another gateway active changes nothing.
func watchClient(ctx context.Context, gw, key string, active func() (string, string, error), restart func()) {
	t := time.NewTicker(pollEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if n, k, err := active(); err == nil && n == gw && k != key {
			restart()
			return
		}
	}
}

// followLogs follows the logs with logs until ctx is done, as FollowLogs
// does, and returns the cursor of the last line it passed to emit.
func followLogs(ctx context.Context, logs v1.SandboxLogsWatchInterface, workspace, name, cursor string, emit func(LogBatch)) string {
	for {
		var err error
		cursor, err = streamLogs(ctx, logs, workspace, name, cursor, emit)
		switch {
		case ctx.Err() != nil:
			return cursor
		case v1.IsOutOfRange(err) && cursor != "":
			// The gateway restarted or has dropped the lines after cursor.
			// Every line it still has is newer than cursor, so starting
			// over doubles none.
			cursor = ""
			emit(LogBatch{Lines: []LogLine{{Notice: true, Message: logGap}}})
			continue
		case err != nil:
			emit(LogBatch{Err: err})
		}
		select {
		case <-ctx.Done():
			return cursor
		case <-time.After(logRetry):
		}
	}
}

// streamLogs runs one stream, after cursor unless that is empty, and
// returns the cursor of the last line passed to emit and the error that
// ended it, nil if the gateway closed it. Lines not yet passed on when ctx
// is done are dropped: a stream after the returned cursor sends them again.
func streamLogs(ctx context.Context, logs v1.SandboxLogsWatchInterface, workspace, name, cursor string, emit func(LogBatch)) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Opening the stream looks up the sandbox first; only that has a
	// timeout, the stream itself has none.
	opening := time.AfterFunc(fetchTimeout, cancel)
	w, err := logs.WatchLogs(ctx, workspace, name, v1.WatchLogsOptions{
		FollowLogs: true, LogTailLines: logTail, ResumeAfterCursor: cursor,
	})
	if !opening.Stop() {
		if err == nil {
			w.Stop()
		}
		return cursor, errors.New("the gateway did not answer in time")
	}
	if err != nil {
		return cursor, err
	}
	defer w.Stop()

	var lines []LogLine
	// Of the last line passed to emit. Every log event carries a cursor,
	// only warnings have none, so a restart after sent doubles no line.
	sent := cursor
	flush := time.NewTimer(logQuiet)
	defer flush.Stop()
	for {
		select {
		case <-ctx.Done():
			return sent, ctx.Err()
		case <-flush.C:
			emit(LogBatch{Lines: lines, Cursor: cursor})
			lines, sent = nil, cursor
		case ev, ok := <-w.ResultChan():
			if !ok || ev.Err != nil {
				if len(lines) > 0 {
					emit(LogBatch{Lines: lines, Cursor: cursor})
				}
				return cursor, ev.Err
			}
			l, ok := logLine(ev.Object)
			if !ok {
				continue
			}
			if c := ev.Object.Cursor; c > cursor {
				cursor = c
			}
			if len(lines) == 0 {
				flush.Reset(logFlush)
			}
			lines = append(lines, l)
		}
	}
}

// logLine returns what the dashboard shows of e; false for a platform
// event, which the stream does not ask for.
func logLine(e *v1.WatchLogEvent) (LogLine, bool) {
	switch {
	case e == nil:
		return LogLine{}, false
	case e.Kind == v1.WatchLogKindWarning:
		return LogLine{Notice: true, Message: e.Warning}, true
	case e.Kind != v1.WatchLogKindLog || e.Log == nil:
		return LogLine{}, false
	}
	l := LogLine{Time: e.Log.Timestamp, Source: e.Log.Source, Level: e.Log.Level, Target: e.Log.Target, Message: withoutCommand(*e.Log)}
	if l.Source == "" { // as the gateway's own source filter reads it
		l.Source = "gateway"
	}
	for _, k := range slices.Sorted(maps.Keys(e.Log.Fields)) {
		if v := e.Log.Fields[k]; v != "" && !commandFields[k] {
			l.Fields = append(l.Fields, LogField{Key: k, Value: v})
		}
	}
	return l, true
}

// commandFields are the fields that hold a command line, which may carry
// a token: they never leave this package. The supervisor logs the
// sandbox's main process as "command"; openshell term knows "cmdline".
var commandFields = map[string]bool{"cmdline": true, "command": true}

// withoutCommand returns the message of l without the command line that
// the OCSF shorthand of a process event may end in: "PROC:LAUNCH [INFO]
// python3(42) [cmd:python3 app.py]".
func withoutCommand(l v1.LogLine) string {
	if l.Level == "OCSF" && strings.HasPrefix(l.Message, "PROC:") {
		msg, _, _ := strings.Cut(l.Message, " [cmd:")
		return msg
	}
	return l.Message
}
