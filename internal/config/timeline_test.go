package config

import (
	"strings"
	"testing"
)

const timelineMain = minimalMain + `timeline:
  request:
    source: gateway
    duration: { path: Latency, unit: ms }
  jobs:
    id: job.id
    name: job.name
    start: { equals: { message: job.started } }
    end: { equals: { message: job.completed } }
    failed: { equals: { message: job.failed } }
`

func TestLoadTimeline(t *testing.T) {
	cfg, err := Load(writeConfig(t, timelineMain, map[string]string{
		"q.yaml": "name: Q\nquery: x\nview: timeline\n",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	tl := cfg.Timeline
	if tl.Request == nil || tl.Request.Source != "gateway" || tl.Request.Duration.Path != "Latency" || tl.Request.Duration.Unit != UnitMs {
		t.Errorf("request = %+v", tl.Request)
	}
	if tl.Jobs == nil || tl.Jobs.ID != "job.id" || tl.Jobs.Name != "job.name" {
		t.Fatalf("jobs = %+v", tl.Jobs)
	}
	if tl.Jobs.Start.Equals["message"] != "job.started" || tl.Jobs.Failed == nil {
		t.Errorf("job matches = %+v", tl.Jobs)
	}
	if q, _ := cfg.Query("q"); q.View != ViewTimeline {
		t.Errorf("view = %q", q.View)
	}
}

func TestLoadWithoutTimelineIsValid(t *testing.T) {
	cfg, err := Load(writeConfig(t, minimalMain, nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Timeline.Request != nil || cfg.Timeline.Jobs != nil {
		t.Errorf("timeline = %+v, want empty", cfg.Timeline)
	}
}

func TestLoadTimelineDefaultsUnitToSeconds(t *testing.T) {
	main := minimalMain + "timeline:\n  request:\n    source: gateway\n    duration: { path: Latency }\n"
	cfg, err := Load(writeConfig(t, main, nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Timeline.Request.Duration.Unit != UnitS {
		t.Errorf("unit = %q, want s", cfg.Timeline.Request.Duration.Unit)
	}
}

func TestValidateTimeline(t *testing.T) {
	jobs := func(body string) string { return minimalMain + "timeline:\n  jobs:\n" + body }
	tests := []struct {
		name    string
		main    string
		queries map[string]string
		want    string
	}{
		{"unknown request source", minimalMain + "timeline:\n  request:\n    source: nope\n    duration: { path: d }\n", nil, `timeline.request.source: unknown Log Source "nope"`},
		{"empty duration path", minimalMain + "timeline:\n  request:\n    source: gateway\n    duration: { path: \" \" }\n", nil, "timeline.request.duration.path: required"},
		{"bad unit", minimalMain + "timeline:\n  request:\n    source: gateway\n    duration: { path: d, unit: h }\n", nil, `timeline.request.duration.unit "h" must be s or ms`},
		{"jobs without id", jobs("    start: { equals: { m: a } }\n    end: { equals: { m: b } }\n"), nil, "timeline.jobs.id: required"},
		{"jobs without start", jobs("    id: u\n    end: { equals: { m: b } }\n"), nil, "timeline.jobs.start: needs at least one of equals, prefix, present"},
		{"jobs without end", jobs("    id: u\n    start: { equals: { m: a } }\n"), nil, "timeline.jobs.end: needs at least one of equals, prefix, present"},
		{"empty failed match", jobs("    id: u\n    start: { equals: { m: a } }\n    end: { equals: { m: b } }\n    failed: {}\n"), nil, "timeline.jobs.failed: needs at least one of equals, prefix, present"},
		{"jobs with a regex", jobs("    id: u\n    start: { regex: { m: a } }\n    end: { equals: { m: b } }\n"), nil, "timeline.jobs.start: regex only works in logSources"},
		{"bad query view", minimalMain, map[string]string{"q.yaml": "name: Q\nquery: x\nview: chart\n"}, `queries/q: view "chart" must be table, timeline or jobs`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(writeConfig(t, tt.main, tt.queries))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("want error containing %q, got %v", tt.want, err)
			}
		})
	}
}

// Saving the settings form must not drop the timeline section it doesn't edit.
func TestApplySettingsKeepsTimeline(t *testing.T) {
	cfg, err := LoadWithMain(t.TempDir(), []byte(timelineMain))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	s := SettingsOf(cfg)
	s.Region = "eu-central-1"
	out, err := ApplySettings([]byte(timelineMain), s)
	if err != nil {
		t.Fatalf("ApplySettings: %v", err)
	}
	saved, err := LoadWithMain(t.TempDir(), out)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if saved.Timeline.Jobs == nil || saved.Timeline.Jobs.ID != "job.id" || saved.Timeline.Request.Source != "gateway" {
		t.Errorf("timeline lost: %+v", saved.Timeline)
	}
}

func TestJobsStuckAfter(t *testing.T) {
	cfg, err := Load(writeConfig(t, timelineMain, nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.Timeline.Jobs.StuckAfterMs; got != DefaultStuckAfter.Milliseconds() {
		t.Errorf("default stuckAfterMs = %d", got)
	}
	main := strings.Replace(timelineMain, "    name: job.name\n", "    name: job.name\n    stuckAfter: 2h\n", 1)
	cfg, err = Load(writeConfig(t, main, nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.Timeline.Jobs.StuckAfterMs; got != 2*3600_000 {
		t.Errorf("stuckAfterMs = %d, want 2h", got)
	}
}

func TestSavedQueryViewJobs(t *testing.T) {
	if _, err := Load(writeConfig(t, timelineMain, map[string]string{"q.yaml": "name: Q\nquery: x\nview: jobs\n"})); err != nil {
		t.Errorf("view: jobs should be valid: %v", err)
	}
	_, err := Load(writeConfig(t, timelineMain, map[string]string{"q.yaml": "name: Q\nquery: x\nview: nope\n"}))
	if err == nil || !strings.Contains(err.Error(), "jobs") {
		t.Errorf("want error listing jobs, got %v", err)
	}
}
