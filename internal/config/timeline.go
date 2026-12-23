package config

import (
	"strings"
	"time"
)

// DefaultStuckAfter is how long a Job attempt may run with no finish before
// the Jobs view calls it stuck, unless timeline.jobs.stuckAfter says otherwise.
const DefaultStuckAfter = 15 * time.Minute

// Units of a Request's duration field.
const (
	UnitS  = "s"
	UnitMs = "ms"
)

// Views a Saved Query can open in (see docs/adr/0004).
const (
	ViewTable    = "table"
	ViewTimeline = "timeline"
	ViewJobs     = "jobs"
)

// Timeline tells the Request Timeline where to find the HTTP part's
// duration and how Jobs are logged. Both parts are optional: without them
// the Timeline draws entries as markers only.
type Timeline struct {
	Request *TimelineRequest `yaml:"request" json:"request,omitempty"`
	Jobs    *TimelineJobs    `yaml:"jobs" json:"jobs,omitempty"`
}

// TimelineRequest locates the entry that records a Request's HTTP duration.
// The entry is written when the response is sent, so the HTTP part runs
// from its timestamp minus the duration to its timestamp.
type TimelineRequest struct {
	Source   string       `yaml:"source" json:"source"`
	Duration DurationPath `yaml:"duration" json:"duration"`
}

// DurationPath is a field holding a duration in Unit (s or ms).
type DurationPath struct {
	Path string `yaml:"path" json:"path"`
	Unit string `yaml:"unit" json:"unit"`
}

// TimelineJobs recognises the lines a queued Job writes. ID and Name are
// paths in the entry; Start, End and Failed recognise its lifecycle lines
// with the Log Source match syntax, except regex.
type TimelineJobs struct {
	ID     string `yaml:"id" json:"id"`
	Name   string `yaml:"name" json:"name,omitempty"`
	Start  Match  `yaml:"start" json:"start"`
	End    Match  `yaml:"end" json:"end"`
	Failed *Match `yaml:"failed" json:"failed,omitempty"`
	// StuckAfter is how long an attempt may run with no finish before the
	// Jobs view calls its Job stuck (DefaultStuckAfter when unset).
	StuckAfter Duration `yaml:"stuckAfter,omitempty" json:"-"`
	// StuckAfterMs is StuckAfter for the UI, set when the config loads.
	StuckAfterMs int64 `yaml:"-" json:"stuckAfterMs"`
}

func applyTimelineDefaults(tl *Timeline) {
	if tl.Request != nil && tl.Request.Duration.Unit == "" {
		tl.Request.Duration.Unit = UnitS
	}
	if j := tl.Jobs; j != nil {
		stuck := j.StuckAfter.Std()
		if stuck <= 0 {
			stuck = DefaultStuckAfter
		}
		j.StuckAfterMs = stuck.Milliseconds()
	}
}

func validateTimeline(cfg *Config, p *problems) {
	if r := cfg.Timeline.Request; r != nil {
		if _, ok := cfg.Source(r.Source); !ok {
			p.add("timeline.request.source: unknown Log Source %q", r.Source)
		}
		if strings.TrimSpace(r.Duration.Path) == "" {
			p.add("timeline.request.duration.path: required")
		}
		if r.Duration.Unit != UnitS && r.Duration.Unit != UnitMs {
			p.add("timeline.request.duration.unit %q must be s or ms", r.Duration.Unit)
		}
	}
	if j := cfg.Timeline.Jobs; j != nil {
		if strings.TrimSpace(j.ID) == "" {
			p.add("timeline.jobs.id: required")
		}
		requireMatch("timeline.jobs.start", j.Start, p)
		requireMatch("timeline.jobs.end", j.End, p)
		if j.Failed != nil {
			requireMatch("timeline.jobs.failed", *j.Failed, p)
		}
	}
}

func requireMatch(where string, m Match, p *problems) {
	if m.IsEmpty() {
		p.add("%s: needs at least one of equals, prefix, present", where)
	}
	// The browser evaluates these too, and its regex syntax differs from Go's.
	if len(m.Regex) > 0 {
		p.add("%s: regex only works in logSources", where)
	}
}

func validateView(where, view string, p *problems) {
	if view != "" && view != ViewTable && view != ViewTimeline && view != ViewJobs {
		p.add("%s: view %q must be %s, %s or %s", where, view, ViewTable, ViewTimeline, ViewJobs)
	}
}
