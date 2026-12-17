package main

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/traveling-developer/shellight/internal/gateway"
)

func TestDashboardLogs(t *testing.T) {
	at := time.Date(2026, 12, 16, 15, 29, 36, 412_900_000, time.FixedZone("CET", 3600))
	got := dashboardLogs("s1", gateway.LogBatch{Cursor: "c7", Lines: []gateway.LogLine{
		{Time: at, Source: "sandbox", Level: "INFO", Target: "t", Message: "Flushed", Fields: []gateway.LogField{{Key: "proposals", Value: "2"}}},
		{Notice: true, Message: "gap"},
	}})
	want := DashboardLogs{Stream: "s1", Cursor: "c7", Lines: []DashboardLogLine{
		{Time: "2026-12-16T14:29:36.412Z", Source: "sandbox", Level: "INFO", Target: "t", Message: "Flushed", Fields: []DashboardLogField{{Key: "proposals", Value: "2"}}},
		{Notice: true, Message: "gap"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}

	got = dashboardLogs("s1", gateway.LogBatch{Err: errors.New("down")})
	if want := "Reading the logs failed: down. Trying again."; got.Error != want {
		t.Errorf("error = %q, want %q", got.Error, want)
	}
}

// Only the stream that runs can be stopped, so a late stop of the stream
// before does not end the one that replaced it.
func TestStopLogs(t *testing.T) {
	d := newDashboard()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d.logs = logStream{id: "new", stop: cancel}
	d.StopLogs("old")
	if ctx.Err() != nil {
		t.Error("stopping the old stream ended the new one")
	}
	d.StopLogs("new")
	if ctx.Err() == nil || d.logs.stop != nil {
		t.Error("the stream still runs")
	}
	d.StopLogs("new") // again: nothing to do

	// A closed dashboard starts no stream.
	d.FollowLogs("default", "web", "late", "")
	if d.logs.stop != nil {
		t.Error("a closed dashboard started a stream")
	}
}
