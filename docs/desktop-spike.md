# Desktop app spike (Wails v3)

Branch `spike/wails-desktop`. Goal: run plumb as a native window with no
terminal, no open port and no background process, keeping shareable links
through a `plumb://` scheme. No tray icon.

## How it works

- `make desktop` builds `bin/plumb.app` (tags `embedui desktop`, CGO, ad-hoc
  signed). Its `Info.plist` (`packaging/macos/`) registers `plumb://`.
- Launched with no arguments (Finder, Dock) or with a `plumb://` argument
  (Windows/Linux), the binary opens the window (`cmd/plumb/desktop.go`).
  `plumb desktop [--demo] [--config DIR] [--db FILE]` does the same from a
  terminal. The CLI commands are unchanged.
- The same `httpapi` handler that `plumb serve` uses is handed to the Wails
  asset server, so the webview's requests (`wails://localhost/...`) reach it
  in-process. The token and localhost checks keep working.
- `httpapi.Deps` gained `OpenURL` (enables `POST /api/open-external`, https
  only, and the `plumb-shell` meta tag) and `ExtraHead` (loads
  `/wails/runtime.js`). The browser build leaves both empty.
- Team config: `--config`, then `$PLUMB_CONFIG`, then the folder remembered in
  `~/.config/plumb/desktop.json`, else a native folder picker. Only a picked
  folder is remembered. File ▸ Change Team Config Folder… (⇧⌘O) switches it.
- Links: `plumb://open#<trail>`. Copy link produces them in the desktop app.
  On a cold start the window opens on that Trail; while running the link
  arrives through single-instance / `ApplicationLaunchedWithUrl` and is
  applied with `location.hash = …` (the UI follows popstate).
- Closing the last window quits. Logs: `~/Library/Logs/plumb.log`.

## Verified (macOS 27.2, arm64)

| Check | Result |
|---|---|
| Live Tail SSE through the webview | Streams: one batch per second as produced (not buffered) |
| API token + Host check at `wails://localhost` | `/api/bootstrap` 200 |
| `plumb://` cold start | Window opens on the link's Trail |
| `plumb://` while running | Reaches the open window in ~7 ms, no second process |
| Browser build (`go test ./...`, web tests) | Unchanged, all green |

Re-run with `PLUMB_DESKTOP_PROBE=sse` (exercises API + Live Tail, quits) or
`PLUMB_DESKTOP_PROBE=links` (logs the Trail fragment on load and change).

Gotchas found:

- Wails holds `ExecJS` until the page loads `/wails/runtime.js`, hence
  `ExtraHead`.
- The macOS webview drops `window.open` and `target=_blank`, hence
  `/api/open-external` for the AWS SSO approval page.
- Build needs `MACOSX_DEPLOYMENT_TARGET`/`-mmacosx-version-min` (13.0) or the
  linker warns.

## Not done yet

1. Manual pass through the UI: SSO sign-in in the real app, folder picker on
   first launch, Change Team Config Folder, Cmd+C/V in the query editor.
2. Remove or gate the probe (`desktop_probe.go`) before shipping.
3. App icon, About panel, window size/position memory.
4. Signing and notarization (Developer ID), `.dmg`, goreleaser/CI on a macOS
   runner. Then Windows (WebView2) and Linux (webkit2gtk) builds.
5. Links pasted in Slack may not be clickable (custom scheme). Consider an
   https redirect page if that matters.
6. Decide whether the desktop app replaces `plumb serve` or ships alongside;
   update README, DECISIONS (new D-entry) and PLAN.
