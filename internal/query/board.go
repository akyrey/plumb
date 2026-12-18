package query

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/fields"
)

// Columns of the Endpoint health board's queries (docs/adr/0006). The UI
// reads them by these names; keep web/src/lib/board.ts in step.
const (
	BoardRequests     = "requests"
	BoardErrors       = "errors" // status >= 400, so 4xx = errors - server_errors
	BoardServerErrors = "server_errors"
	BoardP50          = "p50"
	BoardP95          = "p95"
	BoardP99          = "p99"

	boardStatusAlias  = "plumb_status"
	boardLatencyAlias = "plumb_latency"
)

// HTTP status thresholds for client (4xx) and server (5xx) errors.
const (
	clientErrorStatus = 400
	serverErrorStatus = 500
)

var errNoBoard = errors.New("no board in plumb.yaml: add a board section (see docs/adr/0006)")

// Board returns the board's query: per Endpoint, Requests, errors, server
// errors and latency percentiles, read from the board's Log Source. The
// step's text and Log Sources are ignored; its Drill-down filters apply.
func (c *Compiler) Board(in Input) (string, error) {
	b := c.cfg.Board
	if b == nil {
		return "", errNoBoard
	}
	cmds, groups, err := c.boardPrefix(in, true)
	if err != nil {
		return "", err
	}
	status, latency := boardStatusAlias, boardLatencyAlias
	aggs := []string{
		"count(*) as " + BoardRequests,
		fmt.Sprintf("sum(%s >= %d) as %s", status, clientErrorStatus, BoardErrors),
		fmt.Sprintf("sum(%s >= %d) as %s", status, serverErrorStatus, BoardServerErrors),
		fmt.Sprintf("pct(%s, 50) as %s", latency, BoardP50),
		fmt.Sprintf("pct(%s, 95) as %s", latency, BoardP95),
		fmt.Sprintf("pct(%s, 99) as %s", latency, BoardP99),
	}
	cmds = append(cmds,
		fmt.Sprintf("stats %s by %s", strings.Join(aggs, ", "), strings.Join(groups, ", ")),
		fmt.Sprintf("sort %s desc", BoardRequests),
	)
	return JoinPipeline(cmds), nil
}

// BoardTrend returns the board's sparkline query: Requests and server
// errors per Endpoint in buckets of bin.
func (c *Compiler) BoardTrend(in Input, bin time.Duration) (string, error) {
	if c.cfg.Board == nil {
		return "", errNoBoard
	}
	cmds, groups, err := c.boardPrefix(in, false)
	if err != nil {
		return "", err
	}
	aggs := fmt.Sprintf("count(*) as %s, sum(%s >= %d) as %s", BoardRequests, boardStatusAlias, serverErrorStatus, BoardServerErrors)
	by := append(groups, fmt.Sprintf("bin(%s)", FormatBin(bin)))
	return JoinPipeline(append(cmds, fmt.Sprintf("stats %s by %s", aggs, strings.Join(by, ", ")))), nil
}

// boardPrefix selects the board source's entries, applies the Trail's
// filters, and names the Endpoint parts, the status and (withLatency) the
// latency. It returns the commands and the group-by columns.
func (c *Compiler) boardPrefix(in Input, withLatency bool) ([]string, []string, error) {
	b := c.cfg.Board
	sources := []string{b.Source}
	cmds, err := c.contextCommands(Input{Sources: sources, Filters: in.Filters})
	if err != nil {
		return nil, nil, err
	}
	var named, groups []string
	for _, part := range c.cfg.EndpointParts() {
		path := c.cfg.CanonicalFields[part].Paths[b.Source]
		if path == "" {
			return nil, nil, fmt.Errorf("canonical field %q has no path in Log Source %q", part, b.Source)
		}
		groups = append(groups, part)
		if path != part {
			named = append(named, fields.QuotePath(path)+" as "+part)
		}
	}
	status := c.cfg.CanonicalFields[config.StatusField].Paths[b.Source]
	if status == "" {
		return nil, nil, fmt.Errorf("canonical field %q has no path in Log Source %q", config.StatusField, b.Source)
	}
	named = append(named, fields.QuotePath(status)+" as "+boardStatusAlias)
	if withLatency {
		named = append(named, fields.QuotePath(b.Latency.Path)+" as "+boardLatencyAlias)
	}
	return append(cmds, "fields "+strings.Join(named, ", ")), groups, nil
}
