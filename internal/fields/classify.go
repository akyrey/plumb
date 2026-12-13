package fields

import (
	"encoding/json"
	"fmt"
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

// Classifier assigns a Log Source to parsed entries.
type Classifier struct {
	sources []config.LogSource
}

// NewClassifier returns a Classifier evaluating sources in order.
func NewClassifier(cfg *config.Config) *Classifier {
	return &Classifier{sources: cfg.LogSources}
}

// Classify returns the name of the first Log Source matching entry, or
// SourceOther.
func (c *Classifier) Classify(entry map[string]any) string {
	if entry == nil {
		return SourceOther
	}
	for _, s := range c.sources {
		if matches(s.Match, entry) {
			return s.Name
		}
	}
	return SourceOther
}

func matches(m config.Match, entry map[string]any) bool {
	for path, want := range m.Equals {
		v, ok := Lookup(entry, path)
		if !ok || Stringify(v) != want {
			return false
		}
	}
	for path, prefix := range m.Prefix {
		v, ok := Lookup(entry, path)
		if !ok || !strings.HasPrefix(Stringify(v), prefix) {
			return false
		}
	}
	for _, path := range m.Present {
		v, ok := Lookup(entry, path)
		if !ok || v == nil {
			return false
		}
	}
	return true
}
