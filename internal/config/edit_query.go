package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"gopkg.in/yaml.v3"
)

// Editing a Saved Query from the UI. Like plumb.yaml, the file is changed in
// place through its node tree: only the values that differ are written, so
// comments and what the editor does not show (followUps, view) survive.

var (
	// ErrQueryNotFound means no Saved Query has the given ID.
	ErrQueryNotFound = errors.New("this Saved Query no longer exists")
	// ErrQueryStale means the file is not the one the loaded config was read from.
	ErrQueryStale = errors.New("this Saved Query changed on disk: reload the config and apply your change again")
)

// EditQuery writes the name, description, tags, sources, params and text of
// edit into the file of the Saved Query id of cfg, once the config is valid
// with them. It returns the file's path; cfg itself is left as it is.
func EditQuery(cfg *Config, id string, edit SavedQuery) (string, error) {
	path, data, onDisk, err := loadedQuery(cfg, id)
	if err != nil {
		return "", err
	}
	out, err := applyQuery(data, onDisk, edit)
	if err != nil {
		return "", err
	}
	edited, err := parseQuery(path, out)
	if err != nil {
		return "", err
	}
	if err := Validate(withQuery(cfg, edited)); err != nil {
		return "", err
	}
	return path, writeAtomic(path, out)
}

// loadedQuery reads the file of the Saved Query id of cfg, refusing one that
// is no longer what cfg was loaded from.
func loadedQuery(cfg *Config, id string) (string, []byte, SavedQuery, error) {
	loaded, ok := findQuery(cfg, id)
	if !ok {
		return "", nil, SavedQuery{}, ErrQueryNotFound
	}
	path, data, err := readQuery(cfg.Dir, id)
	if err != nil {
		return "", nil, SavedQuery{}, err
	}
	onDisk, err := parseQuery(path, data)
	if err != nil {
		return "", nil, SavedQuery{}, err
	}
	if !reflect.DeepEqual(onDisk, loaded) {
		return "", nil, SavedQuery{}, ErrQueryStale
	}
	return path, data, onDisk, nil
}

func findQuery(cfg *Config, id string) (SavedQuery, bool) {
	i := slices.IndexFunc(cfg.Queries, func(q SavedQuery) bool { return q.ID == id })
	if i < 0 {
		return SavedQuery{}, false
	}
	return cfg.Queries[i], true
}

// withQuery returns cfg with q in place of the Saved Query of the same ID.
func withQuery(cfg *Config, q SavedQuery) *Config {
	next := *cfg
	next.Queries = slices.Clone(cfg.Queries)
	for i := range next.Queries {
		if next.Queries[i].ID == q.ID {
			next.Queries[i] = q
		}
	}
	return &next
}

// readQuery reads the file of a loaded Saved Query, whichever YAML extension it has.
func readQuery(dir, id string) (string, []byte, error) {
	for _, ext := range []string{".yaml", ".yml"} {
		path := filepath.Join(dir, QueriesDir, id+ext)
		data, err := os.ReadFile(path)
		if err == nil {
			return path, data, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", nil, fmt.Errorf("read %s: %w", path, err)
		}
	}
	return "", nil, ErrQueryStale
}

// applyQuery returns data (the file of old) with the values of edit that differ from old's.
func applyQuery(data []byte, old, edit SavedQuery) ([]byte, error) {
	doc, err := parseDoc(data)
	if err != nil {
		return nil, err
	}
	root := doc.Content[0]
	if edit.Name != old.Name {
		setOrDelete(root, "name", edit.Name)
	}
	if edit.Description != old.Description {
		setOrDelete(root, "description", edit.Description)
	}
	if !slices.Equal(edit.Tags, old.Tags) {
		setList(root, "tags", stringNodes(edit.Tags), yaml.FlowStyle)
	}
	if !slices.Equal(edit.Sources, old.Sources) {
		setList(root, "sources", stringNodes(edit.Sources), yaml.FlowStyle)
	}
	if params := defaultParamTypes(edit.Params); !slices.EqualFunc(params, old.Params, sameParam) {
		setList(root, "params", paramNodes(root, old.Params, params), 0)
	}
	if edit.Query != old.Query {
		setScalar(root, "query", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: edit.Query, Style: yaml.LiteralStyle})
	}
	return encodeDoc(data, doc)
}

// setList sets key to a sequence of items, or removes it when there are none.
func setList(m *yaml.Node, key string, items []*yaml.Node, style yaml.Style) {
	if len(items) == 0 {
		setOrDelete(m, key, "")
		return
	}
	setScalar(m, key, &yaml.Node{Kind: yaml.SequenceNode, Style: style, Content: items})
}

func stringNodes(values []string) []*yaml.Node {
	nodes := make([]*yaml.Node, 0, len(values))
	for _, v := range values {
		nodes = append(nodes, plain(v))
	}
	return nodes
}

func sameParam(a, b Param) bool {
	values := slices.Equal(a.Values, b.Values)
	a.Values, b.Values = nil, nil
	return values && reflect.DeepEqual(a, b)
}

// paramNodes writes params, reusing the nodes of unchanged ones with their comments.
func paramNodes(root *yaml.Node, old, params []Param) []*yaml.Node {
	var existing []*yaml.Node
	if i := find(root, "params"); i >= 0 {
		existing = root.Content[i].Content
	}
	nodes := make([]*yaml.Node, 0, len(params))
	for _, p := range params {
		i := slices.IndexFunc(old, func(o Param) bool { return sameParam(o, p) })
		if i >= 0 && i < len(existing) {
			nodes = append(nodes, existing[i])
			continue
		}
		nodes = append(nodes, paramNode(p))
	}
	return nodes
}

func paramNode(p Param) *yaml.Node {
	m := &yaml.Node{Kind: yaml.MappingNode}
	setOrDelete(m, "name", p.Name)
	setOrDelete(m, "label", p.Label)
	setOrDelete(m, "type", p.Type)
	setOrDelete(m, "field", p.Field)
	setList(m, "values", stringNodes(p.Values), yaml.FlowStyle)
	setOrDelete(m, "default", p.Default)
	if p.Required {
		setScalar(m, "required", boolNode(true))
	}
	return m
}
