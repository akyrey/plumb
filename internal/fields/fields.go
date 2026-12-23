// Package fields turns Log Source rules and Canonical Fields into Logs
// Insights filter expressions, and classifies parsed Log Entries by source.
package fields

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/akyrey/plumb/internal/config"
)

// Filter operators.
const (
	OpEq  = "eq"
	OpNeq = "neq"
	OpIn  = "in"
	// OpAbsent matches entries where the field is missing (e.g. the empty
	// group of an aggregated result). It takes no values.
	OpAbsent = "absent"
)

// maxExactDigits bounds the digits of a number emitted bare: longer
// integers would lose precision as float64 inside Insights.
const maxExactDigits = 15

var plainNumberRE = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)

// IsPlainNumber reports whether a clicked value should be treated as a
// number: plain decimal notation only (no NaN, Inf, exponents, hex, leading
// zeros) and short enough to be exact. Shared with Live Tail (see D5).
func IsPlainNumber(s string) bool {
	if !plainNumberRE.MatchString(s) {
		return false
	}
	digits := strings.Count(s, "") - 1 - strings.Count(s, "-") - strings.Count(s, ".")
	return digits <= maxExactDigits
}

func validOp(op string) bool {
	return op == OpEq || op == OpNeq || op == OpIn || op == OpAbsent
}

// Filter is one structured condition added by a Drill-down, a param or a
// Request Set. Field is a Canonical Field name unless Raw is set, in which
// case it is a raw JSON path as Insights sees it.
type Filter struct {
	Field  string   `json:"field"`
	Raw    bool     `json:"raw,omitempty"`
	Op     string   `json:"op"`
	Values []string `json:"values"`
}

// ErrNotInSources means a Canonical Field has no path in any active source.
var ErrNotInSources = errors.New("field not available in the selected Log Sources")

// Compiler builds Insights expressions from a team config.
type Compiler struct {
	cfg *config.Config
}

// NewCompiler returns a Compiler for cfg.
func NewCompiler(cfg *config.Config) *Compiler {
	return &Compiler{cfg: cfg}
}

var simplePathRE = regexp.MustCompile(`^@?[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)*$`)

// QuotePath returns path ready for an Insights query, wrapping it in
// backticks when it contains characters such as '-'.
func QuotePath(path string) string {
	if simplePathRE.MatchString(path) {
		return path
	}
	return "`" + strings.ReplaceAll(path, "`", "") + "`"
}

// StringLiteral returns s as a double-quoted Insights string literal.
func StringLiteral(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + r.Replace(s) + `"`
}

// Literal renders value as an Insights literal of the given type.
func Literal(typ string, enumValues []string, value string) (string, error) {
	switch typ {
	case config.TypeInt:
		n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return "", fmt.Errorf("%q is not an integer", value)
		}
		return strconv.FormatInt(n, 10), nil
	case config.TypeEnum:
		if !slices.Contains(enumValues, value) {
			return "", fmt.Errorf("%q is not one of %s", value, strings.Join(enumValues, ", "))
		}
		return StringLiteral(value), nil
	default:
		return StringLiteral(value), nil
	}
}

// rawLiteral guesses the type of a value clicked in the results: numbers are
// emitted bare so numeric comparisons keep working (see DECISIONS D5).
func rawLiteral(value string) string {
	if IsPlainNumber(value) {
		return value
	}
	return StringLiteral(value)
}

// Condition renders f as one Insights boolean expression, restricted to the
// paths of the active sources (all sources when active is empty).
func (c *Compiler) Condition(f Filter, active []string) (string, error) {
	if !validOp(f.Op) {
		return "", fmt.Errorf("unknown operator %q", f.Op)
	}
	if f.Op == OpAbsent {
		return c.absentCondition(f, active)
	}
	if len(f.Values) == 0 {
		return "", fmt.Errorf("filter on %q has no value", f.Field)
	}
	if f.Raw {
		return rawCondition(f)
	}
	field, ok := c.cfg.CanonicalFields[f.Field]
	if !ok {
		return "", fmt.Errorf("unknown Canonical Field %q", f.Field)
	}
	if len(field.Composite) > 0 {
		return c.compositeCondition(f, field, active)
	}
	paths := c.activePaths(field, active)
	if len(paths) == 0 {
		return "", fmt.Errorf("%s: %w", f.Field, ErrNotInSources)
	}
	lits := make([]string, 0, len(f.Values))
	for _, v := range f.Values {
		lit, err := Literal(field.Type, field.Values, v)
		if err != nil {
			return "", fmt.Errorf("%s: %w", f.Field, err)
		}
		lits = append(lits, lit)
		if field.Type == config.TypeInt {
			// Some producers write numeric IDs as JSON strings (e.g. accountId
			// "35"); match both forms (see DECISIONS D6).
			lits = append(lits, StringLiteral(lit))
		}
	}
	op := f.Op
	if op != OpIn && len(lits) > 1 {
		return combineEqAny(op, paths, lits), nil
	}
	return combine(op, paths, lits)
}

