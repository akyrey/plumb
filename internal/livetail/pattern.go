// Package livetail streams new Log Entries with StartLiveTail, translating a
// Trail step's structured filters into a CloudWatch JSON filter pattern.
package livetail

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/fields"
)

// MaxPatternLength is the CloudWatch limit for a filter pattern.
const MaxPatternLength = 1024

// Translation is the filter pattern plus what could not be carried over.
type Translation struct {
	Pattern string   `json:"pattern"`
	Dropped []string `json:"dropped"`
}

var selectorSegRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// selector turns "ctx.request_id" / "a.0" into "$.ctx.request_id" /
// "$.a[0]". Segments with characters JSON selectors cannot express (such
// as '-') make the path untranslatable.
func selector(path string) (string, bool) {
	var b strings.Builder
	b.WriteString("$")
	for _, seg := range strings.Split(path, ".") {
		if n, err := strconv.Atoi(seg); err == nil && n >= 0 {
			fmt.Fprintf(&b, "[%d]", n)
			continue
		}
		if !selectorSegRE.MatchString(seg) {
			return "", false
		}
		b.WriteString("." + seg)
	}
	return b.String(), true
}

func quote(v string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v) + `"`
}

// Translator converts structured filters into filter patterns.
type Translator struct {
	cfg *config.Config
	fc  *fields.Compiler
}

// NewTranslator returns a Translator for cfg.
func NewTranslator(cfg *config.Config) *Translator {
	return &Translator{cfg: cfg, fc: fields.NewCompiler(cfg)}
}

// Translate builds a pattern for the given sources and filters. bodyHasFilters
// signals that the step's query text filters entries in ways Live Tail
// cannot reproduce.
func (t *Translator) Translate(sources []string, filters []fields.Filter, bodyHasFilters bool) Translation {
	var terms, dropped []string
	if term, ok := t.sourceTerm(sources); ok {
		if term != "" {
			terms = append(terms, term)
		}
	} else {
		dropped = append(dropped, "Log Source restriction ("+strings.Join(sources, ", ")+")")
	}
	for _, f := range filters {
		term, err := t.filterTerm(f, sources)
		if err != nil {
			dropped = append(dropped, describe(f)+": "+err.Error())
			continue
		}
		terms = append(terms, term)
	}
	if bodyHasFilters {
		dropped = append(dropped, "conditions written in the query text")
	}
	for len(terms) > 0 && len(render(terms)) > MaxPatternLength {
		dropped = append(dropped, "a filter too long for Live Tail (pattern limit is 1024 characters)")
		terms = terms[:len(terms)-1]
	}
	return Translation{Pattern: render(terms), Dropped: dropped}
}

func render(terms []string) string {
	if len(terms) == 0 {
		return ""
	}
	return "{ " + strings.Join(terms, " && ") + " }"
}

func describe(f fields.Filter) string {
	op := map[string]string{fields.OpEq: "=", fields.OpNeq: "!=", fields.OpIn: "in", fields.OpAbsent: "is empty"}[f.Op]
	vals := strings.Join(f.Values, ", ")
	if len(vals) > 40 {
		vals = fmt.Sprintf("%d values", len(f.Values))
	}
	return fmt.Sprintf("%s %s %s", f.Field, op, vals)
}

// sourceTerm returns ("", true) when no restriction is needed and
// (_, false) when some selected source's rule is not expressible.
func (t *Translator) sourceTerm(sources []string) (string, bool) {
	if len(sources) == 0 || len(sources) == len(t.cfg.LogSources) {
		return "", true
	}
	var alts []string
	for _, name := range sources {
		src, ok := t.cfg.Source(name)
		if !ok || len(src.Match.Present) > 0 || len(src.Match.Regex) > 0 {
			return "", false
		}
		var conds []string
		for _, k := range sortedKeys(src.Match.Equals) {
			sel, ok := selector(k)
			if !ok {
				return "", false
			}
			conds = append(conds, sel+" = "+quote(src.Match.Equals[k]))
		}
		for _, k := range sortedKeys(src.Match.Prefix) {
			sel, ok := selector(k)
			if !ok {
				return "", false
			}
			conds = append(conds, sel+" = "+quote(src.Match.Prefix[k]+"*"))
		}
		alts = append(alts, "("+strings.Join(conds, " && ")+")")
	}
	return "(" + strings.Join(alts, " || ") + ")", true
}

type pathType struct {
	path string
	typ  string
}

func (t *Translator) filterTerm(f fields.Filter, sources []string) (string, error) {
	if f.Op == fields.OpAbsent {
		return "", fmt.Errorf("\"field is empty\" cannot be expressed in a filter pattern")
	}
	if len(f.Values) == 0 {
		return "", fmt.Errorf("no value")
	}
	if f.Raw {
		return terms([]pathType{{f.Field, ""}}, f)
	}
	field, ok := t.cfg.CanonicalFields[f.Field]
	if !ok {
		return "", fmt.Errorf("unknown field")
	}
	if len(field.Composite) > 0 {
		return t.compositeTerm(f, field, sources)
	}
	var pts []pathType
	for _, p := range t.fc.Paths(f.Field, sources) {
		pts = append(pts, pathType{p, field.Type})
	}
	if len(pts) == 0 {
		return "", fields.ErrNotInSources
	}
	return terms(pts, f)
}

func (t *Translator) compositeTerm(f fields.Filter, field config.CanonicalField, sources []string) (string, error) {
	if f.Op == fields.OpIn || len(f.Values) != 1 {
		return "", fmt.Errorf("composite fields support only = and !=")
	}
	parts := strings.SplitN(f.Values[0], " ", len(field.Composite))
	if len(parts) != len(field.Composite) {
		return "", fmt.Errorf("value must have %d parts", len(field.Composite))
	}
	var conds []string
	for i, name := range field.Composite {
		term, err := t.filterTerm(fields.Filter{Field: name, Op: fields.OpEq, Values: []string{parts[i]}}, sources)
		if err != nil {
			return "", err
		}
		conds = append(conds, term)
	}
	joined := "(" + strings.Join(conds, " && ") + ")"
	if f.Op == fields.OpNeq {
		return "", fmt.Errorf("excluding a composite value is not supported in Live Tail")
	}
	return joined, nil
}

// terms renders "any path equals any value" (eq/in) or "no path equals any
// value" (neq). Paths that selectors cannot express are skipped; if none
// remain the filter is dropped.
func terms(pts []pathType, f fields.Filter) (string, error) {
	var alts []string
	for _, pt := range pts {
		sel, ok := selector(pt.path)
		if !ok {
			continue
		}
		for _, v := range f.Values {
			for _, lit := range literals(pt.typ, v) {
				cmp := " = "
				if f.Op == fields.OpNeq {
					cmp = " != "
				}
				alts = append(alts, sel+cmp+lit)
			}
		}
	}
	if len(alts) == 0 {
		return "", fmt.Errorf("its paths cannot be expressed in a filter pattern")
	}
	join := " || "
	if f.Op == fields.OpNeq {
		join = " && "
	}
	return "(" + strings.Join(alts, join) + ")", nil
}

// literals mirrors fields.Literal: ints match numbers and numeric strings,
// untyped (raw) values are numbers when they look numeric.
func literals(typ, v string) []string {
	switch {
	case typ == config.TypeInt && fields.IsPlainNumber(v):
		return []string{v, quote(v)}
	case typ == "" && fields.IsPlainNumber(v):
		return []string{v}
	default:
		return []string{quote(v)}
	}
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
