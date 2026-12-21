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
- Window size, position and maximised state are remembered in `desktop.json`
  (written on quit). A frame that is no longer mostly on a screen opens
  centred; one that no longer fits is shrunk into the screen's work area.
  The window starts hidden and is placed with `SetBounds` once the page is
  ready: Wails' initial X/Y options are in pixels on Retina screens and size
  the content area, not the frame.
- Icon: source `packaging/icon/plumb.svg`. `make icon` re-renders the
  committed `packaging/macos/plumb.icns` (bundle) and `cmd/plumb/appicon.png`
  (window/Dock icon when run outside the bundle); needs macOS + ImageMagick.

## Verified (macOS 27.2, arm64)

| Check | Result |
|---|---|
| Live Tail SSE through the webview | Streams: one batch per second as produced (not buffered) |
| API token + Host check at `wails://localhost` | `/api/bootstrap` 200 |
| `plumb://` cold start | Window opens on the link's Trail |
| `plumb://` while running | Reaches the open window in ~7 ms, no second process |
| Browser build (`go test ./...`, web tests) | Unchanged, all green |

These were checked with a temporary self-test script injected into the page
(`PLUMB_DESKTOP_PROBE`, removed since; see commit 4ff8229 to bring it back).

Gotchas found:

- Wails holds `ExecJS` until the page loads `/wails/runtime.js`, hence
  `ExtraHead`.
- The macOS webview drops `window.open` and `target=_blank`, hence
  `/api/open-external` for the AWS SSO approval page.
- It also drops `<a download>` clicks (Wails does not handle WKWebView
  downloads), hence `httpapi.Deps.SaveFile` and `POST /api/save-file`: the
  CSV/JSON exports go through a native Save dialog and are written 0600.
- Build needs `MACOSX_DEPLOYMENT_TARGET`/`-mmacosx-version-min` (13.0) or the
  linker warns.

## Releases

On a `v*` tag, CI (`.github/workflows/ci.yml`):

1. `release` (ubuntu): goreleaser publishes the CLI tarballs, as before.
2. `release-app` (macOS): `make desktop-zip DESKTOP_ARCHS="arm64 amd64"`
   builds a universal `plumb.app`, uploads `plumb_<version>_macos.zip` to the
   release, then renders `packaging/homebrew/plumb.rb.tmpl` into
   `Casks/plumb.rb` in `akyrey/homebrew-tap` and pushes it. Needs the
   `HOMEBREW_TAP_GITHUB_TOKEN` secret. Pre-release tags skip the cask.

`brew install --cask akyrey/tap/plumb` installs the app and links the `plumb`
CLI (the app binary). The cask strips the quarantine flag because the app is
only ad-hoc signed; notarizing would make that unnecessary.

Every push also builds the universal app on macOS (`desktop` job).

## Not done yet

1. Manual pass through the UI: SSO sign-in in the real app, folder picker on
   first launch, Change Team Config Folder, Cmd+C/V in the query editor,
   moving/maximising the window across monitors.
2. Developer ID signing and notarization (then drop the cask's quarantine
   postflight). Windows (WebView2) and Linux (webkit2gtk) builds.
3. Links pasted in Slack may not be clickable (custom scheme). Consider an
   https redirect page if that matters.
4. Decide whether the desktop app replaces `plumb serve` or ships alongside;
   update README, DECISIONS (new D-entry) and PLAN.
