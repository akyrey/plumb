package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/akyrey/plumb/internal/catalog"
	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/insights"
	"github.com/akyrey/plumb/internal/personal"
	"github.com/akyrey/plumb/internal/query"
)

// RequestIDField is the Canonical Field Request Sets are built from.
const RequestIDField = "request_id"

// maxRange rejects absurd ranges (and keeps duration maths from overflowing).
const maxRange = 400 * 24 * time.Hour

// requestSetTimeout bounds the synchronous Request Set query.
const requestSetTimeout = 3 * time.Minute

// Query modes.
const (
	ModeQuery     = "query"
	ModeHistogram = "histogram"
	ModeEntries   = "entries"
	// ModeJobs lists Job lifecycle lines for the Jobs view (docs/adr/0005).
	ModeJobs = "jobs"
	// ModeBoard and ModeBoardTrend run the Endpoint health board (docs/adr/0006).
	ModeBoard      = "board"
	ModeBoardTrend = "board-trend"
	// ModeProfile and its companions run a Tenant / Integrator profile (D55).
	ModeProfile           = "profile"
	ModeProfileTrend      = "profile-trend"
	ModeProfileExceptions = "profile-exceptions"
)

// auxiliary reports whether a mode only supports the step's main query
// (histogram, sparklines): it gets the full row limit and no history entry.
func auxiliary(mode string) bool {
	return mode == ModeHistogram || mode == ModeBoardTrend || mode == ModeProfileTrend || mode == ModeProfileExceptions
}

// scope is where and when a query runs.
type scope struct {
	Environment string   `json:"environment"`
	Apps        []string `json:"apps"`
	Start       int64    `json:"start"` // epoch milliseconds
	End         int64    `json:"end"`
	Confirmed   bool     `json:"confirmed"`
}

func (sc scope) span() time.Duration {
	return time.Duration(sc.End-sc.Start) * time.Millisecond
}

type runRequest struct {
	scope
	Input query.Input `json:"input"`
	Mode  string      `json:"mode"`
	Limit int         `json:"limit"`
	// Title and Trail are recorded in the personal history.
	Title string `json:"title"`
	Trail string `json:"trail"`
	// Baseline marks the second run of a step compared with a Baseline
	// (DECISIONS D54): same guardrails, but not a new History entry.
	Baseline bool `json:"baseline"`
}

type runResponse struct {
	QueryID string `json:"queryId"`
	Query   string `json:"query"`
	Bin     string `json:"bin,omitempty"`
}

type compileRequest struct {
	Input query.Input `json:"input"`
	Mode  string      `json:"mode"`
	Start int64       `json:"start"`
	End   int64       `json:"end"`
}

func (s *Server) handleCompile(w http.ResponseWriter, r *http.Request) {
	var req compileRequest
	if !decode(w, r, &req) {
		return
	}
	span := time.Duration(req.End-req.Start) * time.Millisecond
	q, bin, err := compile(s.state().compiler, req.Input, req.Mode, span)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	ok(w, runResponse{Query: q, Bin: bin})
}

func compile(c *query.Compiler, in query.Input, mode string, span time.Duration) (string, string, error) {
	switch mode {
	case "", ModeQuery:
		q, err := c.Compile(in)
		return q, "", err
	case ModeEntries:
		q, err := c.Entries(in)
		return q, "", err
	case ModeJobs:
		q, err := c.Jobs(in, RequestIDField)
		return q, "", err
	case ModeHistogram:
		bin := query.BinFor(span)
		q, err := c.Histogram(in, bin)
		return q, query.FormatBin(bin), err
	case ModeBoard:
		q, err := c.Board(in)
		return q, "", err
	case ModeBoardTrend:
		bin := query.BinForBuckets(span, query.SparkBuckets)
		q, err := c.BoardTrend(in, bin)
		return q, query.FormatBin(bin), err
	case ModeProfile, ModeProfileTrend, ModeProfileExceptions:
		return compileProfile(c, in, mode, span)
	default:
		return "", "", fmt.Errorf("unknown mode %q", mode)
	}
}

func compileProfile(c *query.Compiler, in query.Input, mode string, span time.Duration) (string, string, error) {
	switch mode {
	case ModeProfileTrend:
		bin := query.BinFor(span)
		q, err := c.ProfileTrend(in, bin)
		return q, query.FormatBin(bin), err
	case ModeProfileExceptions:
		q, err := c.ProfileExceptions(in)
		return q, "", err
	default:
		q, err := c.Profile(in)
		return q, "", err
	}
}

