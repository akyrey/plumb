package configsource

import (
	"slices"
	"testing"
)

func TestGitEnvDropsRepositoryVariables(t *testing.T) {
	env := gitEnv([]string{"HOME=/h", "GIT_DIR=/elsewhere/.git", "GIT_WORK_TREE=/elsewhere", "SSH_AUTH_SOCK=/s", "GIT_INDEX_FILE=/i"})
	for _, dropped := range []string{"GIT_DIR=/elsewhere/.git", "GIT_WORK_TREE=/elsewhere", "GIT_INDEX_FILE=/i"} {
		if slices.Contains(env, dropped) {
			t.Errorf("%s must not reach git", dropped)
		}
	}
	for _, kept := range []string{"HOME=/h", "SSH_AUTH_SOCK=/s", "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https:ssh:file"} {
		if !slices.Contains(env, kept) {
			t.Errorf("missing %s in %v", kept, env)
		}
	}
}
