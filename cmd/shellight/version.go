package main

import (
	"fmt"
	"runtime/debug"
	"strconv"
	"strings"
)

// sdkModule is the OpenShell Go SDK; core releases move in lockstep with it.
const sdkModule = "github.com/ai-openshell/sdk-go"

// sdkVersion is the version of the OpenShell SDK shellight is built with,
// from the build info ("v0.1.9"); empty if it is unknown.
var sdkVersion = readSDKVersion()

func readSDKVersion() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, dep := range bi.Deps {
		if dep.Path == sdkModule {
			return depVersion(dep)
		}
	}
	return ""
}

// depVersion is the version of dep that was built: that of its replace
// directive if it names one, e.g. while testing an OpenShell upgrade. A
// replacement by a local directory has no version; then it is dep's own.
func depVersion(dep *debug.Module) string {
	if dep.Replace != nil && dep.Replace.Version != "" {
		return dep.Replace.Version
	}
	return dep.Version
}

// majorMinor parses the major and minor number of a version such as
// "0.1.9", "v0.1.9" or "0.2.0-dev.3+g1a2b"; ok is false if it cannot.
func majorMinor(v string) (major, minor int, ok bool) {
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) < 2 {
		return 0, 0, false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || major < 0 || minor < 0 {
		return 0, 0, false
	}
	return major, minor, true
}

// untestedVersion reports whether the gateway version gw differs from the
// SDK version sdk in major or minor. Patch is ignored, and so is a version
// that cannot be parsed.
func untestedVersion(gw, sdk string) bool {
	gMajor, gMinor, ok1 := majorMinor(gw)
	sMajor, sMinor, ok2 := majorMinor(sdk)
	return ok1 && ok2 && (gMajor != sMajor || gMinor != sMinor)
}

// versionHint is the dashboard's banner about an untested gateway version
// gw, for shellight built with SDK version sdk; empty if there is none.
func versionHint(gw, sdk string) string {
	if !untestedVersion(gw, sdk) {
		return ""
	}
	return fmt.Sprintf("Untested gateway version %s – shellight is built for OpenShell %s.",
		strings.TrimPrefix(gw, "v"), releaseName(sdk))
}

// releaseName is the OpenShell release of SDK version sdk without "v", or
// only its major.minor for a pre-release or pseudo-version such as
// "v0.1.10-0.20261101120000-abcdef123456": such a release does not exist.
func releaseName(sdk string) string {
	v := strings.TrimPrefix(sdk, "v")
	if !strings.ContainsAny(v, "-+") {
		return v
	}
	if major, minor, ok := majorMinor(v); ok {
		return fmt.Sprintf("%d.%d", major, minor)
	}
	return v
}

// cliNotice is the notification about the openshell CLI at start: its
// version cli, or err if reading it failed, differs from the SDK version
// sdk shellight is built with, patch included, as CLI and SDK are released
// in lockstep. ok is false if they match or sdk is unknown.
func cliNotice(cli string, err error, sdk string) (n notification, ok bool) {
	want := strings.TrimPrefix(sdk, "v")
	if want == "" || want == "(devel)" {
		return notification{}, false
	}
	hint := fmt.Sprintf("shellight expects openshell CLI %s; other versions can cause errors. Please install %s.", want, want)
	switch {
	case err != nil:
		return notification{ID: "cli-version", Title: "openshell CLI version unknown",
			Body: err.Error() + ". " + hint}, true
	case cli != want:
		return notification{ID: "cli-version", Title: fmt.Sprintf("openshell CLI %s instead of %s", cli, want),
			Body: hint}, true
	}
	return notification{}, false
}
