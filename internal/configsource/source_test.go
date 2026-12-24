package configsource

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeAcceptsSources(t *testing.T) {
	abs, _ := filepath.Abs("rel/team")
	tests := []struct {
		name string
		in   Source
		want Source
	}{
		{"managed drops other fields", Source{Kind: KindManaged, Path: "/x", URL: "u"}, Managed()},
		{"folder made absolute", Source{Kind: KindFolder, Path: " rel/team "}, Folder(abs)},
		{"https repo", Source{Kind: KindGit, URL: " https://github.com/acme/team-config.git ", Branch: " main ", Subdir: "/plumb/"},
			Source{Kind: KindGit, URL: "https://github.com/acme/team-config.git", Branch: "main", Subdir: "plumb"}},
		{"scp-like ssh", Source{Kind: KindGit, URL: "git@github.com:acme/team-config.git"},
			Source{Kind: KindGit, URL: "git@github.com:acme/team-config.git"}},
		{"ssh url", Source{Kind: KindGit, URL: "ssh://git@host.example/acme/cfg.git", Branch: "release/2026"},
			Source{Kind: KindGit, URL: "ssh://git@host.example/acme/cfg.git", Branch: "release/2026"}},
		{"local path", Source{Kind: KindGit, URL: abs}, Source{Kind: KindGit, URL: abs}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.in.Normalize()
			if err != nil || got != tt.want {
				t.Errorf("Normalize(%+v) = %+v, %v; want %+v", tt.in, got, err, tt.want)
			}
		})
	}
}

func TestNormalizeRejectsBadSources(t *testing.T) {
	tests := []struct {
		name    string
		in      Source
		wantErr string
	}{
		{"unknown kind", Source{Kind: "s3"}, "unknown team config source"},
		{"empty folder", Source{Kind: KindFolder, Path: "  "}, "enter the folder"},
		{"tilde folder", Source{Kind: KindFolder, Path: "~/team"}, "full path"},
		{"tilde folder, Windows", Source{Kind: KindFolder, Path: `~\team`}, "full path"},
		{"empty url", Source{Kind: KindGit}, "enter the URL"},
		{"option injection", Source{Kind: KindGit, URL: "--upload-pack=touch /tmp/x"}, "not a git repository URL"},
		{"ext transport", Source{Kind: KindGit, URL: "ext::sh -c touch% /tmp/x"}, "not a git repository URL"},
		{"plain http", Source{Kind: KindGit, URL: "http://example.com/cfg.git"}, "http:// repositories are not supported"},
		{"token in url", Source{Kind: KindGit, URL: "https://x-access-token:ghp_abc@github.com/acme/cfg.git"}, "password or token"},
		{"user in https url", Source{Kind: KindGit, URL: "https://ghp_abc@github.com/acme/cfg.git"}, "user or token"},
		{"relative url", Source{Kind: KindGit, URL: "team-config"}, "not a git repository URL"},
		{"branch option", Source{Kind: KindGit, URL: "https://example.com/cfg.git", Branch: "-x"}, "not a valid branch"},
		{"branch dots", Source{Kind: KindGit, URL: "https://example.com/cfg.git", Branch: "a..b"}, "not a valid branch"},
		{"subdir escapes", Source{Kind: KindGit, URL: "https://example.com/cfg.git", Subdir: "../../etc"}, "inside the repository"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.in.Normalize()
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Normalize(%+v) error = %v, want %q", tt.in, err, tt.wantErr)
			}
		})
	}
}

func TestReadOnlyAndDescribe(t *testing.T) {
	git := Source{Kind: KindGit, URL: "git@h:a/b.git", Branch: "main", Subdir: "plumb"}
	if !git.ReadOnly() || Managed().ReadOnly() || Folder("/x").ReadOnly() {
		t.Error("only git sources are read-only")
	}
	if got := git.Describe(); got != "git@h:a/b.git (main) /plumb" {
		t.Errorf("Describe = %q", got)
	}
	if got := Folder("/team").Describe(); got != "/team" {
		t.Errorf("Describe = %q", got)
	}
}
