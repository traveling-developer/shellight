package main

import (
	"context"
	"fmt"

	"github.com/traveling-developer/shellight/internal/gateway"
)

// DashboardLogs is what the log stream of the Logs tab has to tell.
type DashboardLogs struct {
	// Stream is the stream it belongs to, as given to FollowLogs; the
	// dashboard ignores those of a stream it has stopped.
	Stream string `json:"stream"`
	// Error says why the stream is interrupted; empty while it runs.
	Error string             `json:"error"`
	Lines []DashboardLogLine `json:"lines"` // new ones, oldest first
	// Cursor is what FollowLogs needs to go on after Lines; not set with
	// Error.
	Cursor string `json:"cursor"`
}

// DashboardLogLine is a log line of a sandbox, or a notice about the
// stream.
type DashboardLogLine struct {
	// Notice says that Message is about the stream; then the other fields
	// are empty.
	Notice  bool   `json:"notice"`
	Time    string `json:"time"`   // RFC 3339 with milliseconds, empty if unknown
	Source  string `json:"source"` // gateway or sandbox
	Level   string `json:"level"`  // INFO, WARN, ERROR, OCSF, …
	Target  string `json:"target"` // the module that logged it
	Message string `json:"message"`
	// Fields never hold a command line.
	Fields []DashboardLogField `json:"fields"`
}

// DashboardLogField is a structured field of a log line.
type DashboardLogField struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// logStream is the running log stream of the dashboard.
type logStream struct {
	id   string
	stop context.CancelFunc
}

// FollowLogs starts to send the log lines of the sandbox workspace/name as
// logsEvent, under the name stream: all the gateway has, or those after
// cursor unless that is empty. It ends the stream before, so at most one
// runs; StopLogs and closing the dashboard end it.
func (d *Dashboard) FollowLogs(workspace, name, stream, cursor string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.window == nil {
		return // closed before the call got here: nobody would stop it
	}
	d.stopLogs()
	ctx, cancel := context.WithCancel(context.Background())
	d.logs = logStream{id: stream, stop: cancel}
	go gateway.FollowLogs(ctx, d.status.Gateway.Name, d.status.Endpoint, workspace, name, cursor, func(b gateway.LogBatch) {
		if ctx.Err() == nil {
			d.app.Event.Emit(logsEvent, dashboardLogs(stream, b))
		}
	})
}

// StopLogs ends the log stream named stream, unless another one has
// replaced it.
func (d *Dashboard) StopLogs(stream string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.logs.id == stream {
		d.stopLogs()
	}
}

// stopLogs ends the log stream, if one runs; d.mu must be held.
func (d *Dashboard) stopLogs() {
	if d.logs.stop != nil {
		d.logs.stop()
	}
	d.logs = logStream{}
}

func dashboardLogs(stream string, b gateway.LogBatch) DashboardLogs {
	dl := DashboardLogs{Stream: stream, Cursor: b.Cursor}
	if b.Err != nil {
		dl.Error = fmt.Sprintf("Reading the logs failed: %s. Trying again.", errorCause(b.Err))
	}
	for _, l := range b.Lines {
		line := DashboardLogLine{
			Notice:  l.Notice,
			Time:    formatTime(l.Time, "2006-01-02T15:04:05.000Z07:00"),
			Source:  l.Source,
			Level:   l.Level,
			Target:  l.Target,
			Message: l.Message,
		}
		for _, f := range l.Fields {
			line.Fields = append(line.Fields, DashboardLogField(f))
		}
		dl.Lines = append(dl.Lines, line)
	}
	return dl
}
