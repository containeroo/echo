// Package assets provides the shared Echo wordmark without the administrator UI.
package assets

import _ "embed"

// Logo is the bundled, self-contained Echo SVG.
//
//go:embed logo.svg
var Logo string

// Icon is the same theme-aware favicon served by the application.
//
//go:embed echo.svg
var Icon string
