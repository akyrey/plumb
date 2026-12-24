package main

import (
	"log/slog"
	"os/exec"
	"runtime"
)

// openBrowser opens url in the default browser, if there is a way to.
func openBrowser(url string) {
	args := browserCommand(runtime.GOOS, url)
	if len(args) == 0 {
		return
	}
	if err := exec.Command(args[0], args[1:]...).Start(); err != nil {
		slog.Warn("could not open browser", "err", err)
	}
}

// browserCommand is the command that opens url on goos, nil when unknown.
func browserCommand(goos, url string) []string {
	switch goos {
	case "darwin":
		return []string{"open", url}
	case "linux":
		return []string{"xdg-open", url}
	case "windows":
		// Not `cmd /c start`, which would cut the URL at the first &.
		return []string{"rundll32", "url.dll,FileProtocolHandler", url}
	default:
		return nil
	}
}