// resolveScope validates the scope, applies guardrails and returns the log
// groups to query. It writes the error response itself when it fails.
func (s *Server) resolveScope(w http.ResponseWriter, r *http.Request, sc scope) ([]catalog.App, bool) {
	if sc.End <= sc.Start {
		fail(w, http.StatusBadRequest, CodeBadRequest, "time range end must be after its start")
		return nil, false
	}
	if sc.End-sc.Start > maxRange.Milliseconds() {
		fail(w, http.StatusBadRequest, CodeBadRequest, "time range is longer than 400 days")
		return nil, false
	}
	cat, err := s.catalog(r.Context(), false)
	if err != nil {
		failErr(w, err)
		return nil, false
	}
	env, found := cat.Environment(sc.Environment)
	if !found {
		fail(w, http.StatusBadRequest, CodeBadRequest, fmt.Sprintf("unknown Environment %q", sc.Environment))
		return nil, false
	}
	limit := s.state().cfg.Guardrails.ConfirmRangeOver.Std()
	if env.Danger && sc.span() > limit && !sc.Confirmed {
		fail(w, http.StatusConflict, CodeConfirm, fmt.Sprintf(
			"This queries %s of %s logs (over the %s confirmation limit) and may scan a lot of data. Run anyway?",
			humanDuration(sc.span()), env.Label, humanDuration(limit)))
		return nil, false
	}
	apps, err := cat.Resolve(sc.Environment, sc.Apps)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return nil, false
	}
	return apps, true
}

func logGroups(apps []catalog.App) []string {
	out := make([]string, len(apps))
	for i, a := range apps {
		out[i] = a.LogGroup
	}
	return out
}

func (sc scope) times() (time.Time, time.Time) {
	return time.UnixMilli(sc.Start), time.UnixMilli(sc.End)
}

func (s *Server) handleStartRun(w http.ResponseWriter, r *http.Request) {
	var req runRequest
	if !decode(w, r, &req) {
		return
	}
	st := s.state()
	q, bin, err := compile(st.compiler, req.Input, req.Mode, req.span())
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	apps, okScope := s.resolveScope(w, r, req.scope)
	if !okScope {
		return
	}
	start, end := req.times()
	limit := req.Limit
	if auxiliary(req.Mode) || req.Mode == ModeJobs {
		limit = insights.MaxLimit
	}
	id, err := st.runner.Start(r.Context(), insights.Request{Query: q, LogGroups: logGroups(apps), Start: start, End: end, Limit: limit})
	if err != nil {
		failErr(w, err)
		return
	}
	if !auxiliary(req.Mode) && !req.Baseline {
		s.recordHistory(r.Context(), req, q)
	}
	ok(w, runResponse{QueryID: id, Query: q, Bin: bin})
}

func (s *Server) recordHistory(ctx context.Context, req runRequest, q string) {
	if s.deps.Store == nil {
		return
	}
	title := req.Title
	if title == "" {
		title = "Ad-hoc query"
	}
	if _, err := s.deps.Store.AddHistory(ctx, personal.HistoryEntry{
		Environment: req.Environment, Title: title, Query: q, Trail: req.Trail,
	}); err != nil {
		slog.Warn("record history", "err", err)
	}
}

func (s *Server) handlePollRun(w http.ResponseWriter, r *http.Request) {
	res, err := s.state().runner.Poll(r.Context(), r.PathValue("id"))
	if err != nil {
		failErr(w, err)
		return
	}
	ok(w, res)
}

func (s *Server) handleStopRun(w http.ResponseWriter, r *http.Request) {
	if err := s.state().runner.Stop(r.Context(), r.PathValue("id")); err != nil {
		failErr(w, err)
		return
	}
	ok(w, map[string]bool{"stopped": true})
}

type requestSetRequest struct {
	scope
	Input query.Input `json:"input"`
}

// RequestSet is the result of collecting Requests (see docs/adr/0003).
type RequestSet struct {
	IDs   []string `json:"ids"`
	Total int      `json:"total"`
	// Saturated means Insights hit its row limit, so Total is a lower bound.
	Saturated bool   `json:"saturated"`
	Query     string `json:"query"`
}

