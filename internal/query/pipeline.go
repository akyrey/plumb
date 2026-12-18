// Package query compiles Saved Queries plus their Context (sources,
// Drill-down filters, params) into the final Logs Insights query string.
package query

import (
	"regexp"
	"strings"
	"unicode"
)

// SplitPipeline splits an Insights query into its commands at top-level
// pipes, ignoring pipes inside quotes, backticks and /regex/ literals.
// Empty commands are dropped and each command is trimmed.
func SplitPipeline(q string) []string {
	var (
		cmds  []string
		cur   strings.Builder
		quote rune // ", ', ` or / while inside a literal
	)
	runes := []rune(q)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if quote != 0 {
			cur.WriteRune(r)
			if r == '\\' && i+1 < len(runes) {
				i++
				cur.WriteRune(runes[i])
				continue
			}
			if r == quote {
				quote = 0
			}
			continue
		}
		switch {
		case r == '"' || r == '\'' || r == '`':
			quote = r
		case r == '/' && startsRegex(cur.String()):
			quote = '/'
		case r == '|':
			cmds = appendCmd(cmds, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteRune(r)
	}
	return appendCmd(cmds, cur.String())
}

func appendCmd(cmds []string, c string) []string {
	c = strings.TrimSpace(c)
	if c == "" {
		return cmds
	}
	return append(cmds, c)
}

var likeSuffixRE = regexp.MustCompile(`(?i)(^|\s)like$`)

// startsRegex reports whether a '/' following text opens a regex literal,
// i.e. the previous token is like, =~ or an opening parenthesis/comma.
func startsRegex(before string) bool {
	t := strings.TrimRightFunc(before, unicode.IsSpace)
	return likeSuffixRE.MatchString(t) || strings.HasSuffix(t, "=~") ||
		strings.HasSuffix(t, "(") || strings.HasSuffix(t, ",")
}

// JoinPipeline joins commands back into one query string.
func JoinPipeline(cmds []string) string {
	return strings.Join(cmds, "\n| ")
}

// CommandName returns the lowercase leading keyword of a command.
func CommandName(cmd string) string {
	f := strings.Fields(cmd)
	if len(f) == 0 {
		return ""
	}
	return strings.ToLower(f[0])
}

// HasStats reports whether the query aggregates with stats.
func HasStats(q string) bool {
	for _, c := range SplitPipeline(q) {
		if CommandName(c) == "stats" {
			return true
		}
	}
	return false
}

// aggregating commands turn entries into other rows: stats, and pattern
// (Message Patterns), which returns one row per pattern instead of entries.
var aggregating = map[string]bool{"stats": true, "pattern": true}

// PreStats returns the commands before the first aggregating command
// (stats or pattern).
func PreStats(q string) []string {
	var out []string
	for _, c := range SplitPipeline(q) {
		if aggregating[CommandName(c)] {
			break
		}
		out = append(out, c)
	}
	return out
}

// presentational commands shape output only; drop them when a query's
// filtering prefix is reused for counting or listing.
var presentational = map[string]bool{"fields": true, "sort": true, "limit": true, "display": true}

// FilteringPrefix returns the pre-stats commands without presentational
// ones (fields, sort, limit, display): what selects entries, nothing else.
func FilteringPrefix(q string) []string {
	var out []string
	for _, c := range PreStats(q) {
		if !presentational[CommandName(c)] || definesAlias(c) {
			out = append(out, c)
		}
	}
	return out
}

// definesAlias reports whether a fields command creates a named field
// ("fields coalesce(a, b) as x") that later filters may depend on.
func definesAlias(cmd string) bool {
	return CommandName(cmd) == "fields" && strings.Contains(strings.ToLower(cmd), " as ")
}
