package httpapi

import (
	"log/slog"
	"net/http"
	"net/url"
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

// isExternalURL accepts absolute https URLs with a host, so the endpoint
// cannot be used to open local files or launch other URL schemes.
func isExternalURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != ""
}
