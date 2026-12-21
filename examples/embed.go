// Package examples embeds the example team config. plumb copies it into a
// managed folder when no team config has been set up yet, so it always
// starts with something the UI can edit.
package examples

import (
	"embed"
	"io/fs"
)

//go:embed team-config
var files embed.FS

// TeamConfig returns the example team config: plumb.yaml and queries/.
func TeamConfig() fs.FS {
	sub, err := fs.Sub(files, "team-config")
	if err != nil {
		panic(err) // the directory is embedded above
	}
	return sub
}
