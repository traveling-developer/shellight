// Command appicon writes shellight's app icon as a 1024x1024 PNG to the path
// given as its argument. scripts/build-darwin.sh turns it into icon.icns.
package main

import (
	"fmt"
	"os"

	"github.com/traveling-developer/shellight/internal/trayicon"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: appicon <out.png>")
		os.Exit(2)
	}
	if err := os.WriteFile(os.Args[1], trayicon.AppIcon(1024), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
