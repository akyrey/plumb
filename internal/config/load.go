package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"
)

// File and directory names inside the team config repository.
const (
	MainFile   = "plumb.yaml"
	QueriesDir = "queries"
)

// Load reads and validates the team config rooted at dir.
func Load(dir string) (*Config, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve config dir %q: %w", dir, err)
	}
	cfg, err := loadMain(abs)
	if err != nil {
		return nil, err
	}
	return complete(abs, cfg)
}

// LoadWithMain loads the team config rooted at dir as if plumb.yaml held
// data, without touching the file: it checks a candidate before it is saved.
func LoadWithMain(dir string, data []byte) (*Config, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve config dir %q: %w", dir, err)
	}
	cfg, err := parseMain(filepath.Join(abs, MainFile), data)
	if err != nil {
		return nil, err
	}
	return complete(abs, cfg)
}

// complete adds the Saved Queries and defaults to a parsed plumb.yaml, then validates.
func complete(abs string, cfg *Config) (*Config, error) {
	queries, err := loadQueries(abs)
	if err != nil {
		return nil, err
	}
	cfg.Queries = queries
	cfg.Dir = abs
	applyDefaults(cfg)
	if err := Validate(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func loadMain(dir string) (*Config, error) {
	path := filepath.Join(dir, MainFile)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("team config not found: %s does not exist (point --config at your team config repo)", path)
		}
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return parseMain(path, data)
}

func parseMain(path string, data []byte) (*Config, error) {
	var cfg Config
	if err := yaml.UnmarshalWithOptions(data, &cfg, yaml.DisallowUnknownField()); err != nil {
		return nil, fmt.Errorf("%s: %s", path, yaml.FormatError(err, false, true))
	}
	return &cfg, nil
}

func loadQueries(dir string) ([]SavedQuery, error) {
	qdir := filepath.Join(dir, QueriesDir)
	entries, err := os.ReadDir(qdir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", qdir, err)
	}
	var queries []SavedQuery
	for _, e := range entries {
		if e.IsDir() || !isYAML(e.Name()) {
			continue
		}
		q, err := LoadQueryFile(filepath.Join(qdir, e.Name()))
		if err != nil {
			return nil, err
		}
		queries = append(queries, q)
	}
	sort.Slice(queries, func(i, j int) bool { return queries[i].ID < queries[j].ID })
	return queries, nil
}

// LoadQueryFile parses one Saved Query file. Its ID is the file name
// without extension.
func LoadQueryFile(path string) (SavedQuery, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return SavedQuery{}, fmt.Errorf("read %s: %w", path, err)
	}
	return parseQuery(path, data)
}

// parseQuery parses data as the Saved Query file at path, with its defaults.
func parseQuery(path string, data []byte) (SavedQuery, error) {
	var q SavedQuery
	if err := yaml.UnmarshalWithOptions(data, &q, yaml.DisallowUnknownField()); err != nil {
		return SavedQuery{}, fmt.Errorf("%s: %s", path, yaml.FormatError(err, false, true))
	}
	q.ID = QueryID(filepath.Base(path))
	q.Params = defaultParamTypes(q.Params)
	return q, nil
}

// defaultParamTypes returns params with the plain ones that name no type as strings.
func defaultParamTypes(params []Param) []Param {
	out := slices.Clone(params)
	for i := range out {
		if out[i].Type == "" && out[i].Field == "" {
			out[i].Type = TypeString
		}
	}
	return out
}

// QueryID derives a Saved Query ID from its file name.
func QueryID(fileName string) string {
	return strings.TrimSuffix(strings.TrimSuffix(fileName, ".yaml"), ".yml")
}

func isYAML(name string) bool {
	return strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")
}

func applyDefaults(cfg *Config) {
	if cfg.Guardrails.DefaultRange == 0 {
		cfg.Guardrails.DefaultRange = Duration(DefaultRange)
	}
	if cfg.Guardrails.ConfirmRangeOver == 0 {
		cfg.Guardrails.ConfirmRangeOver = Duration(DefaultConfirmRangeOver)
	}
	if cfg.Guardrails.RequestSetCap == 0 {
		cfg.Guardrails.RequestSetCap = DefaultRequestSetCap
	}
	applyTimelineDefaults(&cfg.Timeline)
	applyBoardDefaults(cfg.Board)
	for name, f := range cfg.CanonicalFields {
		if f.Type == "" {
			f.Type = TypeString
			cfg.CanonicalFields[name] = f
		}
	}
}
