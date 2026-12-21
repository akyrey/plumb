package configsource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/akyrey/plumb/internal/config"
)

// Folders inside plumb's data directory (next to the personal store).
const (
	ManagedDirName = "team-config"
	ReposDirName   = "repos"
)

// settingKey is where the chosen source is kept in the personal store.
const settingKey = "config.source"

// Settings is the part of the personal store that remembers the source.
type Settings interface {
	Setting(ctx context.Context, key string, v any) (bool, error)
	SetSetting(ctx context.Context, key string, v any) error
}

// Prepared is a source whose files are ready on disk.
type Prepared struct {
	Source Source
	// Dir is the folder holding plumb.yaml.
	Dir string
	// Revision is the commit checked out, for a git source.
	Revision string
	// SyncError says why the latest commit could not be fetched; the clone
	// from last time is used meanwhile. Git sources only.
	SyncError string
}

// Manager makes sources available on disk and remembers which one is used.
type Manager struct {
	base  string
	store Settings
	seed  fs.FS
	git   Git

	// mu keeps two pulls of the same clone (or two seedings) apart.
	mu sync.Mutex
}

// NewManager returns a Manager keeping its folders in base. seed is the
// team config a new managed folder starts from.
func NewManager(base string, store Settings, seed fs.FS, git Git) *Manager {
	return &Manager{base: base, store: store, seed: seed, git: git}
}

// ManagedDir is the folder of the managed source.
func (m *Manager) ManagedDir() string { return filepath.Join(m.base, ManagedDirName) }

// Chosen returns the source the user picked last; ok is false when none was.
func (m *Manager) Chosen(ctx context.Context) (src Source, ok bool, err error) {
	ok, err = m.store.Setting(ctx, settingKey, &src)
	if err != nil {
		return Source{}, false, fmt.Errorf("read the team config source: %w", err)
	}
	if !ok {
		return Source{}, false, nil
	}
	if src, err = src.Normalize(); err != nil {
		return Source{}, false, fmt.Errorf("saved team config source: %w", err)
	}
	return src, true, nil
}

// Remember saves src as the source to use from now on.
func (m *Manager) Remember(ctx context.Context, src Source) error {
	if err := m.store.SetSetting(ctx, settingKey, src); err != nil {
		return fmt.Errorf("save the team config source: %w", err)
	}
	return nil
}

// Prepare makes the files of src available and returns where plumb.yaml
// is. A git source is cloned the first time; later, pull fetches its latest
// commit. src must be normalized.
func (m *Manager) Prepare(ctx context.Context, src Source, pull bool) (Prepared, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var (
		p   = Prepared{Source: src}
		err error
	)
	switch src.Kind {
	case KindManaged:
		p.Dir, err = m.prepareManaged()
	case KindFolder:
		p.Dir = src.Path
	case KindGit:
		p, err = m.prepareGit(ctx, src, pull)
	default:
		err = fmt.Errorf("unknown team config source %q", src.Kind)
	}
	if err != nil {
		return Prepared{}, err
	}
	if _, err := os.Stat(config.MainPath(p.Dir)); err != nil {
		return Prepared{}, fmt.Errorf("no %s in %s", config.MainFile, src.Describe())
	}
	return p, nil
}

// prepareManaged creates the managed folder from the seed the first time.
// Files already there are kept; plumb.yaml is written last, so a folder
// left half-made is completed next time.
func (m *Manager) prepareManaged() (string, error) {
	dir := m.ManagedDir()
	if _, err := os.Stat(config.MainPath(dir)); err == nil {
		return dir, nil
	}
	err := fs.WalkDir(m.seed, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || name == config.MainFile {
			return err
		}
		return m.seedFile(dir, name, nil)
	})
	if err == nil {
		err = m.seedFile(dir, config.MainFile, starterMain)
	}
	if err != nil {
		return "", fmt.Errorf("create the team config in %s: %w", dir, err)
	}
	return dir, nil
}

