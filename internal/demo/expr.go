package demo

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// A tiny evaluator for the subset of Logs Insights filter expressions plumb
// generates and the example Saved Queries use: and/or/not, parentheses,
// comparisons, in [...], like /re/, ispresent(). It exists only for the demo
// backend; real queries run on AWS.

type tokKind int

const (
	tIdent tokKind = iota
	tString
	tNumber
	tRegex
	tOp
	tPunct
	tEOF
)

type token struct {
	kind tokKind
	text string
}

func tokenize(s string) ([]token, error) {
	var toks []token
	rs := []rune(s)
	for i := 0; i < len(rs); {
		r := rs[i]
		switch {
		case unicode.IsSpace(r):
			i++
		case r == '"' || r == '\'':
			j, str, err := readQuoted(rs, i)
			if err != nil {
				return nil, err
			}
			toks = append(toks, token{tString, str})
			i = j
		case r == '`':
			j := i + 1
			for j < len(rs) && rs[j] != '`' {
				j++
			}
			toks = append(toks, token{tIdent, string(rs[i+1 : j])})
			i = j + 1
		case r == '/' && len(toks) > 0 && toks[len(toks)-1].kind == tIdent && strings.EqualFold(toks[len(toks)-1].text, "like"):
			j, re := readRegex(rs, i)
			toks = append(toks, token{tRegex, re})
			i = j
		case strings.ContainsRune("=!<>", r):
			j := i + 1
			if j < len(rs) && (rs[j] == '=' || rs[j] == '~') {
				j++
			}
			toks = append(toks, token{tOp, string(rs[i:j])})
			i = j
		case strings.ContainsRune("()[],", r):
			toks = append(toks, token{tPunct, string(r)})
			i++
		case unicode.IsDigit(r) || (r == '-' && i+1 < len(rs) && unicode.IsDigit(rs[i+1])):
			j := i + 1
			for j < len(rs) && (unicode.IsDigit(rs[j]) || rs[j] == '.') {
				j++
			}
			toks = append(toks, token{tNumber, string(rs[i:j])})
			i = j
		default:
			j := i
			for j < len(rs) && (unicode.IsLetter(rs[j]) || unicode.IsDigit(rs[j]) || strings.ContainsRune("_.@-*", rs[j])) {
				j++
			}
			if j == i {
				return nil, fmt.Errorf("unexpected %q", r)
			}
			toks = append(toks, token{tIdent, string(rs[i:j])})
			i = j
		}
	}
	return append(toks, token{kind: tEOF}), nil
}

func readQuoted(rs []rune, i int) (int, string, error) {
	q := rs[i]
	var b strings.Builder
	for j := i + 1; j < len(rs); j++ {
		if rs[j] == '\\' && j+1 < len(rs) {
			j++
			b.WriteRune(rs[j])
			continue
		}
		if rs[j] == q {
			return j + 1, b.String(), nil
		}
		b.WriteRune(rs[j])
	}
	return 0, "", fmt.Errorf("unterminated string")
}

func readRegex(rs []rune, i int) (int, string) {
	var b strings.Builder
	j := i + 1
	for ; j < len(rs) && rs[j] != '/'; j++ {
		if rs[j] == '\\' && j+1 < len(rs) {
			b.WriteRune(rs[j])
			j++
		}
		b.WriteRune(rs[j])
	}
	return j + 1, b.String()
}

// Expr is a compiled boolean expression.
type Expr func(rec Record) bool

type parser struct {
	toks []token
	pos  int
}

// ParseExpr compiles a filter expression.
func ParseExpr(s string) (Expr, error) {
	toks, err := tokenize(s)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks}
	e, err := p.or()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tEOF {
		return nil, fmt.Errorf("unexpected %q", p.peek().text)
	}
	return e, nil
}

func (p *parser) peek() token { return p.toks[p.pos] }
func (p *parser) next() token {
	t := p.toks[p.pos]
	if t.kind != tEOF {
		p.pos++
	}
	return t
}

func (p *parser) keyword(k string) bool {
	t := p.peek()
	if t.kind == tIdent && strings.EqualFold(t.text, k) {
		p.pos++
		return true
	}
	return false
}

func (p *parser) or() (Expr, error) {
	left, err := p.and()
	if err != nil {
		return nil, err
	}
	for p.keyword("or") {
		right, err := p.and()
		if err != nil {
			return nil, err
		}
		l := left
		left = func(r Record) bool { return l(r) || right(r) }
	}
	return left, nil
}

