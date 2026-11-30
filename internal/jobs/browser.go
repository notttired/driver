package jobs

import "os/exec"

// DefaultBrowser is what DRIVER_BROWSER falls back to. Any Chromium-family
// browser that ships Chrome's AppleScript dictionary works in its place
// (Brave Browser, Microsoft Edge, Chromium, Vivaldi); Safari's dictionary
// differs and is not supported.
const DefaultBrowser = "Google Chrome"

// BrowserRunning reports whether a process with exactly that name exists.
// Asking a browser that is not running would launch it, so callers check
// this first.
func BrowserRunning(name string) bool {
	return exec.Command("pgrep", "-x", name).Run() == nil
}