// seedFile copies name from the seed into dir unless it exists, through
// change when not nil.
func (m *Manager) seedFile(dir, name string, change func([]byte) ([]byte, error)) error {
	target := filepath.Join(dir, filepath.FromSlash(name))
	if _, err := os.Stat(target); err == nil {
		return nil
	}
	data, err := fs.ReadFile(m.seed, name)
	if err != nil {
		return err
	}
	if change != nil {
		if data, err = change(data); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

// starterMain is the example plumb.yaml without its sso section, which
// only holds placeholders: the UI asks for an AWS session instead.
func starterMain(data []byte) ([]byte, error) {
	return config.WithoutKey(data, "sso")
}

// cloneDir is where the clone of a repository and branch lives.
func (m *Manager) cloneDir(src Source) string {
	sum := sha256.Sum256([]byte(src.URL + "\x00" + src.Branch))
	return filepath.Join(m.base, ReposDirName, hex.EncodeToString(sum[:8]))
}

func (m *Manager) prepareGit(ctx context.Context, src Source, pull bool) (Prepared, error) {
	clone := m.cloneDir(src)
	p := Prepared{Source: src, Dir: filepath.Join(clone, filepath.FromSlash(src.Subdir))}
	if _, err := os.Stat(filepath.Join(clone, ".git")); errors.Is(err, fs.ErrNotExist) {
		if err := m.freshClone(ctx, src, clone); err != nil {
			return Prepared{}, err
		}
	} else if err != nil {
		return Prepared{}, fmt.Errorf("check the clone of %s: %w", src.URL, err)
	} else if pull {
		if err := m.git.Pull(ctx, src.Branch, clone); err != nil {
			// Offline, or the repository moved: keep working from the last pull.
			p.SyncError = err.Error()
		}
	}
	rev, err := m.git.Revision(ctx, clone)
	if err != nil {
		return Prepared{}, fmt.Errorf("read the clone of %s: %w", src.URL, err)
	}
	p.Revision = rev
	if err := insideClone(clone, p.Dir); err != nil {
		return Prepared{}, fmt.Errorf("%s: %w", src.Describe(), err)
	}
	return p, nil
}

// insideClone refuses a team config whose files lead out of the clone
// through symlinks: a repository could otherwise point plumb.yaml or a
// Saved Query at any file of the user's, which the UI would then show.
func insideClone(clone, dir string) error {
	root, err := filepath.EvalSymlinks(clone)
	if err != nil {
		return fmt.Errorf("resolve the clone: %w", err)
	}
	queries := filepath.Join(dir, config.QueriesDir)
	paths := []string{dir, config.MainPath(dir), queries}
	if entries, err := os.ReadDir(queries); err == nil {
		for _, e := range entries {
			paths = append(paths, filepath.Join(queries, e.Name()))
		}
	}
	for _, p := range paths {
		real, err := filepath.EvalSymlinks(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue // reported later, as a missing plumb.yaml
		}
		if err != nil {
			return fmt.Errorf("resolve %s: %w", p, err)
		}
		rel, err := filepath.Rel(root, real)
		if err != nil || (rel != "." && !filepath.IsLocal(rel)) {
			return fmt.Errorf("%s links outside the repository", strings.TrimPrefix(p, clone+string(filepath.Separator)))
		}
	}
	return nil
}

// freshClone clones into a temporary folder first, so a failed clone never
// leaves a half-made one where the next attempt would look.
func (m *Manager) freshClone(ctx context.Context, src Source, clone string) error {
	if err := os.MkdirAll(filepath.Dir(clone), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(clone), err)
	}
	if err := os.RemoveAll(clone); err != nil {
		return fmt.Errorf("remove the broken clone %s: %w", clone, err)
	}
	tmp, err := os.MkdirTemp(filepath.Dir(clone), ".clone-*")
	if err != nil {
		return fmt.Errorf("create a folder to clone into: %w", err)
	}
	defer os.RemoveAll(tmp)
	work := filepath.Join(tmp, "repo")
	if err := m.git.Clone(ctx, src.URL, src.Branch, work); err != nil {
		return err
	}
	if err := os.Rename(work, clone); err != nil {
		return fmt.Errorf("move the clone into place: %w", err)
	}
	return nil
}
