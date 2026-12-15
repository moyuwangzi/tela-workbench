// Package webui holds the built web page (the Vue app in frontend/, built by `make frontend` into dist/),
// embedded in the binary so an install is one file plus its data.
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS is the built page: index.html and static/… (empty but for .gitkeep until the frontend is built).
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // the embed pattern guarantees the folder
	}
	return sub
}
