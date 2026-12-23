package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Editing plumb.yaml from the UI. The settings form changes a few top-level
// keys in place, through yaml.v3's node tree, so the team's comments and the
// keys the form does not show (canonicalFields, sso) survive.
// plumb never runs git: committing the change is left to the user.

// ErrStale means plumb.yaml changed since the editor read it.
var ErrStale = errors.New("plumb.yaml changed since you opened it: reload it and apply your change again")

// Settings are the plumb.yaml values the settings form edits.
type Settings struct {
	Region string `json:"region"`
	// LogGroupPatterns in order; the first that matches a log group wins.
	LogGroupPatterns []LogGroupPattern              `json:"logGroupPatterns"`
	Guardrails       GuardrailSettings              `json:"guardrails"`
	Environments     map[string]EnvironmentOverride `json:"environments"`
	Apps             map[string]AppOverride         `json:"apps"`
	// LogSources replaces the logSources list when not nil; nil leaves it as is.
	LogSources []LogSource `json:"logSources"`
}

// GuardrailSettings are Guardrails with durations as text ("1h", "7d").
type GuardrailSettings struct {
	DefaultRange     string `json:"defaultRange"`
	ConfirmRangeOver string `json:"confirmRangeOver"`
	RequestSetCap    int    `json:"requestSetCap"`
}

// SettingsOf returns the editable values of a loaded config.
func SettingsOf(cfg *Config) Settings {
	envs := make(map[string]EnvironmentOverride, len(cfg.Environments))
	for k, v := range cfg.Environments {
		envs[k] = v
	}
	apps := make(map[string]AppOverride, len(cfg.Apps))
	for k, v := range cfg.Apps {
		apps[k] = v
	}
	return Settings{
		Region:           cfg.Region,
		LogGroupPatterns: cfg.Patterns(),
		Guardrails: GuardrailSettings{
			DefaultRange:     FormatDuration(cfg.Guardrails.DefaultRange.Std()),
			ConfirmRangeOver: FormatDuration(cfg.Guardrails.ConfirmRangeOver.Std()),
			RequestSetCap:    cfg.Guardrails.RequestSetCap,
		},
		Environments: envs,
		Apps:         apps,
		LogSources:   cloneLogSources(cfg.LogSources),
	}
}

// FormatDuration writes d the way plumb.yaml spells it: "7d", "1h", "1h30m".
func FormatDuration(d time.Duration) string {
	if d > 0 && d%day == 0 {
		return strconv.FormatInt(int64(d/day), 10) + "d"
	}
	s := d.String()
	// time.Duration.String gives "1h0m0s": drop the zero units.
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// MainPath is the path of plumb.yaml in the team config at dir.
func MainPath(dir string) string {
	return filepath.Join(dir, MainFile)
}

// Version identifies one content of plumb.yaml, so a save can tell whether
// the file changed since it was read (by a git pull, or another editor).
func Version(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

// ReadMain returns the content of plumb.yaml in dir.
func ReadMain(dir string) ([]byte, error) {
	data, err := os.ReadFile(MainPath(dir))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", MainPath(dir), err)
	}
	return data, nil
}

// SaveMain checks data as plumb.yaml for dir and writes it, if the file
// still has version base. It returns the loaded config.
func SaveMain(dir, base string, data []byte) (*Config, error) {
	current, err := ReadMain(dir)
	if err != nil {
		return nil, err
	}
	if Version(current) != base {
		return nil, ErrStale
	}
	cfg, err := LoadWithMain(dir, data)
	if err != nil {
		return nil, err
	}
	if err := writeAtomic(MainPath(dir), data); err != nil {
		return nil, err
	}
	return cfg, nil
}

func writeAtomic(path string, data []byte) error {
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("move into place %s: %w", path, err)
	}
	return nil
}

// ApplySettings returns data (a plumb.yaml) with the values of s, keeping
// every other key and the comments.
func ApplySettings(data []byte, s Settings) ([]byte, error) {
	doc, err := parseDoc(data)
	if err != nil {
		return nil, err
	}
	root := doc.Content[0]

	setOrDelete(root, "region", s.Region)
	setPatterns(root, s.LogGroupPatterns)
	g := mappingAt(root, "guardrails")
	setScalar(g, "defaultRange", plain(s.Guardrails.DefaultRange))
	setScalar(g, "confirmRangeOver", plain(s.Guardrails.ConfirmRangeOver))
	setScalar(g, "requestSetCap", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(s.Guardrails.RequestSetCap)})
	// Environments are added and removed in the form, so an entry without
	// settings stays (as name: {}); an App entry without settings goes.
	setOverrides(root, "environments", s.Environments, envFields, keepEmpty)
	setOverrides(root, "apps", s.Apps, appFields, dropEmpty)
	setLogSources(root, s.LogSources)

	return encodeDoc(data, doc)
}

