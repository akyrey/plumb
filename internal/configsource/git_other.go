//go:build !unix

package configsource

import "os/exec"

// isolate is a no-op where sessions and process groups don't exist; the
// deadline still kills git itself.
func isolate(*exec.Cmd) {}
