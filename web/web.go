// Package web embeds the administrator HTML templates and styles into the binary.
package web

import (
	"embed"
	"io/fs"
)

// embedded contains the bundled administrator templates and static files.
//
//go:embed templates/layouts/*.html templates/components/*.html templates/pages/*.html static/css/*.css static/assets/*.svg static/js/app.js static/js/scalar.js static/js/api-reference.js
var embedded embed.FS

// Assets is the read-only filesystem served by the Echo.
var Assets fs.FS = embedded