// setPatterns writes the log group patterns. A file that has one pattern
// under the older logGroupPattern key keeps it while one plain pattern is
// all there is; otherwise they go under logGroupPatterns.
func setPatterns(root *yaml.Node, pats []LogGroupPattern) {
	if len(pats) == 1 && pats[0].App == "" && find(root, "logGroupPatterns") < 0 {
		setScalar(root, "logGroupPattern", quoted(pats[0].Pattern))
		return
	}
	seq := &yaml.Node{Kind: yaml.SequenceNode}
	for _, p := range pats {
		if p.App == "" {
			seq.Content = append(seq.Content, quoted(p.Pattern))
			continue
		}
		seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle, Content: []*yaml.Node{
			plain("pattern"), quoted(p.Pattern), plain("app"), quoted(p.App),
		}})
	}
	if i := find(root, "logGroupPattern"); i >= 0 {
		// Take the old key's place, so the patterns stay where the team put them.
		root.Content[i-1].Value = "logGroupPatterns"
		root.Content[i] = seq
		return
	}
	setScalar(root, "logGroupPatterns", seq)
}

// WithoutKey returns data (a plumb.yaml) without the top-level key, keeping
// every other key and the comments. A missing key leaves data as it is.
func WithoutKey(data []byte, key string) ([]byte, error) {
	doc, err := parseDoc(data)
	if err != nil {
		return nil, err
	}
	root := doc.Content[0]
	i := find(root, key)
	if i < 0 {
		return data, nil
	}
	// find gives the index of the value; its key sits just before it.
	root.Content = append(root.Content[:i-1:i-1], root.Content[i+1:]...)
	return encodeDoc(data, doc)
}

// parseDoc parses a plumb.yaml into a document whose single child is a mapping.
func parseDoc(data []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse plumb.yaml: %w", err)
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("plumb.yaml must be a mapping of settings")
	}
	return &doc, nil
}

// encodeDoc writes doc back as YAML, with the blank lines of original.
func encodeDoc(original []byte, doc *yaml.Node) ([]byte, error) {
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, fmt.Errorf("write plumb.yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("write plumb.yaml: %w", err)
	}
	return restoreBlankLines(original, out.Bytes()), nil
}

// topLevelKey returns the key a line at column 0 starts, if any.
func topLevelKey(line string) (string, bool) {
	if line == "" || line[0] == ' ' || line[0] == '#' || line[0] == '-' {
		return "", false
	}
	key, _, ok := strings.Cut(line, ":")
	return key, ok
}

// spacedKeys lists the top-level keys that a blank line (before their
// comments) sets apart in data.
func spacedKeys(data []byte) map[string]bool {
	lines := strings.Split(string(data), "\n")
	spaced := map[string]bool{}
	for i, line := range lines {
		key, ok := topLevelKey(line)
		if !ok {
			continue
		}
		j := i - 1
		for j >= 0 && strings.HasPrefix(lines[j], "#") {
			j--
		}
		if j >= 0 && strings.TrimSpace(lines[j]) == "" {
			spaced[key] = true
		}
	}
	return spaced
}

// restoreBlankLines puts back the blank lines between top-level sections,
// which yaml.v3 drops when it writes a document.
func restoreBlankLines(original, out []byte) []byte {
	spaced := spacedKeys(original)
	lines := strings.Split(string(out), "\n")
	result := make([]string, 0, len(lines)+len(spaced))
	for i, line := range lines {
		if key, ok := topLevelKey(line); ok && spaced[key] && i > 0 {
			// Insert above the comment block that belongs to the key.
			start := len(result)
			for start > 0 && strings.HasPrefix(result[start-1], "#") {
				start--
			}
			if start > 0 && strings.TrimSpace(result[start-1]) != "" {
				result = append(result[:start], append([]string{""}, result[start:]...)...)
			}
		}
		result = append(result, line)
	}
	return []byte(strings.Join(result, "\n"))
}

