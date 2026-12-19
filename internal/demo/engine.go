package demo

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/akyrey/plumb/internal/fields"
	"github.com/akyrey/plumb/internal/query"
)

// Record is one log event: its parsed JSON plus computed fields.
type Record struct {
	JSON     map[string]any
	Computed map[string]any
}

// Get resolves a field: computed fields first, then JSON paths.
func (r Record) Get(path string) (any, bool) {
	if v, ok := r.Computed[path]; ok {
		return v, true
	}
	if r.JSON == nil {
		return nil, false
	}
	return fields.Lookup(r.JSON, path)
}

func (r Record) with(name string, v any) Record {
	c := make(map[string]any, len(r.Computed)+1)
	for k, val := range r.Computed {
		c[k] = val
	}
	c[name] = v
	return Record{JSON: r.JSON, Computed: c}
}

// insightsTime is the timestamp layout Insights returns.
const insightsTime = "2006-01-02 15:04:05.000"

// output is an ordered result row.
type output struct {
	keys []string
	vals map[string]string
}

// Execute runs a (subset of) Insights query over records.
func Execute(q string, recs []Record, limit int) ([]output, error) {
	projected := false
	var projection []string
	var rows []output
	aggregated := false
	for _, cmd := range query.SplitPipeline(q) {
		name := query.CommandName(cmd)
		body := strings.TrimSpace(cmd[len(name):])
		switch name {
		case "filter":
			expr, err := ParseExpr(body)
			if err != nil {
				return nil, fmt.Errorf("filter %q: %w", body, err)
			}
			if aggregated {
				rows = filterRows(rows, expr)
				continue
			}
			recs = keep(recs, expr)
		case "fields", "display":
			var err error
			recs, projection, err = applyFields(recs, body)
			if err != nil {
				return nil, err
			}
			projected = projected || len(projection) > 0
		case "stats":
			var err error
			rows, err = stats(recs, body)
			if err != nil {
				return nil, err
			}
			aggregated = true
		case "pattern":
			var err error
			rows, err = patterns(recs, body)
			if err != nil {
				return nil, err
			}
			aggregated = true
		case "sort":
			if aggregated {
				sortRows(rows, body)
			} else {
				sortRecords(recs, body)
			}
		case "limit":
			n, _ := strconv.Atoi(body)
			if aggregated && n < len(rows) {
				rows = rows[:n]
			} else if !aggregated && n < len(recs) {
				recs = recs[:n]
			}
		case "parse", "dedup":
			// not needed for the demo data
		default:
			return nil, fmt.Errorf("demo engine does not support %q", name)
		}
	}
	if !aggregated {
		rows = recordRows(recs, projected, projection)
	}
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, nil
}

func keep(recs []Record, e Expr) []Record {
	out := make([]Record, 0, len(recs))
	for _, r := range recs {
		if e(r) {
			out = append(out, r)
		}
	}
	return out
}

func filterRows(rows []output, e Expr) []output {
	var out []output
	for _, row := range rows {
		comp := map[string]any{}
		for k, v := range row.vals {
			comp[k] = v
		}
		if e(Record{Computed: comp}) {
			out = append(out, row)
		}
	}
	return out
}

var asRE = regexp.MustCompile(`(?i)^(.*?)\s+as\s+([A-Za-z_@][\w.]*)$`)

func applyFields(recs []Record, body string) ([]Record, []string, error) {
	var names []string
	type computed struct {
		name string
		eval func(Record) any
	}
	var comps []computed
	for _, item := range splitTopLevel(body) {
		if m := asRE.FindStringSubmatch(item); m != nil {
			eval, err := valueExpr(strings.TrimSpace(m[1]))
			if err != nil {
				return nil, nil, err
			}
			comps = append(comps, computed{m[2], eval})
			names = append(names, m[2])
			continue
		}
		names = append(names, strings.Trim(item, "`"))
	}
	out := make([]Record, len(recs))
	for i, r := range recs {
		for _, c := range comps {
			r = r.with(c.name, c.eval(r))
		}
		out[i] = r
	}
	return out, names, nil
}

var coalesceRE = regexp.MustCompile(`(?i)^coalesce\((.*)\)$`)

