package configsource

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Timeouts for git, which may wait on the network.
const (
	cloneTimeout = 2 * time.Minute
	fetchTimeout = 45 * time.Second
	localTimeout = 15 * time.Second
)

// gitFallbackPaths are tried when git is not on PATH, which is the usual
// case for the desktop app launched from Finder or the Dock.
var gitFallbackPaths = []string{"/opt/homebrew/bin/git", "/usr/local/bin/git", "/usr/bin/git"}

// ErrNoGit means the git command could not be found.
var ErrNoGit = errors.New("git is not installed (or not on PATH): install git to use a git repository as team config")

// Git runs the system git command. It uses the user's own git setup (SSH
// agent, credential helpers), but never prompts: a repository that needs a
// password it doesn't have fails instead of hanging.
type Git struct {
	// Bin is the git executable; found on PATH (or a usual place) when empty.
	Bin string
}

func (g Git) bin() (string, error) {
	if g.Bin != "" {
		return g.Bin, nil
	}
	if p, err := exec.LookPath("git"); err == nil {
		return p, nil
	}
	for _, p := range gitFallbackPaths {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	return "", ErrNoGit
}

// run runs git with args in dir (no dir when empty) and returns its output.
func (g Git) run(ctx context.Context, timeout time.Duration, dir string, args ...string) (string, error) {
	bin, err := g.bin()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = gitEnv(os.Environ())
	// No terminal for ssh to ask on (host keys, passphrases), and the whole
	// process tree is stopped at the deadline (git_unix.go, git_windows.go).
	isolate(cmd)
	// ssh or a remote helper left running must not keep Run waiting.
	cmd.WaitDelay = waitDelay
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("git %s: timed out after %s", args[0], timeout)
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", args[0], msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// waitDelay is how long Run waits for output pipes after git has exited or
// been killed.
const waitDelay = 5 * time.Second

// repoEnvVars point git at another repository. Inherited from a git hook,
// say, they would aim reset --hard and clean -fdx at the wrong one.
var repoEnvVars = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR",
	"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE",
}

// gitEnv is environ without repoEnvVars, plus what keeps git quiet and safe.
func gitEnv(environ []string) []string {
	out := make([]string, 0, len(environ)+4)
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(repoEnvVars, name) {
			out = append(out, kv)
		}
	}
	return append(out,
		"GIT_TERMINAL_PROMPT=0",             // no username/password prompt
		"GCM_INTERACTIVE=never",             // nor from Git Credential Manager
		"GIT_ALLOW_PROTOCOL=https:ssh:file", // matches allowedSchemes
		"LC_ALL=C",                          // messages in English, for the UI
	)
}

// Clone makes a shallow clone of url (branch, or the default branch) in dir.
func (g Git) Clone(ctx context.Context, url, branch, dir string) error {
	args := []string{"clone", "--depth", "1", "--single-branch", "--no-tags"}
	if branch != "" {
		args = append(args, "--branch", branch)
	}
	args = append(args, "--", url, dir)
	_, err := g.run(ctx, cloneTimeout, "", args...)
	return err
}

// Pull brings the clone in dir to the latest commit of branch (or of the
// remote's default branch), discarding anything changed locally: the clone
// belongs to plumb and is never edited.
func (g Git) Pull(ctx context.Context, branch, dir string) error {
	ref := branch
	if ref == "" {
		ref = "HEAD"
	}
	if _, err := g.run(ctx, fetchTimeout, dir, "fetch", "--depth", "1", "--no-tags", "origin", "--", ref); err != nil {
		return err
	}
	if _, err := g.run(ctx, localTimeout, dir, "reset", "--hard", "--quiet", "FETCH_HEAD"); err != nil {
		return err
	}
	_, err := g.run(ctx, localTimeout, dir, "clean", "-fdx", "--quiet")
	return err
}

// Revision returns the short id of the commit checked out in dir.
func (g Git) Revision(ctx context.Context, dir string) (string, error) {
	return g.run(ctx, localTimeout, dir, "rev-parse", "--short", "HEAD")
}
