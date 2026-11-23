// Package web embeds the built front end into the executable.
package web

import (
	"embed"
	"io/fs"
)

// dist/.gitkeep is tracked so Go builds and tests work before any npm build.
//
//go:embed all:dist
var dist embed.FS

// Messages is the catalog of operator messages, English for the back end and
// translations for the console, which imports the same file.
//
//go:embed src/messages.json
var Messages []byte

// Dist returns the built front end rooted at its output directory.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // The path is fixed at compile time.
	}
	return sub
}