func plain(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
}

func quoted(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v, Style: yaml.DoubleQuotedStyle}
}

func singleQuoted(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v, Style: yaml.SingleQuotedStyle}
}

// find returns the index of key's value in mapping m, or -1.
func find(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i + 1
		}
	}
	return -1
}

// setScalar sets key in m, keeping the comment at the end of its line.
func setScalar(m *yaml.Node, key string, v *yaml.Node) {
	if i := find(m, key); i >= 0 {
		old := m.Content[i]
		v.LineComment, v.HeadComment, v.FootComment = old.LineComment, old.HeadComment, old.FootComment
		m.Content[i] = v
		return
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, v)
}

// setOrDelete sets key to a plain string, or removes it when v is empty.
func setOrDelete(m *yaml.Node, key, v string) {
	if v != "" {
		setScalar(m, key, plain(v))
		return
	}
	if i := find(m, key); i >= 0 {
		m.Content = append(m.Content[:i-1:i-1], m.Content[i+1:]...)
	}
}

// mappingAt returns the mapping under key, creating it (or replacing a
// non-mapping value) when needed.
func mappingAt(m *yaml.Node, key string) *yaml.Node {
	if i := find(m, key); i >= 0 {
		if v := m.Content[i]; v.Kind == yaml.MappingNode {
			v.Style = 0 // block style once it has entries
			return v
		}
	}
	v := &yaml.Node{Kind: yaml.MappingNode}
	setScalar(m, key, v)
	return v
}

// field is one key of an override, in the order it is written.
type field struct {
	key   string
	value *yaml.Node
}

func boolNode(b bool) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(b)}
}

// envFields lists the keys an Environment override sets.
func envFields(o EnvironmentOverride) []field {
	var out []field
	if o.Label != "" {
		out = append(out, field{"label", plain(o.Label)})
	}
	if o.Order != 0 {
		out = append(out, field{"order", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(o.Order)}})
	}
	if o.Danger {
		out = append(out, field{"danger", boolNode(true)})
	}
	if o.Hidden {
		out = append(out, field{"hidden", boolNode(true)})
	}
	return out
}

// appFields lists the keys an App override sets.
func appFields(o AppOverride) []field {
	var out []field
	if o.Label != "" {
		out = append(out, field{"label", plain(o.Label)})
	}
	if o.Hidden {
		out = append(out, field{"hidden", boolNode(true)})
	}
	return out
}

// emptyOverrides says what setOverrides does with an override that sets nothing.
type emptyOverrides bool

const (
	keepEmpty emptyOverrides = true
	dropEmpty emptyOverrides = false
)

// setOverrides replaces the entries of a name → override mapping. Names not
// in overrides are removed. Entries keep their key node (and so the comment
// above them); an override that sets nothing is written as {} or left out,
// as empty says, and an empty mapping is written as {}.
func setOverrides[T any](m *yaml.Node, key string, overrides map[string]T, fields func(T) []field, empty emptyOverrides) {
	// Names already in the file keep their place; new ones follow, sorted.
	var names, added []string
	existing := map[string]*yaml.Node{}
	if i := find(m, key); i >= 0 && m.Content[i].Kind == yaml.MappingNode {
		v := m.Content[i]
		for j := 0; j+1 < len(v.Content); j += 2 {
			name := v.Content[j].Value
			existing[name] = v.Content[j]
			if _, ok := overrides[name]; ok {
				names = append(names, name)
			}
		}
	}
	for name := range overrides {
		if existing[name] == nil {
			added = append(added, name)
		}
	}
	sort.Strings(added)
	names = append(names, added...)

	out := &yaml.Node{Kind: yaml.MappingNode}
	for _, name := range names {
		fs := fields(overrides[name])
		if len(fs) == 0 && empty == dropEmpty {
			continue
		}
		value := &yaml.Node{Kind: yaml.MappingNode}
		if len(fs) == 0 {
			value.Style = yaml.FlowStyle
		}
		for _, f := range fs {
			value.Content = append(value.Content, plain(f.key), f.value)
		}
		k := existing[name]
		if k == nil {
			k = plain(name)
		}
		out.Content = append(out.Content, k, value)
	}
	if len(out.Content) == 0 {
		out.Style = yaml.FlowStyle
	}
	setScalar(m, key, out)
}
