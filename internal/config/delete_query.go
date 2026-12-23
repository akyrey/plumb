package config

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// ErrQueryInUse means something else in the config refers to the Saved Query.
var ErrQueryInUse = errors.New("this Saved Query is still in use")

// DeleteQuery removes the file of the Saved Query id of cfg, unless a
// follow-up, the board or the profiles still refer to it, or the file changed
// since cfg was loaded. It returns the file's path; cfg itself is left as it is.
func DeleteQuery(cfg *Config, id string) (string, error) {
	path, _, _, err := loadedQuery(cfg, id)
	if err != nil {
		return "", err
	}
	next := *cfg
	next.Queries = slices.DeleteFunc(slices.Clone(cfg.Queries), func(q SavedQuery) bool { return q.ID == id })
	if err := Validate(&next); err != nil {
		return "", inUse(id, err)
	}
	if err := os.Remove(path); err != nil {
		return "", fmt.Errorf("delete %s: %w", path, err)
	}
	return path, nil
}

// inUse words the problems a config has without the Saved Query id as the
// places that refer to it.
func inUse(id string, err error) error {
	var invalid *ValidationError
	if !errors.As(err, &invalid) {
		return err
	}
	places := make([]string, 0, len(invalid.Problems))
	for _, p := range invalid.Problems {
		places = append(places, strings.TrimSuffix(p, fmt.Sprintf(": unknown Saved Query %q", id)))
	}
	return fmt.Errorf("%w. Change these first: %s", ErrQueryInUse, strings.Join(places, ", "))
}
