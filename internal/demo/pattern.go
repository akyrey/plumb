package demo

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Output columns of the Insights pattern command (see DECISIONS D46).
const (
	colPattern  = "@pattern"
	colCount    = "@sampleCount"
	colRatio    = "@ratio"
	colSeverity = "@severityLabel"
	// patternToken stands for a variable part of a line.
	patternToken = "<*>"
)

// wordRE matches a word-like run (an id may hold dots, colons and dashes,
// but does not start with them); isVariable decides whether it is a value.
// The demo's stand-in for Insights' token inference.
var wordRE = regexp.MustCompile(`[A-Za-z0-9_][A-Za-z0-9_.:\-]*`)

// minDigitsForID is how many digits make a word starting with a letter an
// id ("req_8f2c91"), rather than a name such as api.v1.orders.store.
const minDigitsForID = 3

// isVariable reports whether a word is a value: a number,
// duration, UUID or other id.
func isVariable(word string) bool {
	word = strings.TrimLeft(word, "_")
	if word != "" && word[0] >= '0' && word[0] <= '9' {
		return true
	}
	digits := 0
	for _, r := range word {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	return digits >= minDigitsForID
}

// templateOf reduces a line to its pattern: values become <*> and runs of
// whitespace one space.
func templateOf(line string) string {
	return wordRE.ReplaceAllStringFunc(strings.Join(strings.Fields(line), " "), func(w string) string {
		if isVariable(w) {
			return patternToken
		}
		return w
	})
}

// severityOf labels a pattern the way the CloudWatch console does: ERROR
// when it mentions an error (or exception), WARN for a warning, else INFO.
func severityOf(pattern string) string {
	p := strings.ToLower(pattern)
	switch {
	case strings.Contains(p, "error") || strings.Contains(p, "exception"):
		return "ERROR"
	case strings.Contains(p, "warn"):
		return "WARN"
	}
	return "INFO"
}

// patterns implements "pattern <field>": one row per template of the
// field's values, in order of first appearance. Records without the field
// are left out, like Insights does.
func patterns(recs []Record, body string) ([]output, error) {
	field := strings.Trim(strings.TrimSpace(body), "`")
	if field == "" {
		return nil, errors.New("pattern needs a field")
	}
	counts := map[string]int{}
	var order []string
	total := 0
	for _, r := range recs {
		v, ok := r.Get(field)
		if !ok || v == nil {
			continue
		}
		tpl := templateOf(stringOf(v))
		if tpl == "" {
			continue
		}
		if counts[tpl] == 0 {
			order = append(order, tpl)
		}
		counts[tpl]++
		total++
	}
	rows := make([]output, 0, len(order))
	for _, tpl := range order {
		rows = append(rows, output{
			keys: []string{colPattern, colCount, colRatio, colSeverity},
			vals: map[string]string{
				colPattern:  tpl,
				colCount:    strconv.Itoa(counts[tpl]),
				colRatio:    strconv.FormatFloat(float64(counts[tpl])/float64(total), 'f', 4, 64),
				colSeverity: severityOf(tpl),
			},
		})
	}
	return rows, nil
}
