package query

import (
	"errors"
	"strings"
	"testing"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/fields"
)

func TestJobsQueryFromTimelineMatches(t *testing.T) {
	c, _ := newCompiler(t)
	got, err := c.Jobs(Input{}, "request_id")
	if err != nil {
		t.Fatal(err)
	}
	want := `filter ispresent(job.id) and ((message = "job.started") or (message = "job.completed") or (message = "job.failed"))
| fields @timestamp, @log, job.id as plumb_job_id, job.name as plumb_job_name, coalesce(request_id, requestId) as plumb_request_id, message
| sort @timestamp desc`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestJobsQueryKeepsContextAndFilteringPrefix(t *testing.T) {
	c, _ := newCompiler(t)
	got, err := c.Jobs(Input{
		Text:    "filter account_id = 35 | stats count(*) by route | sort count desc",
		Sources: []string{"application"},
		Filters: []fields.Filter{{Field: "account", Op: fields.OpEq, Values: []string{"35"}}},
	}, "request_id")
	if err != nil {
		t.Fatal(err)
	}
	wantPrefix := `filter (logger like /^app\./)
| filter (account_id = 35 or account_id = "35")
| filter account_id = 35
| filter ispresent(job.id) and (`
	if !strings.HasPrefix(got, wantPrefix) {
		t.Errorf("got\n%s", got)
	}
	if strings.Contains(got, "stats") {
		t.Errorf("aggregations of the body must be dropped:\n%s", got)
	}
}

func TestJobsQueryMatchKindsAndOptionalParts(t *testing.T) {
	cfg := &config.Config{
		LogSources: []config.LogSource{{Name: "app", Match: config.Match{Present: []string{"logger"}}}},
		Timeline: config.Timeline{Jobs: &config.TimelineJobs{
			ID:    "job.id",
			Start: config.Match{Prefix: map[string]string{"event": "Job/Start"}},
			End:   config.Match{Equals: map[string]string{"event": "done", "queue": "high"}, Present: []string{"job.ok"}},
		}},
	}
	got, err := NewCompiler(cfg).Jobs(Input{}, "request_id")
	if err != nil {
		t.Fatal(err)
	}
	want := `filter ispresent(job.id) and ((event like /^Job\/Start/) or (event = "done" and queue = "high" and ispresent(job.ok)))
| fields @timestamp, @log, job.id as plumb_job_id, event, job.ok, queue
| sort @timestamp desc`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestJobsQueryNeedsTimelineJobs(t *testing.T) {
	_, err := NewCompiler(&config.Config{}).Jobs(Input{}, "request_id")
	if !errors.Is(err, ErrNoJobs) {
		t.Errorf("got %v, want ErrNoJobs", err)
	}
}
