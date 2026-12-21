package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
)

// desktopMeta tells the UI it runs inside the desktop app's webview, which
// ignores window.open and has no shareable location.href.
const desktopMeta = `<meta name="plumb-shell" content="desktop">`

// handleOpenExternal opens an https URL in the system browser. Only the
// desktop app sets Deps.OpenURL: its webview drops window.open, so pages
// such as the AWS SSO approval page are opened from Go instead.
func (s *Server) handleOpenExternal(w http.ResponseWriter, r *http.Request) {
	if s.deps.OpenURL == nil {
		fail(w, http.StatusNotFound, CodeNotFound, "opening external pages is only available in the desktop app")
		return
	}
	var body struct {
		URL string `json:"url"`
	}
	if !decode(w, r, &body) {
		return
	}
	if !isExternalURL(body.URL) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "only https:// pages can be opened")
		return
	}
	if err := s.deps.OpenURL(body.URL); err != nil {
		slog.Error("open external page", "url", body.URL, "err", err)
		fail(w, http.StatusInternalServerError, CodeUpstream, "could not open the page in your browser: "+err.Error())
		return
	}
	ok(w, map[string]bool{"opened": true})
}

// maxSaveFileBytes bounds an export sent to handleSaveFile: far above
// maxBodyBytes, since a full result table can run to many megabytes.
const maxSaveFileBytes = 256 << 20

// handleSaveFile saves an export (CSV, JSON) through the desktop app's Save
// dialog. Only the desktop app sets Deps.SaveFile: its webview drops
// <a download> clicks, so the browser's way of downloading does nothing.
func (s *Server) handleSaveFile(w http.ResponseWriter, r *http.Request) {
	if s.deps.SaveFile == nil {
		fail(w, http.StatusNotFound, CodeNotFound, "saving files is only available in the desktop app")
		return
	}
	var body struct {
		Name    string `json:"name"`
		Content string `json:"content"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSaveFileBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, "invalid request body: "+err.Error())
		return
	}
	if !isPlainFileName(body.Name) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "the file name must not contain a folder")
		return
	}
	saved, err := s.deps.SaveFile(body.Name, []byte(body.Content))
	if err != nil {
		slog.Error("save file", "name", body.Name, "err", err)
		fail(w, http.StatusInternalServerError, CodeUpstream, "could not save the file: "+err.Error())
		return
	}
	ok(w, map[string]bool{"saved": saved})
}

// isPlainFileName accepts a suggested file name only, never a path: the
// user picks the folder in the Save dialog.
func isPlainFileName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`)
}

// isExternalURL accepts absolute https URLs with a host, so the endpoint
// cannot be used to open local files or launch other URL schemes.
func isExternalURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != ""
}
