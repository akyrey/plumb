package main

import "encoding/json"

// Window events the UI listens for (web/src/lib/shortcuts.ts). The desktop
// menu owns Cmd+N, Cmd+W and Cmd+Shift+O, so it relays them to the page
// this way.
const (
	newQueryEvent         = "plumb:new-query"
	closeStepEvent        = "plumb:close-step"
	teamConfigSourceEvent = "plumb:team-config-source"
)

// dispatchJS is the script that fires event on the page's window.
func dispatchJS(event string) string {
	name, _ := json.Marshal(event)
	return "window.dispatchEvent(new Event(" + string(name) + "));"
}
