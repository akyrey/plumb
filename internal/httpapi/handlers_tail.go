package httpapi

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/akyrey/plumb/internal/catalog"
	"github.com/akyrey/plumb/internal/fields"
	"github.com/akyrey/plumb/internal/livetail"
	"github.com/akyrey/plumb/internal/query"
)

// tailHeartbeat keeps idle SSE connections open through proxies.
const tailHeartbeat = 15 * time.Second

type tailSpec struct {
	Environment string          `json:"environment"`
	Apps        []string        `json:"apps"`
	Sources     []string        `json:"sources"`
	Filters     []fields.Filter `json:"filters"`
	Text        string          `json:"text"`
}

func (t tailSpec) bodyHasFilters() bool {
	for _, c := range query.SplitPipeline(t.Text) {
		switch query.CommandName(c) {
		case "filter", "parse", "dedup", "filterindex":
			return true
		}
	}
	return false
}

func (s *Server) handleTailPreview(w http.ResponseWriter, r *http.Request) {
	var spec tailSpec
	if !decode(w, r, &spec) {
		return
	}
	ok(w, s.state().translator.Translate(spec.Sources, spec.Filters, spec.bodyHasFilters()))
}

func (s *Server) tailApps(r *http.Request, spec tailSpec) ([]catalog.App, error) {
	cat, err := s.catalog(r.Context(), false)
	if err != nil {
		return nil, err
	}
	apps, err := cat.Resolve(spec.Environment, spec.Apps)
	if err != nil {
		return nil, err
	}
	if len(apps) > livetail.MaxLogGroups {
		return nil, fmt.Errorf("Live Tail can follow at most %d Apps at once, %d selected", livetail.MaxLogGroups, len(apps))
	}
	return apps, nil
}

// handleTail streams a Live Tail session as Server-Sent Events. Events:
// "meta" (pattern and dropped filters), "batch" (entries), "failure" (named
// so it does not clash with EventSource's own error event). Validation
// errors are also sent as "failure" with status 200, because EventSource
// cannot read the body of an error response.
func (s *Server) handleTail(w http.ResponseWriter, r *http.Request) {
	flusher, canFlush := w.(http.Flusher)
	if !canFlush || s.deps.Tail == nil {
		fail(w, http.StatusInternalServerError, CodeUpstream, "live tail is not available")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	sse := &sseWriter{w: w, f: flusher}

	var spec tailSpec
	if err := json.Unmarshal([]byte(r.URL.Query().Get("spec")), &spec); err != nil {
		sse.send("failure", errorBody{Code: CodeBadRequest, Message: "invalid Live Tail spec: " + err.Error()})
		return
	}
	st := s.state()
	apps, err := s.tailApps(r, spec)
	if err != nil {
		sse.send("failure", errBody(err))
		return
	}
	tr := st.translator.Translate(spec.Sources, spec.Filters, spec.bodyHasFilters())
	sse.send("meta", tr)

	arns := make([]string, len(apps))
	for i, a := range apps {
		arns[i] = a.ARN
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		sse.heartbeat(done)
	}()
	err = s.deps.Tail.Tail(r.Context(), arns, tr.Pattern, func(b livetail.Batch) {
		for i := range b.Events {
			b.Events[i].Source = st.classifier.Classify(fields.ParseMessage(b.Events[i].Message))
		}
		sse.send("batch", b)
	})
	close(done)
	wg.Wait() // never write to the ResponseWriter after returning
	if err != nil {
		slog.Warn("live tail ended", "err", err)
		sse.send("failure", errBody(err))
	}
}

type sseWriter struct {
	w  http.ResponseWriter
	f  http.Flusher
	mu sync.Mutex
}

func (s *sseWriter) send(event string, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		slog.Error("encode sse event", "err", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, data)
	s.f.Flush()
}

func (s *sseWriter) heartbeat(done <-chan struct{}) {
	t := time.NewTicker(tailHeartbeat)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			s.mu.Lock()
			fmt.Fprint(s.w, ": keep-alive\n\n")
			s.f.Flush()
			s.mu.Unlock()
		}
	}
}
