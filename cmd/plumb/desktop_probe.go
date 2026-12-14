//go:build desktop

package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
)

// The spike's self-check. With PLUMB_DESKTOP_PROBE=1 the app injects a
// script into the page that exercises the API from inside the real webview
// (token, Host check, Live Tail over SSE), posts the result to probePath,
// prints it and quits. Without the variable the handler is unchanged.
const (
	probeEnvVar = "PLUMB_DESKTOP_PROBE"
	probePath   = "/__probe"
	probeMaxLen = 64 << 10
)

const probeScript = `<script>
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
  .then((r) => fetch('/__probe', { method: 'POST', body: JSON.stringify(r) }));
</script>`

func probeHandler(s *desktopShell, next http.Handler) http.Handler {
	if os.Getenv(probeEnvVar) != "1" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == probePath && r.Method == http.MethodPost:
			body, _ := io.ReadAll(io.LimitReader(r.Body, probeMaxLen))
			fmt.Fprintf(os.Stderr, "PROBE RESULT %s\n", body)
			w.WriteHeader(http.StatusNoContent)
			go s.app.Quit()
		case r.URL.Path == "/":
			rec := httptest.NewRecorder()
			next.ServeHTTP(rec, r)
			page := strings.Replace(rec.Body.String(), "</body>", probeScript+"</body>", 1)
			for k, v := range rec.Header() {
				w.Header()[k] = v
			}
			w.Header().Del("Content-Length")
			w.WriteHeader(rec.Code)
			_, _ = io.Copy(w, bytes.NewBufferString(page))
		default:
			next.ServeHTTP(w, r)
		}
	})
}
