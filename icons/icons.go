// Package icons provides Echo's embedded receiver icon collection.
package icons

import "embed"

// Assets contains the bundled SVG artwork and its attribution notices.
//
//go:embed *.svg
var Assets embed.FS
