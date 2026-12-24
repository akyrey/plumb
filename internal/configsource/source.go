// Package configsource decides where the team config comes from (see
// docs/adr/0007): a folder plumb manages itself (seeded from the example
// config), a folder the user points at, or a git repository plumb clones
// and keeps up to date, read-only.
package configsource

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

// Kind is where a team config comes from.
type Kind string

const (
	// KindManaged is the folder plumb owns under its data directory. It is
	// created from the example config the first time it is needed.
	KindManaged Kind = "managed"
	// KindFolder is a folder the user chose, usually a clone they commit from.
	KindFolder Kind = "folder"
	// KindGit is a git repository plumb clones and pulls. It is read-only:
	// changes are made in the repository, never through plumb.
	KindGit Kind = "git"
)

// Source says where the team config comes from.
type Source struct {
	Kind Kind `json:"kind"`
	// Path is the folder of a KindFolder source.
	Path string `json:"path,omitempty"`
	// URL, Branch and Subdir locate a KindGit source. An empty Branch is
	// the remote's default branch; Subdir is the folder holding plumb.yaml.
	URL    string `json:"url,omitempty"`
	Branch string `json:"branch,omitempty"`
	Subdir string `json:"subdir,omitempty"`
}

// Managed is the source used until the user picks another.
func Managed() Source { return Source{Kind: KindManaged} }

// Folder is a source reading the team config in dir.
func Folder(dir string) Source { return Source{Kind: KindFolder, Path: dir} }

// ReadOnly reports whether plumb must not write to the source.
func (s Source) ReadOnly() bool { return s.Kind == KindGit }

// Describe names the source for people: a path or a repository.
func (s Source) Describe() string {
	switch s.Kind {
	case KindFolder:
		return s.Path
	case KindGit:
		d := s.URL
		if s.Branch != "" {
			d += " (" + s.Branch + ")"
		}
		if s.Subdir != "" {
			d += " /" + s.Subdir
		}
		return d
	default:
		return "plumb's own team config"
	}
}

var (
	// branchRE allows the usual branch and tag names; no leading dash, so a
	// branch can never be read as a git option.
	branchRE = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_./-]*$`)
	// scpLikeRE matches git's user@host:path form of SSH URLs.
	scpLikeRE = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9.-]+:.+$`)
)

// allowedSchemes are the git transports plumb accepts. Plain http and git://
// carry no authentication of the server, and ext:: runs commands.
var allowedSchemes = map[string]bool{"https": true, "ssh": true, "file": true}

// Normalize checks s and returns it cleaned up: trimmed values, an absolute
// folder path, and only the fields its kind uses.
func (s Source) Normalize() (Source, error) {
	switch s.Kind {
	case KindManaged:
		return Managed(), nil
	case KindFolder:
		return normalizeFolder(s)
	case KindGit:
		return normalizeGit(s)
	default:
		return Source{}, fmt.Errorf("unknown team config source %q (want managed, folder or git)", s.Kind)
	}
}

func normalizeFolder(s Source) (Source, error) {
	p := strings.TrimSpace(s.Path)
	if p == "" {
		return Source{}, errors.New("enter the folder that contains plumb.yaml")
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return Source{}, errors.New("write the folder as a full path: ~ is not expanded")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return Source{}, fmt.Errorf("resolve %s: %w", p, err)
	}
	return Folder(abs), nil
}

func normalizeGit(s Source) (Source, error) {
	out := Source{
		Kind:   KindGit,
		URL:    strings.TrimSpace(s.URL),
		Branch: strings.TrimSpace(s.Branch),
		Subdir: strings.Trim(strings.TrimSpace(filepath.ToSlash(s.Subdir)), "/"),
	}
	if err := checkRepoURL(out.URL); err != nil {
		return Source{}, err
	}
	if out.Branch != "" && (!branchRE.MatchString(out.Branch) || strings.Contains(out.Branch, "..")) {
		return Source{}, fmt.Errorf("branch %q is not a valid branch or tag name", out.Branch)
	}
	if out.Subdir != "" && !filepath.IsLocal(filepath.FromSlash(out.Subdir)) {
		return Source{}, fmt.Errorf("folder %q must be a path inside the repository", out.Subdir)
	}
	return out, nil
}

// checkRepoURL accepts https://, ssh://, file:// and user@host:path URLs
// and absolute local paths. Credentials are refused: they would be stored
// and shown in plain text, and git's credential helpers or SSH keys do it.
func checkRepoURL(raw string) error {
	if raw == "" {
		return errors.New("enter the URL of the git repository")
	}
	if strings.HasPrefix(raw, "-") || strings.ContainsFunc(raw, isSpaceOrControl) {
		return fmt.Errorf("%q is not a git repository URL", raw)
	}
	if filepath.IsAbs(raw) || (scpLikeRE.MatchString(raw) && !strings.Contains(raw, "://")) {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return fmt.Errorf("%q is not a git repository URL: use https://…, ssh://… or git@host:path", raw)
	}
	if !allowedSchemes[u.Scheme] {
		return fmt.Errorf("%s:// repositories are not supported: use https://, ssh:// or git@host:path", u.Scheme)
	}
	if _, hasPassword := u.User.Password(); hasPassword {
		return errors.New("don't put a password or token in the URL: plumb uses git's credential helper and SSH keys")
	}
	if u.Scheme == "https" && u.User != nil {
		return errors.New("don't put a user or token in the URL: plumb uses git's credential helper")
	}
	return nil
}

func isSpaceOrControl(r rune) bool { return r <= ' ' || r == 0x7f }
