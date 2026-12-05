// Package webassets embeds the production Vue application into the server.
package webassets

import (
	"embed"
	"io/fs"
)

// Build the frontend with npm run build before compiling the Go server.
//
//go:embed all:dist
var files embed.FS

func Files() fs.FS {
	assets, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err)
	}
	return assets
}
