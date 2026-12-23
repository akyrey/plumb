package config

import (
	"maps"
	"slices"
	"sort"

	"gopkg.in/yaml.v3"
)

// Editing the logSources list of plumb.yaml. An entry is found again by its
// name, so the comments above it survive; its match and defaultColumns keep
// their node (and the comments on it) when their value did not change.

func cloneLogSources(sources []LogSource) []LogSource {
	out := make([]LogSource, len(sources))
	for i, s := range sources {
		out[i] = LogSource{
			Name:  s.Name,
			Label: s.Label,
			Match: Match{
				Equals:  maps.Clone(s.Match.Equals),
				Prefix:  maps.Clone(s.Match.Prefix),
				Regex:   maps.Clone(s.Match.Regex),
				Present: slices.Clone(s.Match.Present),
			},
			DefaultColumns: slices.Clone(s.DefaultColumns),
		}
	}
	return out
}

// setLogSources writes sources as the logSources list, in their order.
// Entries not in sources are removed. A nil sources leaves the list alone.
func setLogSources(root *yaml.Node, sources []LogSource) {
	if sources == nil {
		return
	}
	existing := map[string]*yaml.Node{}
	if i := find(root, "logSources"); i >= 0 && root.Content[i].Kind == yaml.SequenceNode {
		for _, item := range root.Content[i].Content {
			if item.Kind != yaml.MappingNode {
				continue
			}
			if j := find(item, "name"); j >= 0 {
				existing[item.Content[j].Value] = item
			}
		}
	}
	seq := &yaml.Node{Kind: yaml.SequenceNode}
	for _, s := range sources {
		seq.Content = append(seq.Content, logSourceNode(existing[s.Name], s))
	}
	setScalar(root, "logSources", seq)
}

// logSourceNode returns the mapping for s, reusing what it can of old (the
// entry with the same name in the file, or nil).
func logSourceNode(old *yaml.Node, s LogSource) *yaml.Node {
	item := &yaml.Node{Kind: yaml.MappingNode}
	if old != nil {
		item.HeadComment, item.LineComment, item.FootComment = old.HeadComment, old.LineComment, old.FootComment
	}
	put := func(key string, value *yaml.Node) {
		k := plain(key)
		if old != nil {
			if i := find(old, key); i >= 0 {
				k = old.Content[i-1]
				prev := old.Content[i]
				value.HeadComment, value.LineComment, value.FootComment = prev.HeadComment, prev.LineComment, prev.FootComment
			}
		}
		item.Content = append(item.Content, k, value)
	}
	// unchanged returns the old value of key when it decodes to want.
	unchanged := func(key string, same func(*yaml.Node) bool) *yaml.Node {
		if old == nil {
			return nil
		}
		if i := find(old, key); i >= 0 && same(old.Content[i]) {
			return old.Content[i]
		}
		return nil
	}

	put("name", plain(s.Name))
	if s.Label != "" {
		put("label", plain(s.Label))
	}
	if v := unchanged("match", func(n *yaml.Node) bool {
		var m Match
		return n.Decode(&m) == nil && sameMatch(m, s.Match)
	}); v != nil {
		item.Content = append(item.Content, old.Content[find(old, "match")-1], v)
	} else {
		put("match", matchNode(s.Match))
	}
	if len(s.DefaultColumns) > 0 {
		if v := unchanged("defaultColumns", func(n *yaml.Node) bool {
			var cols []string
			return n.Decode(&cols) == nil && slices.Equal(cols, s.DefaultColumns)
		}); v != nil {
			item.Content = append(item.Content, old.Content[find(old, "defaultColumns")-1], v)
		} else {
			put("defaultColumns", flowList(s.DefaultColumns, plain))
		}
	}
	return item
}

func sameMatch(a, b Match) bool {
	return maps.Equal(a.Equals, b.Equals) && maps.Equal(a.Prefix, b.Prefix) &&
		maps.Equal(a.Regex, b.Regex) && slices.Equal(a.Present, b.Present)
}

// matchNode writes m the way plumb.yaml spells it:
// equals: { log_type: "access" }, present: [level, message]. A regex is
// single-quoted, so its backslashes stay as typed.
func matchNode(m Match) *yaml.Node {
	out := &yaml.Node{Kind: yaml.MappingNode}
	for _, c := range []struct {
		key    string
		values map[string]string
		node   func(string) *yaml.Node
	}{{"equals", m.Equals, quoted}, {"prefix", m.Prefix, quoted}, {"regex", m.Regex, singleQuoted}} {
		if len(c.values) == 0 {
			continue
		}
		v := &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle}
		keys := make([]string, 0, len(c.values))
		for k := range c.values {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v.Content = append(v.Content, plain(k), c.node(c.values[k]))
		}
		out.Content = append(out.Content, plain(c.key), v)
	}
	if len(m.Present) > 0 {
		out.Content = append(out.Content, plain("present"), flowList(m.Present, plain))
	}
	return out
}

func flowList(values []string, node func(string) *yaml.Node) *yaml.Node {
	out := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
	for _, v := range values {
		out.Content = append(out.Content, node(v))
	}
	return out
}
