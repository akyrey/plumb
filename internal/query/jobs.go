package query

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/fields"
)

// Fields the Jobs query adds; the UI reads them (web/src/lib/jobs.ts).
const (
	JobIDAlias   = "plumb_job_id"
	JobNameAlias = "plumb_job_name"
)

// ErrNoJobs means plumb.yaml does not say how Jobs are logged.
var ErrNoJobs = errors.New("the Jobs view needs timeline.jobs in plumb.yaml (id, start and end; see the README, Request Timeline)")

// Jobs returns a query listing the lifecycle lines (start, end, failed) of
// every Job among the entries selected by in, newest first, projected to
// what the Jobs view needs: the job id and name, the Request, and the
// fields its match conditions test, so the browser can tell the lines
// apart (see docs/adr/0005).
func (c *Compiler) Jobs(in Input, requestIDField string) (string, error) {
	jobs := c.cfg.Timeline.Jobs
	if jobs == nil {
		return "", ErrNoJobs
	}
	cmds, err := c.selectingCommands(in)
	if err != nil {
		return "", err
	}
	cmds = append(cmds,
		"filter "+lifecycleCondition(jobs),
		"fields "+strings.Join(c.jobProjection(jobs, requestIDField), ", "),
		"sort @timestamp desc",
	)
	return JoinPipeline(cmds), nil
}

func lifecycleCondition(j *config.TimelineJobs) string {
	matches := []config.Match{j.Start, j.End}
	if j.Failed != nil {
		matches = append(matches, *j.Failed)
	}
	alts := make([]string, len(matches))
	for i, m := range matches {
		alts[i] = "(" + fields.MatchExpression(m) + ")"
	}
	return fmt.Sprintf("ispresent(%s) and (%s)", fields.QuotePath(j.ID), strings.Join(alts, " or "))
}

func (c *Compiler) jobProjection(j *config.TimelineJobs, requestIDField string) []string {
	out := []string{"@timestamp", "@log", fields.QuotePath(j.ID) + " as " + JobIDAlias}
	if j.Name != "" {
		out = append(out, fields.QuotePath(j.Name)+" as "+JobNameAlias)
	}
	if paths := c.fields.Paths(requestIDField, nil); len(paths) > 0 {
		out = append(out, coalesce(paths)+" as "+RequestIDAlias)
	}
	for _, p := range matchPaths(j) {
		out = append(out, fields.QuotePath(p))
	}
	return out
}

// coalesce returns the first present of paths as one Insights expression.
func coalesce(paths []string) string {
	quoted := make([]string, len(paths))
	for i, p := range paths {
		quoted[i] = fields.QuotePath(p)
	}
	if len(quoted) == 1 {
		return quoted[0]
	}
	return "coalesce(" + strings.Join(quoted, ", ") + ")"
}

// matchPaths lists, sorted and once each, every path the lifecycle matches test.
func matchPaths(j *config.TimelineJobs) []string {
	matches := []config.Match{j.Start, j.End}
	if j.Failed != nil {
		matches = append(matches, *j.Failed)
	}
	var paths []string
	for _, m := range matches {
		for k := range m.Equals {
			paths = append(paths, k)
		}
		for k := range m.Prefix {
			paths = append(paths, k)
		}
		paths = append(paths, m.Present...)
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}
