package demo

import (
	"encoding/json"
	"testing"
)

type jobSummary struct {
	starts, ends, failures, runLines int
}

// The demo writes Job lifecycle lines the example timeline config
// recognises: retries, a Job that never finishes, a line written while it
// runs, and Requests that cross into a second App.
func TestGenerateJobLifecycle(t *testing.T) {
	jobs := map[string]*jobSummary{}
	groupsByRequest := map[string]map[string]bool{}
	for _, ev := range Generate(now, 2, 42) {
		var m struct {
			Message string `json:"message"`
			Context struct {
				JobUUID string `json:"job_uuid"`
			} `json:"context"`
			Extra struct {
				RequestID string `json:"request_id"`
			} `json:"extra"`
		}
		if err := json.Unmarshal([]byte(ev.Message), &m); err != nil {
			t.Fatal(err)
		}
		if id := m.Extra.RequestID; id != "" {
			if groupsByRequest[id] == nil {
				groupsByRequest[id] = map[string]bool{}
			}
			groupsByRequest[id][ev.LogGroup] = true
		}
		if m.Context.JobUUID == "" {
			continue
		}
		j := jobs[m.Context.JobUUID]
		if j == nil {
			j = &jobSummary{}
			jobs[m.Context.JobUUID] = j
		}
		switch m.Message {
		case "job.processing":
			j.starts++
		case "job.processed":
			j.ends++
		case "job.failed":
			j.failures++
		default:
			j.runLines++
		}
	}
	var retried, unfinished, withRunLines, crossApp int
	for _, j := range jobs {
		if j.starts > 1 && j.failures > 0 {
			retried++
		}
		if j.starts > 0 && j.ends == 0 && j.failures == 0 {
			unfinished++
		}
		if j.runLines > 0 {
			withRunLines++
		}
	}
	for _, groups := range groupsByRequest {
		if len(groups) > 1 {
			crossApp++
		}
	}
	if len(jobs) == 0 || retried == 0 || unfinished == 0 || withRunLines == 0 || crossApp == 0 {
		t.Errorf("jobs=%d retried=%d unfinished=%d withRunLines=%d crossApp=%d", len(jobs), retried, unfinished, withRunLines, crossApp)
	}
}

// Jobs queued just before now would finish after it: the demo has not seen
// that yet, so they stay running instead of finishing in the future.
func TestGenerateEndsAtNow(t *testing.T) {
	for seed := range uint64(16) { // seed 10 queues a Job just before now
		for _, ev := range Generate(now, 1, seed) {
			if ev.Time.After(now) {
				t.Fatalf("seed %d: event at %s is after now (%s): %s", seed, ev.Time, now, ev.Message)
			}
		}
	}
}
