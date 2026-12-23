// Package website holds the static site, compiled into the binary.
package website

import (
	"embed"
	"io/fs"
)

// The committed build/index.html is a placeholder that the image build replaces
// with the real site. Without "all:", Go would skip SvelteKit's _app directory.
//
//go:embed all:build
var embedded embed.FS

// Files returns the site with index.html at its root.
func Files() fs.FS {
	files, err := fs.Sub(embedded, "build")
	if err != nil {
		panic(err) // Only possible if "build" is not a valid path.
	}
	return files
}