// absentCondition matches entries where none of the field's paths exist.
func (c *Compiler) absentCondition(f Filter, active []string) (string, error) {
	var paths []string
	switch {
	case f.Raw:
		paths = []string{f.Field}
	default:
		field, ok := c.cfg.CanonicalFields[f.Field]
		if !ok {
			return "", fmt.Errorf("unknown Canonical Field %q", f.Field)
		}
		if len(field.Composite) > 0 {
			return "", fmt.Errorf("%s: composite fields cannot be tested for absence", f.Field)
		}
		paths = c.activePaths(field, active)
		if len(paths) == 0 {
			return "", fmt.Errorf("%s: %w", f.Field, ErrNotInSources)
		}
	}
	alts := make([]string, len(paths))
	for i, p := range paths {
		alts[i] = "ispresent(" + QuotePath(p) + ")"
	}
	return "not (" + strings.Join(alts, " or ") + ")", nil
}

func rawCondition(f Filter) (string, error) {
	lits := make([]string, 0, len(f.Values))
	for _, v := range f.Values {
		lits = append(lits, rawLiteral(v))
	}
	return combine(f.Op, []string{f.Field}, lits)
}

func (c *Compiler) compositeCondition(f Filter, field config.CanonicalField, active []string) (string, error) {
	if f.Op == OpIn || len(f.Values) != 1 {
		return "", fmt.Errorf("%s: composite fields support only = and != with one value", f.Field)
	}
	parts := strings.SplitN(f.Values[0], " ", len(field.Composite))
	if len(parts) != len(field.Composite) {
		return "", fmt.Errorf("%s: value %q must have %d space-separated parts (%s)", f.Field, f.Values[0], len(field.Composite), strings.Join(field.Composite, ", "))
	}
	conds := make([]string, 0, len(parts))
	for i, name := range field.Composite {
		cond, err := c.Condition(Filter{Field: name, Op: OpEq, Values: []string{parts[i]}}, active)
		if err != nil {
			return "", err
		}
		conds = append(conds, cond)
	}
	joined := "(" + strings.Join(conds, " and ") + ")"
	if f.Op == OpNeq {
		return "not " + joined, nil
	}
	return joined, nil
}

func combine(op string, paths, lits []string) (string, error) {
	alts := make([]string, 0, len(paths))
	for _, p := range paths {
		qp := QuotePath(p)
		switch op {
		case OpEq, OpNeq:
			if len(lits) != 1 {
				return "", fmt.Errorf("operator %s takes exactly one value", op)
			}
			alts = append(alts, qp+" = "+lits[0])
		case OpIn:
			alts = append(alts, qp+" in ["+strings.Join(lits, ", ")+"]")
		default:
			return "", fmt.Errorf("unknown operator %q", op)
		}
	}
	expr := "(" + strings.Join(alts, " or ") + ")"
	if op == OpNeq {
		return "not " + expr, nil
	}
	return expr, nil
}

// combineEqAny renders "any path equals any literal" (or its negation).
func combineEqAny(op string, paths, lits []string) string {
	var alts []string
	for _, p := range paths {
		for _, l := range lits {
			alts = append(alts, QuotePath(p)+" = "+l)
		}
	}
	expr := "(" + strings.Join(alts, " or ") + ")"
	if op == OpNeq {
		return "not " + expr
	}
	return expr
}

// activePaths returns the field's paths for the active sources, ordered by
// source declaration order and de-duplicated.
func (c *Compiler) activePaths(field config.CanonicalField, active []string) []string {
	var paths []string
	for _, src := range c.cfg.SourceNames() {
		if len(active) > 0 && !slices.Contains(active, src) {
			continue
		}
		if p, ok := field.Paths[src]; ok && !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}
	return paths
}

// Paths returns every path of a Canonical Field restricted to active sources.
func (c *Compiler) Paths(name string, active []string) []string {
	return c.activePaths(c.cfg.CanonicalFields[name], active)
}

// SourceExpression returns the Insights condition selecting entries of the
// given sources, or "" when no restriction is needed.
func (c *Compiler) SourceExpression(sources []string) (string, error) {
	if len(sources) == 0 {
		return "", nil
	}
	var alts []string
	for _, name := range sources {
		src, ok := c.cfg.Source(name)
		if !ok {
			return "", fmt.Errorf("unknown Log Source %q", name)
		}
		alts = append(alts, "("+MatchExpression(src.Match)+")")
	}
	return strings.Join(alts, " or "), nil
}

// MatchExpression renders a Log Source style match as one Insights condition.
func MatchExpression(m config.Match) string {
	var conds []string
	for _, k := range sortedKeys(m.Equals) {
		conds = append(conds, QuotePath(k)+" = "+StringLiteral(m.Equals[k]))
	}
	for _, k := range sortedKeys(m.Prefix) {
		conds = append(conds, QuotePath(k)+" like /^"+regexEscape(m.Prefix[k])+"/")
	}
	for _, k := range sortedKeys(m.Regex) {
		conds = append(conds, QuotePath(k)+" like "+regexLiteral(m.Regex[k]))
	}
	for _, p := range m.Present {
		conds = append(conds, "ispresent("+QuotePath(p)+")")
	}
	return strings.Join(conds, " and ")
}

func regexEscape(s string) string {
	return strings.ReplaceAll(regexp.QuoteMeta(s), "/", `\/`)
}

// regexLiteral writes a regular expression as an Insights /…/ literal,
// escaping the slashes that would end it.
func regexLiteral(re string) string {
	var b strings.Builder
	b.WriteByte('/')
	escaped := false
	for _, r := range re {
		if r == '/' && !escaped {
			b.WriteByte('\\')
		}
		escaped = r == '\\' && !escaped
		b.WriteRune(r)
	}
	b.WriteByte('/')
	return b.String()
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
