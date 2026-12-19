// Command shellight is the shellight menu bar app for OpenShell.
package main

import (
	"context"
	"log"
	"log/slog"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/traveling-developer/shellight/frontend"
	"github.com/traveling-developer/shellight/internal/gateway"
	"github.com/traveling-developer/shellight/internal/trayicon"
)

// buildID is set at link time (scripts/build-darwin.sh) to tell builds apart.
var buildID = "dev"

// version is the release version, set at link time for a release; "dev"
// otherwise.
var version = "dev"

// whiteGlyph is the menu bar glyph colour.
var whiteGlyph = trayicon.RGB{R: 0xff, G: 0xff, B: 0xff}

func main() {
	// The dashboard is bound as a service, so it exists before the app.
	dash := newDashboard()
	app := application.New(application.Options{
		Name:        "shellight",
		Description: "Menu bar app for OpenShell",
		Services:    []application.Service{application.NewService(dash)},
		// Wails logs every bound call with its arguments at debug level,
		// among them the review token and the reject note. Never let that
		// depend on the build tags or a log level.
		Logger: slog.New(slog.DiscardHandler),
		Assets: application.AssetOptions{Handler: application.AssetFileServerFS(frontend.Dist())},
		Mac: application.MacOptions{
			// Menu bar app: no Dock icon (only while the dashboard is
			// open), keep running without windows.
			ActivationPolicy: application.ActivationPolicyAccessory,
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	})
	dash.app = app

	menu := app.NewMenu()
	// No window is attached, so a click on the icon opens the menu.
	tray := app.SystemTray.New()
	tray.SetTooltip("shellight")

	// render rebuilds the menu and the status dot; s is nil before the first
	// poll result. last is what it rendered, to rebuild the menu when the
	// system appearance changes.
	var last *gateway.Status
	render := func(s *gateway.Status) {
		last = s
		menu.Clear()
		dotColour := unknownDot
		if s == nil {
			menu.Add(connecting).SetEnabled(false)
		} else {
			addStatus(menu, *s, time.Now(), app.Env.IsDarkMode(), func(workspace, name string) {
				dash.openAt(Selection{Workspace: workspace, Name: name, Tab: tabOverview})
			})
			dotColour = dot(*s)
		}
		menu.AddSeparator()
		menu.Add("Open dashboard…").OnClick(func(*application.Context) {
			dash.open()
		})
		menu.Add(versionLine(version, buildID)).SetEnabled(false)
		menu.Add("Quit shellight").SetAccelerator("CmdOrCtrl+Q").OnClick(func(*application.Context) {
			app.Quit()
		})
		menu.Update()

		// The icon is not a template image (the dot keeps its colour). The
		// glyph is always white until a setting can switch it to black.
		tray.SetIcon(trayicon.Badged(whiteGlyph, dotColour))
	}
	render(nil)
	tray.SetMenu(menu)

	ctx, cancel := context.WithCancel(context.Background())
	app.OnShutdown(cancel)
	// Menu updates only take effect once the app runs.
	var proposals proposalTracker
	var sandboxes sandboxTracker
	var notes notifier
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		// Checked once at start only: a warning, nothing is blocked.
		go func() {
			cli, err := gateway.CLIVersion(ctx)
			if n, ok := cliNotice(cli, err, sdkVersion); ok {
				notes.send([]notification{n})
			}
		}()
		go gateway.Poll(ctx, dash.kick, &dash.rounds, func(s gateway.Status) {
			var ns []notification
			for _, e := range sandboxes.update(s) {
				ns = append(ns, e.notification())
			}
			for _, n := range proposals.update(s) {
				ns = append(ns, n.notification())
			}
			if len(ns) > 0 {
				go notes.send(ns)
			}
			dash.update(dashboardStatus(&s, time.Now()))
			application.InvokeSync(func() {
				if menuStale(last, s) {
					render(&s)
				}
			})
		})
	})

	app.Event.OnApplicationEvent(events.Common.ThemeChanged, func(*application.ApplicationEvent) {
		application.InvokeSync(func() { render(last) })
	})

	notes.start(dash.shownGateway, func(sel Selection, ok bool) {
		if ok {
			dash.openAt(sel)
		} else {
			dash.open()
		}
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
