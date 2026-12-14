//go:build desktop

package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
)

// The spike's self-checks, run inside the real webview. PLUMB_DESKTOP_PROBE:
//   - "sse": exercise the API (token, Host check, Live Tail over SSE),
//     log the result and quit.
//   - "links": log the page's Trail fragment on load and on every change,
//     to check plumb:// links. The app keeps running.
//
// Results are logged as "probe" to the desktop log file. Without the
// variable the handler is unchanged.
const (
	probeEnvVar = "PLUMB_DESKTOP_PROBE"
	probePath   = "/__probe"
	probeMaxLen = 64 << 10
)

const probeSSEScript = `<script>
(async () => {
  const r = { href: location.href };
  const token = document.querySelector('meta[name="plumb-token"]')?.content ?? '';
  r.desktopMeta = !!document.querySelector('meta[name="plumb-shell"]');
  const boot = await fetch('/api/bootstrap', { headers: { 'X-Plumb-Token': token } });
  r.bootstrapStatus = boot.status;
  const spec = { environment: 'staging', apps: ['orders-api'], sources: [], filters: [], text: '' };
  const t0 = performance.now();
  r.events = [];
  await new Promise((done) => {
    const es = new EventSource('/api/tail?' + new URLSearchParams({ token, spec: JSON.stringify(spec) }));
    const note = (name) => (e) => r.events.push({ name, ms: Math.round(performance.now() - t0), bytes: (e.data || '').length });
    for (const n of ['meta', 'batch', 'failure']) es.addEventListener(n, note(n));
    es.onerror = note('error');
    setTimeout(() => { es.close(); done(); }, 6000);
  });
  return r;
})()
  .catch((e) => ({ error: String(e) }))
  .then((r) => fetch('/__probe?quit=1', { method: 'POST', body: JSON.stringify(r) }));
</script>`

const probeLinksScript = `<script>
(() => {
  const report = (why) => fetch('/__probe', { method: 'POST', body: JSON.stringify({ why, hash: location.hash }) });
  report('load');
  addEventListener('hashchange', () => report('hashchange'));
})();
</script>`

func probeHandler(s *desktopShell, next http.Handler) http.Handler {
	var script string
	switch os.Getenv(probeEnvVar) {
	case "sse", "1":
		script = probeSSEScript
	case "links":
		script = probeLinksScript
	default:
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == probePath && r.Method == http.MethodPost:
			body, _ := io.ReadAll(io.LimitReader(r.Body, probeMaxLen))
			slog.Info("probe", "result", string(body))
			w.WriteHeader(http.StatusNoContent)
			if r.URL.Query().Get("quit") == "1" {
				go s.app.Quit()
			}
		case r.URL.Path == "/":
			rec := httptest.NewRecorder()
			next.ServeHTTP(rec, r)
			page := strings.Replace(rec.Body.String(), "</body>", script+"</body>", 1)
			for k, v := range rec.Header() {
				w.Header()[k] = v
			}
			w.Header().Del("Content-Length")
			w.WriteHeader(rec.Code)
			_, _ = io.WriteString(w, page)
		default:
			next.ServeHTTP(w, r)
		}
	})
}
