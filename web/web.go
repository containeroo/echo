// Package web embeds the admin interface and public status templates.
package web

import (
	"embed"
	"io/fs"
)

// embedded contains the bundled administrator templates and static files.
//
//go:embed templates/layouts/*.html templates/components/*.html templates/pages/*.html static/css/*.css static/assets/*.svg static/assets/*.png
//go:embed static/js/app.js static/js/scalar.js static/js/api-reference.js
var embedded embed.FS

// Assets provides the admin templates and static files.
var Assets fs.FS = embedded

// StatusPage is the standalone public page rendered without the admin layout.
//
//go:embed templates/public/status.html
var StatusPage string

// StatusBadge is shared by public badges and their editor previews.
//
//go:embed templates/public/badge.svg
var StatusBadge string
