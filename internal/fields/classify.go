package fields

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/akyrey/plumb/internal/config"
)

// SourceOther is the Log Source of entries no rule matches.
const SourceOther = "other"

// ParseMessage decodes a raw @message as a JSON object. It returns nil when
// the message is not a JSON object.
func ParseMessage(message string) map[string]any {
	trimmed := strings.TrimSpace(message)
	if !strings.HasPrefix(trimmed, "{") {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return nil
	}
	return obj
}

// Lookup resolves a dotted path ("resp_headers.X-Request-Id.0") in a parsed
// JSON value. Numeric segments index arrays.
func Lookup(value any, path string) (any, bool) {
	cur := value
	for _, seg := range strings.Split(path, ".") {
		switch node := cur.(type) {
		case map[string]any:
			next, ok := node[seg]
			if !ok {
				return nil, false
			}
			cur = next
		case []any:
			i, err := strconv.Atoi(seg)
			if err != nil || i < 0 || i >= len(node) {
				return nil, false
			}
			cur = node[i]
		default:
			return nil, false
		}
	}
	return cur, true
}

// Stringify renders a scalar JSON value the way the UI and filters see it.
func Stringify(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return fmt.Sprint(t)
		}
		return string(b)
	}
}

// messageField is the path of the whole raw line, as in Insights.
const messageField = "@message"

// Classifier assigns a Log Source to raw entries.
type Classifier struct {
	sources []sourceMatcher
}

type sourceMatcher struct {
	name    string
	match   config.Match
	regexes map[string]*regexp.Regexp
}

// NewClassifier returns a Classifier evaluating sources in order. cfg must
// be validated: an invalid match regex panics.
func NewClassifier(cfg *config.Config) *Classifier {
	sources := make([]sourceMatcher, len(cfg.LogSources))
	for i, s := range cfg.LogSources {
		regexes := make(map[string]*regexp.Regexp, len(s.Match.Regex))
		for path, re := range s.Match.Regex {
			regexes[path] = regexp.MustCompile(re)
		}
		sources[i] = sourceMatcher{name: s.Name, match: s.Match, regexes: regexes}
	}
	return &Classifier{sources: sources}
}

// Classify returns the name of the first Log Source matching the raw
// message (JSON or plain text), or SourceOther.
func (c *Classifier) Classify(message string) string {
	entry := ParseMessage(message)
	get := func(path string) (any, bool) {
		if path == messageField {
			return message, true
		}
		return Lookup(entry, path)
	}
	for _, s := range c.sources {
		if s.matches(get) {
			return s.name
		}
	}
	return SourceOther
}

func (s sourceMatcher) matches(get func(path string) (any, bool)) bool {
	for path, want := range s.match.Equals {
		v, ok := get(path)
		if !ok || Stringify(v) != want {
			return false
		}
	}
	for path, prefix := range s.match.Prefix {
		v, ok := get(path)
		if !ok || !strings.HasPrefix(Stringify(v), prefix) {
			return false
		}
	}
	for path, re := range s.regexes {
		v, ok := get(path)
		if !ok || !re.MatchString(Stringify(v)) {
			return false
		}
	}
	for _, path := range s.match.Present {
		v, ok := get(path)
		if !ok || v == nil {
			return false
		}
	}
	return true
}
