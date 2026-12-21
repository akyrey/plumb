package config

import "strings"

// Canonical Fields the Endpoint health board groups and classifies by
// (docs/adr/0006). Like request_id for Request Sets, the names are fixed.
const (
	EndpointField = "endpoint"
	StatusField   = "status"
)

// DefaultBoardName titles a board that does not name itself.
const DefaultBoardName = "Endpoint health"

const maxPercent = 100

// Board declares the Endpoint health board: per Endpoint, request volume,
// error rates and latency percentiles, computed from one Log Source that
// writes one entry per Request (see docs/adr/0006).
type Board struct {
	Name string `yaml:"name" json:"name"`
	// Source is the Log Source with one entry per Request (an API gateway log, say).
	Source string `yaml:"source" json:"source"`
	// Latency is the Request's duration in that source.
	Latency DurationPath `yaml:"latency" json:"latency"`
	// Trend runs one more query for per-Endpoint sparklines.
	Trend bool `yaml:"trend" json:"trend,omitempty"`
	// Failing is the Saved Query opened on an Endpoint's failing Requests,
	// as a Request Set. Empty offers only the Endpoint's entries.
	Failing string `yaml:"failing" json:"failing,omitempty"`
	// MinRequests keeps Endpoints with fewer Requests from being flagged.
	MinRequests int             `yaml:"minRequests" json:"minRequests,omitempty"`
	Thresholds  BoardThresholds `yaml:"thresholds" json:"thresholds"`
}

// BoardThresholds flag an Endpoint when one of its figures exceeds them.
// Zero means "never flag".
type BoardThresholds struct {
	ServerErrorPercent float64 `yaml:"serverErrorPercent" json:"serverErrorPercent,omitempty"`
	ClientErrorPercent float64 `yaml:"clientErrorPercent" json:"clientErrorPercent,omitempty"`
	P50Ms              float64 `yaml:"p50Ms" json:"p50Ms,omitempty"`
	P95Ms              float64 `yaml:"p95Ms" json:"p95Ms,omitempty"`
	P99Ms              float64 `yaml:"p99Ms" json:"p99Ms,omitempty"`
}

// EndpointParts returns the Canonical Fields an Endpoint is grouped by:
// the parts of a composite endpoint field, or the field itself.
func (c *Config) EndpointParts() []string {
	f, ok := c.CanonicalFields[EndpointField]
	if !ok {
		return nil
	}
	if len(f.Composite) > 0 {
		return f.Composite
	}
	return []string{EndpointField}
}

func applyBoardDefaults(b *Board) {
	if b == nil {
		return
	}
	if strings.TrimSpace(b.Name) == "" {
		b.Name = DefaultBoardName
	}
	if b.Latency.Unit == "" {
		b.Latency.Unit = UnitMs
	}
}

func validateBoard(cfg *Config, p *problems) {
	b := cfg.Board
	if b == nil {
		return
	}
	validateBoardSource(cfg, b, p)
	if strings.TrimSpace(b.Latency.Path) == "" {
		p.add("board.latency.path: required (the Request's duration in Log Source %q)", b.Source)
	}
	if b.Latency.Unit != UnitS && b.Latency.Unit != UnitMs {
		p.add("board.latency.unit %q must be s or ms", b.Latency.Unit)
	}
	if b.Failing != "" {
		if _, ok := cfg.Query(b.Failing); !ok {
			p.add("board.failing: unknown Saved Query %q", b.Failing)
		}
	}
	if b.MinRequests < 0 {
		p.add("board.minRequests: must not be negative, got %d", b.MinRequests)
	}
	t := b.Thresholds
	checkPercent("serverErrorPercent", t.ServerErrorPercent, p)
	checkPercent("clientErrorPercent", t.ClientErrorPercent, p)
	checkLatency("p50Ms", t.P50Ms, p)
	checkLatency("p95Ms", t.P95Ms, p)
	checkLatency("p99Ms", t.P99Ms, p)
}

// validateBoardSource checks that the source exists and that the endpoint
// and status Canonical Fields can be read from it.
func validateBoardSource(cfg *Config, b *Board, p *problems) {
	if strings.TrimSpace(b.Source) == "" {
		p.add("board.source: required (the Log Source with one entry per Request, e.g. usage)")
		return
	}
	if _, ok := cfg.Source(b.Source); !ok {
		p.add("board.source: unknown Log Source %q", b.Source)
		return
	}
	checkRequestFields(cfg, "board", b.Source, p)
}

// checkRequestFields checks that the endpoint and status Canonical Fields
// can be read from source, the Log Source with one entry per Request.
func checkRequestFields(cfg *Config, where, source string, p *problems) {
	if _, ok := cfg.CanonicalFields[EndpointField]; !ok {
		p.add("%s: needs a Canonical Field named %q (HTTP method + route name)", where, EndpointField)
	} else {
		for _, part := range cfg.EndpointParts() {
			if cfg.CanonicalFields[part].Paths[source] == "" {
				p.add("%s: Canonical Field %q (part of %s) has no path in Log Source %q", where, part, EndpointField, source)
			}
		}
	}
	status, ok := cfg.CanonicalFields[StatusField]
	switch {
	case !ok:
		p.add("%s: needs a Canonical Field named %q (the HTTP status)", where, StatusField)
	case status.Paths[source] == "":
		p.add("%s: Canonical Field %q has no path in Log Source %q", where, StatusField, source)
	}
}

func checkPercent(name string, v float64, p *problems) {
	if v < 0 || v > maxPercent {
		p.add("board.thresholds.%s: must be between 0 and %d, got %g", name, maxPercent, v)
	}
}

func checkLatency(name string, v float64, p *problems) {
	if v < 0 {
		p.add("board.thresholds.%s: must not be negative, got %g", name, v)
	}
}
