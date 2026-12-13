package query

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/fields"
)

// DefaultEntriesQuery lists raw entries, newest first.
const DefaultEntriesQuery = "sort @timestamp desc"

// Internal field names plumb adds to generated queries.
const (
	RequestIDAlias = "plumb_request_id"
	LastSeenAlias  = "plumb_last_seen"
	CountAlias     = "count"
)

// alwaysTrue stands in for an optional, unset Canonical Field param.
const alwaysTrue = "ispresent(@timestamp)"

// Input is everything needed to compile one query.
type Input struct {
	// Text is the Saved Query (or ad-hoc) Insights text with placeholders.
	Text string `json:"text"`
	// Params declares the placeholders; ParamValues holds the user's values.
	Params      []config.Param    `json:"params,omitempty"`
	ParamValues map[string]string `json:"paramValues,omitempty"`
	// Sources restricts entries to these Log Sources (empty = all).
	Sources []string `json:"sources,omitempty"`
	// Filters are the Drill-down conditions accumulated along the Trail.
	Filters []fields.Filter `json:"filters,omitempty"`
}

// Compiler compiles Inputs against a team config.
type Compiler struct {
	cfg    *config.Config
	fields *fields.Compiler
}

// NewCompiler returns a query Compiler for cfg.
func NewCompiler(cfg *config.Config) *Compiler {
	return &Compiler{cfg: cfg, fields: fields.NewCompiler(cfg)}
}

// Compile returns the final Insights query for in.
func (c *Compiler) Compile(in Input) (string, error) {
	prefix, err := c.contextCommands(in)
	if err != nil {
		return "", err
	}
	body, err := c.substitute(in)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(body) == "" {
		body = DefaultEntriesQuery
	}
	return JoinPipeline(append(prefix, SplitPipeline(body)...)), nil
}

// Histogram returns a query counting the entries in selected by in, in
// buckets of bin. Aggregations and presentational commands are dropped.
func (c *Compiler) Histogram(in Input, bin time.Duration) (string, error) {
	cmds, err := c.selectingCommands(in)
	if err != nil {
		return "", err
	}
	cmds = append(cmds, fmt.Sprintf("stats count(*) as %s by bin(%s)", CountAlias, FormatBin(bin)))
	return JoinPipeline(cmds), nil
}

// Entries returns a query listing the raw entries behind in (used to drill
// from an aggregated row into its entries).
func (c *Compiler) Entries(in Input) (string, error) {
	cmds, err := c.selectingCommands(in)
	if err != nil {
		return "", err
	}
	return JoinPipeline(append(cmds, DefaultEntriesQuery)), nil
}

// RequestSet returns a query listing the distinct request ids of the
// entries selected by in, most recently seen first (see docs/adr/0003).
func (c *Compiler) RequestSet(in Input, requestIDField string) (string, error) {
	paths := c.fields.Paths(requestIDField, nil)
	if len(paths) == 0 {
		return "", fmt.Errorf("canonical field %q has no paths", requestIDField)
	}
	cmds, err := c.selectingCommands(in)
	if err != nil {
		return "", err
	}
	quoted := make([]string, len(paths))
	for i, p := range paths {
		quoted[i] = fields.QuotePath(p)
	}
	var idExpr string
	if len(quoted) == 1 {
		idExpr = quoted[0]
	} else {
		idExpr = "coalesce(" + strings.Join(quoted, ", ") + ")"
	}
	cmds = append(cmds,
		fmt.Sprintf("fields %s as %s", idExpr, RequestIDAlias),
		fmt.Sprintf("filter ispresent(%s)", RequestIDAlias),
		fmt.Sprintf("stats max(@timestamp) as %s by %s", LastSeenAlias, RequestIDAlias),
		fmt.Sprintf("sort %s desc", LastSeenAlias),
	)
	return JoinPipeline(cmds), nil
}

// selectingCommands is the context plus the body's filtering prefix.
func (c *Compiler) selectingCommands(in Input) ([]string, error) {
	prefix, err := c.contextCommands(in)
	if err != nil {
		return nil, err
	}
	body, err := c.substitute(in)
	if err != nil {
		return nil, err
	}
	return append(prefix, FilteringPrefix(body)...), nil
}

func (c *Compiler) contextCommands(in Input) ([]string, error) {
	var cmds []string
	srcExpr, err := c.fields.SourceExpression(in.Sources)
	if err != nil {
		return nil, err
	}
	if srcExpr != "" {
		cmds = append(cmds, "filter "+srcExpr)
	}
	for _, f := range in.Filters {
		cond, err := c.fields.Condition(f, in.Sources)
		if err != nil {
			return nil, fmt.Errorf("filter on %s: %w", f.Field, err)
		}
		cmds = append(cmds, "filter "+cond)
	}
	return cmds, nil
}

func (c *Compiler) substitute(in Input) (string, error) {
	decls := make(map[string]config.Param, len(in.Params))
	for _, p := range in.Params {
		decls[p.Name] = p
	}
	var errs []error
	out := config.ReplacePlaceholders(in.Text, func(name string) string {
		expr, err := c.paramExpr(decls, name, in)
		if err != nil {
			errs = append(errs, err)
		}
		return expr
	})
	return out, errors.Join(errs...)
}

func (c *Compiler) paramExpr(decls map[string]config.Param, name string, in Input) (string, error) {
	p, ok := decls[name]
	if !ok {
		return "", fmt.Errorf("placeholder {{%s}} has no matching param", name)
	}
	value := strings.TrimSpace(in.ParamValues[name])
	if value == "" {
		value = p.Default
	}
	if value == "" {
		if p.Field != "" && !p.Required {
			return alwaysTrue, nil
		}
		return "", fmt.Errorf("param %q needs a value", name)
	}
	if p.Field != "" {
		cond, err := c.fields.Condition(fields.Filter{Field: p.Field, Op: fields.OpEq, Values: []string{value}}, in.Sources)
		if err != nil {
			return "", fmt.Errorf("param %q: %w", name, err)
		}
		return cond, nil
	}
	lit, err := fields.Literal(p.Type, p.Values, value)
	if err != nil {
		return "", fmt.Errorf("param %q: %w", name, err)
	}
	return lit, nil
}
