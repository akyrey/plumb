//go:build !desktop

package main

import "errors"

// desktopBuild reports whether this binary includes the native window
// (built with -tags desktop, see `make desktop`).
const desktopBuild = false

func desktop([]string) error {
	return errors.New("this plumb was built without the desktop app: build it with `make desktop`")
}
