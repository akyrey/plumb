package configsource

import (
	"bytes"
	"context"
	"os/exec"
	"testing"
	"time"
)

// The grandchild (ping) holds the output pipe open, so Run returns early
// only when the whole tree is killed.
func TestIsolateKillsTheProcessTree(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "cmd", "/c", "ping -n 60 127.0.0.1")
	isolate(cmd)
	cmd.WaitDelay = 40 * time.Second
	var out bytes.Buffer
	cmd.Stdout = &out
	start := time.Now()
	if err := cmd.Run(); err == nil {
		t.Fatal("want an error from the killed command")
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("Run took %s: the child process was left running", took)
	}
}