func (p *parser) and() (Expr, error) {
	left, err := p.unary()
	if err != nil {
		return nil, err
	}
	for p.keyword("and") {
		right, err := p.unary()
		if err != nil {
			return nil, err
		}
		l := left
		left = func(r Record) bool { return l(r) && right(r) }
	}
	return left, nil
}

func (p *parser) unary() (Expr, error) {
	if p.keyword("not") {
		e, err := p.unary()
		if err != nil {
			return nil, err
		}
		return func(r Record) bool { return !e(r) }, nil
	}
	return p.primary()
}

func (p *parser) primary() (Expr, error) {
	t := p.next()
	if t.kind == tPunct && t.text == "(" {
		e, err := p.or()
		if err != nil {
			return nil, err
		}
		if p.next().text != ")" {
			return nil, fmt.Errorf("missing )")
		}
		return e, nil
	}
	if t.kind != tIdent {
		return nil, fmt.Errorf("unexpected %q", t.text)
	}
	if strings.EqualFold(t.text, "ispresent") {
		if p.next().text != "(" {
			return nil, fmt.Errorf("ispresent needs (")
		}
		path := p.next().text
		if p.next().text != ")" {
			return nil, fmt.Errorf("ispresent needs )")
		}
		return func(r Record) bool { v, ok := r.Get(path); return ok && v != nil }, nil
	}
	return p.comparison(t.text)
}

func (p *parser) comparison(path string) (Expr, error) {
	negate := p.keyword("not")
	switch {
	case p.keyword("in"):
		vals, err := p.list()
		if err != nil {
			return nil, err
		}
		return withNegation(negate, func(r Record) bool {
			v, ok := r.Get(path)
			if !ok {
				return false
			}
			for _, want := range vals {
				if compare(v, want) == 0 {
					return true
				}
			}
			return false
		}), nil
	case p.keyword("like"):
		t := p.next()
		pattern := t.text
		if t.kind == tString {
			pattern = regexp.QuoteMeta(pattern)
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return nil, err
		}
		return withNegation(negate, func(r Record) bool {
			v, ok := r.Get(path)
			return ok && re.MatchString(stringOf(v))
		}), nil
	}
	op := p.next()
	if op.kind != tOp {
		return nil, fmt.Errorf("expected operator after %s, got %q", path, op.text)
	}
	lit := p.next()
	if lit.kind != tString && lit.kind != tNumber && lit.kind != tIdent {
		return nil, fmt.Errorf("expected a value after %s %s", path, op.text)
	}
	want := literalValue(lit)
	return func(r Record) bool {
		v, ok := r.Get(path)
		if !ok {
			return false
		}
		c := compare(v, want)
		switch op.text {
		case "=":
			return c == 0
		case "!=":
			return c != 0
		case ">":
			return c > 0
		case ">=":
			return c >= 0
		case "<":
			return c < 0
		case "<=":
			return c <= 0
		}
		return false
	}, nil
}

func withNegation(neg bool, e Expr) Expr {
	if !neg {
		return e
	}
	return func(r Record) bool { return !e(r) }
}

func (p *parser) list() ([]any, error) {
	if p.next().text != "[" {
		return nil, fmt.Errorf("expected [")
	}
	var vals []any
	for {
		t := p.next()
		if t.kind == tEOF {
			return nil, fmt.Errorf("missing ]")
		}
		if t.text == "]" {
			return vals, nil
		}
		if t.text == "," {
			continue
		}
		vals = append(vals, literalValue(t))
	}
}

func literalValue(t token) any {
	if t.kind == tNumber {
		f, _ := strconv.ParseFloat(t.text, 64)
		return f
	}
	return t.text
}

// compare orders a and b numerically when both are numbers, else as strings.
// Like Insights, a numeric string compares equal to the same number.
func compare(a, b any) int {
	af, aok := numberOf(a)
	bf, bok := numberOf(b)
	if aok && bok {
		switch {
		case af < bf:
			return -1
		case af > bf:
			return 1
		}
		return 0
	}
	return strings.Compare(stringOf(a), stringOf(b))
}

func numberOf(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	case string:
		f, err := strconv.ParseFloat(t, 64)
		return f, err == nil
	}
	return 0, false
}

func stringOf(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprint(t)
	}
}
