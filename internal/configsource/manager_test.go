package configsource

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/akyrey/plumb/examples"
	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/personal"
)

func newManager(t *testing.T) *Manager {
	t.Helper()
	store, err := personal.Open(context.Background(), filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return NewManager(t.TempDir(), store, examples.TeamConfig(), Git{})
}

func TestManagedIsSeededFromTheExampleWithoutSSO(t *testing.T) {
	m := newManager(t)
	p, err := m.Prepare(context.Background(), Managed(), true)
	if err != nil {
		t.Fatal(err)
	}
	if p.Dir != m.ManagedDir() {
		t.Errorf("dir = %s, want %s", p.Dir, m.ManagedDir())
	}
	cfg, err := config.Load(p.Dir)
	if err != nil {
		t.Fatalf("the seeded config must be valid: %v", err)
	}
	if cfg.SSO.StartURL != "" {
		t.Errorf("the example's placeholder sso section must be left out, got %+v", cfg.SSO)
	}
	if len(cfg.Queries) == 0 {
		t.Error("the example Saved Queries must be copied")
	}
	data, _ := os.ReadFile(config.MainPath(p.Dir))
	if !strings.Contains(string(data), "# Team configuration for plumb") {
		t.Error("the example's comments must be kept")
	}
}

func TestManagedKeepsEdits(t *testing.T) {
	m := newManager(t)
	ctx := context.Background()
	p, err := m.Prepare(ctx, Managed(), true)
	if err != nil {
		t.Fatal(err)
	}
	edited := []byte("logGroupPattern: \"/{env}/x/{app}\"\n")
	if err := os.WriteFile(config.MainPath(p.Dir), edited, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Prepare(ctx, Managed(), true); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(config.MainPath(p.Dir)); string(got) != string(edited) {
		t.Errorf("an existing plumb.yaml must not be replaced, got %s", got)
	}
}

func TestFolderNeedsPlumbYAML(t *testing.T) {
	m := newManager(t)
	dir := t.TempDir()
	if _, err := m.Prepare(context.Background(), Folder(dir), true); err == nil || !strings.Contains(err.Error(), "no plumb.yaml") {
		t.Errorf("empty folder: %v", err)
	}
	if err := os.WriteFile(config.MainPath(dir), []byte("x: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, err := m.Prepare(context.Background(), Folder(dir), true); err != nil || p.Dir != dir {
		t.Errorf("folder: %+v, %v", p, err)
	}
}

func TestChosenRoundTrip(t *testing.T) {
	m := newManager(t)
	ctx := context.Background()
	if _, ok, err := m.Chosen(ctx); ok || err != nil {
		t.Fatalf("nothing chosen yet: ok=%v err=%v", ok, err)
	}
	src := Source{Kind: KindGit, URL: "git@github.com:acme/cfg.git", Branch: "main"}
	if err := m.Remember(ctx, src); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := m.Chosen(ctx); !ok || err != nil || got != src {
		t.Errorf("Chosen = %+v, %v, %v", got, ok, err)
	}
}

// gitRepo makes a repository holding the example config under subdir.
func gitRepo(t *testing.T, subdir string) string {
	t.Helper()
	if _, err := (Git{}).bin(); err != nil {
		t.Skip(err)
	}
	repo := t.TempDir()
	if err := os.CopyFS(filepath.Join(repo, subdir), examples.TeamConfig()); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "init", "--quiet", "--initial-branch", "main")
	commitAll(t, repo, "initial")
	return repo
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	base := []string{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}
	cmd := exec.Command("git", append(base, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func commitAll(t *testing.T, dir, msg string) {
	t.Helper()
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "--quiet", "-m", msg)
}

func TestGitClonesAndPulls(t *testing.T) {
	repo := gitRepo(t, "plumb")
	m := newManager(t)
	ctx := context.Background()
	src, err := Source{Kind: KindGit, URL: repo, Branch: "main", Subdir: "plumb"}.Normalize()
	if err != nil {
		t.Fatal(err)
	}

	first, err := m.Prepare(ctx, src, true)
	if err != nil {
		t.Fatal(err)
	}
	if first.Revision == "" || first.SyncError != "" || !strings.HasSuffix(first.Dir, filepath.Join("repos", filepath.Base(filepath.Dir(first.Dir)), "plumb")) {
		t.Fatalf("first = %+v", first)
	}
	if _, err := config.Load(first.Dir); err != nil {
		t.Fatalf("cloned config: %v", err)
	}

	// A change pushed to the repository arrives with the next pull.
	main := filepath.Join(repo, "plumb", config.MainFile)
	data, _ := os.ReadFile(main)
	if err := os.WriteFile(main, []byte(strings.Replace(string(data), "requestSetCap: 200", "requestSetCap: 42", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	commitAll(t, repo, "cap")
	// Local edits of the clone are discarded: it is read-only.
	if err := os.WriteFile(filepath.Join(first.Dir, "stray.yaml"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	noPull, err := m.Prepare(ctx, src, false)
	if err != nil || noPull.Revision != first.Revision {
		t.Fatalf("without pull the clone must stay: %+v, %v", noPull, err)
	}
	second, err := m.Prepare(ctx, src, true)
	if err != nil || second.Revision == first.Revision {
		t.Fatalf("second = %+v, %v", second, err)
	}
	cfg, err := config.Load(second.Dir)
	if err != nil || cfg.Guardrails.RequestSetCap != 42 {
		t.Errorf("pulled config: %v, %+v", err, cfg)
	}
	if _, err := os.Stat(filepath.Join(second.Dir, "stray.yaml")); !os.IsNotExist(err) {
		t.Error("files added to the clone must be removed")
	}
}

func TestGitKeepsLastCloneWhenPullFails(t *testing.T) {
	repo := gitRepo(t, "")
	m := newManager(t)
	ctx := context.Background()
	src, _ := Source{Kind: KindGit, URL: repo}.Normalize()
	first, err := m.Prepare(ctx, src, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(repo); err != nil { // the remote went away
		t.Fatal(err)
	}
	p, err := m.Prepare(ctx, src, true)
	if err != nil || p.SyncError == "" || p.Revision != first.Revision {
		t.Errorf("offline = %+v, %v", p, err)
	}
}

func TestGitCloneFailureLeavesNothing(t *testing.T) {
	m := newManager(t)
	if _, err := (Git{}).bin(); err != nil {
		t.Skip(err)
	}
	src, _ := Source{Kind: KindGit, URL: filepath.Join(t.TempDir(), "missing")}.Normalize()
	if _, err := m.Prepare(context.Background(), src, true); err == nil || !strings.Contains(err.Error(), "git clone") {
		t.Fatalf("want a clone error, got %v", err)
	}
	if _, err := os.Stat(m.cloneDir(src)); !os.IsNotExist(err) {
		t.Error("a failed clone must leave no folder behind")
	}
}

func TestGitMissingSubdir(t *testing.T) {
	repo := gitRepo(t, "")
	m := newManager(t)
	src, _ := Source{Kind: KindGit, URL: repo, Subdir: "nope"}.Normalize()
	if _, err := m.Prepare(context.Background(), src, true); err == nil || !strings.Contains(err.Error(), "no plumb.yaml") {
		t.Errorf("missing subdir: %v", err)
	}
}

// skipWithoutSymlinks skips on Windows, where git checks links out as plain
// text files by default, so they can't lead anywhere.
func skipWithoutSymlinks(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("git for Windows doesn't create symlinks by default")
	}
}

func TestGitRefusesSymlinksOutOfTheClone(t *testing.T) {
	skipWithoutSymlinks(t)
	repo := gitRepo(t, "")
	secret := filepath.Join(t.TempDir(), "secret.yaml")
	if err := os.WriteFile(secret, []byte("name: secret\nquery: x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(repo, config.QueriesDir, "leak.yaml")); err != nil {
		t.Fatal(err)
	}
	commitAll(t, repo, "link out")
	m := newManager(t)
	src, _ := Source{Kind: KindGit, URL: repo}.Normalize()
	if _, err := m.Prepare(context.Background(), src, true); err == nil || !strings.Contains(err.Error(), "links outside the repository") {
		t.Errorf("want a refusal, got %v", err)
	}
}

func TestGitAllowsSymlinksInsideTheClone(t *testing.T) {
	skipWithoutSymlinks(t)
	repo := gitRepo(t, "real")
	if err := os.Symlink("real", filepath.Join(repo, "plumb")); err != nil {
		t.Fatal(err)
	}
	commitAll(t, repo, "alias")
	m := newManager(t)
	src, _ := Source{Kind: KindGit, URL: repo, Subdir: "plumb"}.Normalize()
	if _, err := m.Prepare(context.Background(), src, true); err != nil {
		t.Errorf("a link within the repository is fine: %v", err)
	}
}
