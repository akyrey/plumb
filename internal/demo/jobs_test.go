package demo

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/akyrey/plumb/internal/insights"
	"github.com/akyrey/plumb/internal/query"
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

// The Jobs view has something to show in the default hour of one
// Environment: retries, Jobs whose every attempt failed, and stuck Jobs
// (started over 15 minutes before now, never finished).
func TestJobsQueryShowsEveryJobOutcome(t *testing.T) {
	_, c, svc := setup(t)
	q, err := c.Jobs(query.Input{}, "request_id")
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Run(context.Background(), insights.Request{
		Query:     q,
		LogGroups: []string{LogGroupName("production", "orders-api"), LogGroupName("production", "payments-api"), LogGroupName("production", "auth-api")},
		Start:     now.Add(-time.Hour), End: now, Limit: insights.MaxLimit,
	})
	if err != nil {
		t.Fatal(err)
	}
	type job struct {
		lines   []string
		first   time.Time
		request string
	}
	jobs := map[string]*job{}
	for _, row := range res.Rows {
		id := row[query.JobIDAlias]
		if id == "" || row[query.JobNameAlias] == "" {
			t.Fatalf("row without job id or name: %v", row)
		}
		j := jobs[id]
		if j == nil {
			j = &job{request: row[query.RequestIDAlias]}
			jobs[id] = j
		}
		at, _ := time.Parse("2006-01-02 15:04:05.000", row["@timestamp"])
		if j.first.IsZero() || at.Before(j.first) {
			j.first = at
		}
		j.lines = append(j.lines, row["message"])
	}
	var retried, failedOut, stuck, withRequest int
	for _, j := range jobs {
		joined := strings.Join(j.lines, ",")
		starts := strings.Count(joined, "job.processing")
		fails := strings.Count(joined, "job.failed")
		done := strings.Count(joined, "job.processed")
		switch {
		case starts > 1 && done == 1:
			retried++
		case fails > 1 && done == 0:
			failedOut++
		case starts == 1 && fails == 0 && done == 0 && now.Sub(j.first) > 15*time.Minute:
			stuck++
		}
		if j.request != "" {
			withRequest++
		}
	}
	if retried == 0 || failedOut == 0 || stuck == 0 || withRequest != len(jobs) {
		t.Errorf("jobs=%d retried=%d failedOut=%d stuck=%d withRequest=%d", len(jobs), retried, failedOut, stuck, withRequest)
	}
}