func (s *Server) handleRequestSet(w http.ResponseWriter, r *http.Request) {
	var req requestSetRequest
	if !decode(w, r, &req) {
		return
	}
	st := s.state()
	if _, okField := st.cfg.CanonicalFields[RequestIDField]; !okField {
		fail(w, http.StatusBadRequest, CodeConfig, "Request Sets need a Canonical Field named request_id in plumb.yaml")
		return
	}
	q, err := st.compiler.RequestSet(req.Input, RequestIDField)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	apps, okScope := s.resolveScope(w, r, req.scope)
	if !okScope {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestSetTimeout)
	defer cancel()
	start, end := req.times()
	res, err := st.runner.Run(ctx, insights.Request{Query: q, LogGroups: logGroups(apps), Start: start, End: end, Limit: insights.MaxLimit})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			fail(w, http.StatusGatewayTimeout, CodeUpstream, "collecting the Request Set took too long: narrow the time range")
			return
		}
		failErr(w, err)
		return
	}
	ok(w, buildRequestSet(res.Rows, st.cfg.Guardrails.RequestSetCap, q))
}

func buildRequestSet(rows []insights.Row, limit int, q string) RequestSet {
	set := RequestSet{IDs: []string{}, Total: len(rows), Saturated: len(rows) >= insights.MaxLimit, Query: q}
	for _, row := range rows {
		id := row[query.RequestIDAlias]
		if id == "" || slices.Contains(set.IDs, id) {
			continue
		}
		if len(set.IDs) == limit {
			break
		}
		set.IDs = append(set.IDs, id)
	}
	return set
}

func humanDuration(d time.Duration) string {
	if d >= 24*time.Hour && d%(24*time.Hour) == 0 {
		return fmt.Sprintf("%dd", d/(24*time.Hour))
	}
	if d >= 24*time.Hour {
		return fmt.Sprintf("%.1fd", d.Hours()/24)
	}
	return d.Round(time.Minute).String()
}

// configSummary is the part of the team config the UI needs.
type configSummary struct {
	Dir             string                           `json:"dir"`
	Region          string                           `json:"region"`
	Sources         []config.LogSource               `json:"sources"`
	CanonicalFields map[string]config.CanonicalField `json:"canonicalFields"`
	Guardrails      guardrailsSummary                `json:"guardrails"`
	Queries         []config.SavedQuery              `json:"queries"`
	RequestIDField  string                           `json:"requestIdField"`
	Timeline        config.Timeline                  `json:"timeline"`
	Board           *boardSummary                    `json:"board,omitempty"`
	Profiles        *profilesSummary                 `json:"profiles,omitempty"`
}

// profilesSummary is the profiles with defaults applied, plus, per profiled
// field, the Log Sources its exceptions are read from (none: no exceptions).
type profilesSummary struct {
	config.Profiles
	ExceptionSources map[string][]string `json:"exceptionSources"`
	EndpointColumns  []string            `json:"endpointColumns"`
}

func summarizeProfiles(cfg *config.Config) *profilesSummary {
	p := cfg.EffectiveProfiles()
	if p == nil {
		return nil
	}
	exc := make(map[string][]string, len(p.Fields))
	for _, f := range p.Fields {
		if s := cfg.ExceptionSources(f); len(s) > 0 {
			exc[f] = s
		}
	}
	return &profilesSummary{Profiles: *p, ExceptionSources: exc, EndpointColumns: cfg.EndpointParts()}
}

// boardSummary is the board plus the columns its rows are grouped by.
type boardSummary struct {
	config.Board
	EndpointColumns []string `json:"endpointColumns"`
}

func summarizeBoard(cfg *config.Config) *boardSummary {
	if cfg.Board == nil {
		return nil
	}
	return &boardSummary{Board: *cfg.Board, EndpointColumns: cfg.EndpointParts()}
}

type guardrailsSummary struct {
	DefaultRangeMs     int64 `json:"defaultRangeMs"`
	ConfirmRangeOverMs int64 `json:"confirmRangeOverMs"`
	RequestSetCap      int   `json:"requestSetCap"`
}

func summarize(cfg *config.Config) configSummary {
	queries := cfg.Queries
	if queries == nil {
		queries = []config.SavedQuery{}
	}
	return configSummary{
		Dir:             cfg.Dir,
		Region:          cfg.Region,
		Sources:         cfg.LogSources,
		CanonicalFields: cfg.CanonicalFields,
		Guardrails: guardrailsSummary{
			DefaultRangeMs:     cfg.Guardrails.DefaultRange.Std().Milliseconds(),
			ConfirmRangeOverMs: cfg.Guardrails.ConfirmRangeOver.Std().Milliseconds(),
			RequestSetCap:      cfg.Guardrails.RequestSetCap,
		},
		Queries:        queries,
		RequestIDField: RequestIDField,
		Timeline:       cfg.Timeline,
		Board:          summarizeBoard(cfg),
		Profiles:       summarizeProfiles(cfg),
	}
}