func valueExpr(expr string) (func(Record) any, error) {
	if m := coalesceRE.FindStringSubmatch(expr); m != nil {
		parts := splitTopLevel(m[1])
		return func(r Record) any {
			for _, p := range parts {
				if v, ok := r.Get(strings.Trim(p, "`")); ok && v != nil && v != "" {
					return v
				}
			}
			return nil
		}, nil
	}
	path := strings.Trim(expr, "`")
	return func(r Record) any { v, _ := r.Get(path); return v }, nil
}

func recordRows(recs []Record, projected bool, projection []string) []output {
	cols := []string{"@timestamp", "@message", "@logStream", "@log"}
	if projected {
		cols = projection
	}
	rows := make([]output, 0, len(recs))
	for _, r := range recs {
		o := output{vals: map[string]string{}}
		for _, c := range cols {
			v, ok := r.Get(c)
			if !ok {
				continue
			}
			o.keys = append(o.keys, c)
			o.vals[c] = renderValue(v)
		}
		rows = append(rows, o)
	}
	return rows
}

func renderValue(v any) string {
	switch t := v.(type) {
	case time.Time:
		return t.UTC().Format(insightsTime)
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1e15 {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', 3, 64)
	default:
		return fields.Stringify(v)
	}
}

// ---------------------------------------------------------------- stats

var (
	byRE  = regexp.MustCompile(`(?i)^(.*?)\s+by\s+(.*)$`)
	aggRE = regexp.MustCompile(`(?i)^(count|count_distinct|sum|avg|min|max|pct)\((.*)\)$`)
	binRE = regexp.MustCompile(`(?i)^bin\((\d+)([smhd])\)$`)
)

type aggSpec struct {
	name, fn string
	args     []string
}

func stats(recs []Record, body string) ([]output, error) {
	aggPart, byPart := body, ""
	if m := byRE.FindStringSubmatch(body); m != nil {
		aggPart, byPart = m[1], m[2]
	}
	var aggs []aggSpec
	for _, item := range splitTopLevel(aggPart) {
		expr, name := item, item
		if m := asRE.FindStringSubmatch(item); m != nil {
			expr, name = strings.TrimSpace(m[1]), m[2]
		}
		m := aggRE.FindStringSubmatch(expr)
		if m == nil {
			return nil, fmt.Errorf("unsupported aggregation %q", expr)
		}
		aggs = append(aggs, aggSpec{name: name, fn: strings.ToLower(m[1]), args: splitTopLevel(m[2])})
	}
	var groups []string
	if byPart != "" {
		groups = splitTopLevel(byPart)
	}
	type bucket struct {
		key  []string
		recs []Record
	}
	buckets := map[string]*bucket{}
	var order []string
	for _, r := range recs {
		key := make([]string, len(groups))
		for i, g := range groups {
			key[i] = groupValue(r, g)
		}
		k := strings.Join(key, "\x00")
		b, ok := buckets[k]
		if !ok {
			b = &bucket{key: key}
			buckets[k] = b
			order = append(order, k)
		}
		b.recs = append(b.recs, r)
	}
	rows := make([]output, 0, len(order))
	for _, k := range order {
		b := buckets[k]
		o := output{vals: map[string]string{}}
		for i, g := range groups {
			col := groupColumn(g)
			o.keys = append(o.keys, col)
			o.vals[col] = b.key[i]
		}
		for _, a := range aggs {
			o.keys = append(o.keys, a.name)
			o.vals[a.name] = renderValue(aggregate(a, b.recs))
		}
		rows = append(rows, o)
	}
	return rows, nil
}

func groupColumn(g string) string {
	if m := asRE.FindStringSubmatch(g); m != nil {
		return m[2]
	}
	return strings.Trim(g, "`")
}

func groupValue(r Record, g string) string {
	if m := binRE.FindStringSubmatch(strings.TrimSpace(g)); m != nil {
		n, _ := strconv.Atoi(m[1])
		unit := map[string]time.Duration{"s": time.Second, "m": time.Minute, "h": time.Hour, "d": 24 * time.Hour}[m[2]]
		ts, _ := r.Get("@timestamp")
		t, _ := ts.(time.Time)
		return t.Truncate(time.Duration(n) * unit).UTC().Format(insightsTime)
	}
	v, _ := r.Get(strings.Trim(g, "`"))
	return renderValue(v)
}

// comparisonRE spots an aggregation argument that is a condition, such as
// sum(status >= 500): Insights counts it as 1 when true, 0 otherwise.
var comparisonRE = regexp.MustCompile(`[<>=]`)

func aggregate(a aggSpec, recs []Record) any {
	if a.fn == "sum" && len(a.args) == 1 && comparisonRE.MatchString(a.args[0]) {
		return countTrue(a.args[0], recs)
	}
	var nums []float64
	distinct := map[string]bool{}
	field := ""
	if len(a.args) > 0 {
		field = strings.Trim(a.args[0], "`")
	}
	present := 0
	for _, r := range recs {
		if field == "*" || field == "" {
			present++
			continue
		}
		v, ok := r.Get(field)
		if !ok || v == nil {
			continue
		}
		present++
		distinct[stringOf(v)] = true
		if f, ok := numberOf(v); ok {
			nums = append(nums, f)
		}
	}
	switch a.fn {
	case "count":
		return float64(present)
	case "count_distinct":
		return float64(len(distinct))
	case "sum":
		return sum(nums)
	case "avg":
		if len(nums) == 0 {
			return nil
		}
		return sum(nums) / float64(len(nums))
	case "min", "max":
		if t, ok := timeExtreme(a.fn, field, recs); ok {
			return t
		}
		if len(nums) == 0 {
			return nil
		}
		sort.Float64s(nums)
		if a.fn == "min" {
			return nums[0]
		}
		return nums[len(nums)-1]
	case "pct":
		if len(nums) == 0 || len(a.args) < 2 {
			return nil
		}
		p, _ := strconv.ParseFloat(strings.TrimSpace(a.args[1]), 64)
		sort.Float64s(nums)
		return nums[int(math.Min(float64(len(nums)-1), math.Floor(p/100*float64(len(nums)))))]
	}
	return nil
}

// timeExtreme is min or max of a time field such as @timestamp.
func timeExtreme(fn, field string, recs []Record) (time.Time, bool) {
	var out time.Time
	found := false
	for _, r := range recs {
		v, _ := r.Get(field)
		t, ok := v.(time.Time)
		if !ok {
			continue
		}
		if !found || (fn == "max" && t.After(out)) || (fn == "min" && t.Before(out)) {
			out, found = t, true
		}
	}
	return out, found
}

func countTrue(cond string, recs []Record) any {
	e, err := ParseExpr(cond)
	if err != nil {
		return nil
	}
	return float64(len(keep(recs, e)))
}

func sum(nums []float64) float64 {
	t := 0.0
	for _, n := range nums {
		t += n
	}
	return t
}

func sortSpec(body string) (string, bool) {
	parts := strings.Fields(body)
	if len(parts) == 0 {
		return "", false
	}
	desc := len(parts) > 1 && strings.EqualFold(parts[1], "desc")
	return strings.Trim(strings.TrimSuffix(parts[0], ","), "`"), desc
}

func sortRows(rows []output, body string) {
	key, desc := sortSpec(body)
	sort.SliceStable(rows, func(i, j int) bool {
		c := compare(rows[i].vals[key], rows[j].vals[key])
		if desc {
			return c > 0
		}
		return c < 0
	})
}

func sortRecords(recs []Record, body string) {
	key, desc := sortSpec(body)
	sort.SliceStable(recs, func(i, j int) bool {
		a, _ := recs[i].Get(key)
		b, _ := recs[j].Get(key)
		var c int
		if ta, ok := a.(time.Time); ok {
			tb, _ := b.(time.Time)
			c = ta.Compare(tb)
		} else {
			c = compare(a, b)
		}
		if desc {
			return c > 0
		}
		return c < 0
	})
}

func splitTopLevel(s string) []string {
	var out []string
	depth := 0
	var quote rune
	var cur strings.Builder
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'' || r == '`':
			quote = r
		case r == '(' || r == '[':
			depth++
		case r == ')' || r == ']':
			depth--
		case r == ',' && depth == 0:
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteRune(r)
	}
	if t := strings.TrimSpace(cur.String()); t != "" {
		out = append(out, t)
	}
	return out
}
