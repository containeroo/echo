package endpoint

import (
	"context"
	"net/http"
	"text/template"

	"github.com/containeroo/echo/internal/security"
	themes "github.com/containeroo/themekit"
)

// accountTheme selects the account preference, falling back when a custom theme has been removed.
func (p *Pages) accountTheme(ctx context.Context, name string) themes.Theme {
	fallback, _ := themes.Find(p.catalog, themes.DefaultTheme)
	if name == "" {
		return fallback
	}

	title, err := p.store.Theme(ctx, name)
	if err != nil {
		p.logger.Error("read theme preference",
			"event", "theme_read_failed",
			"error_kind", security.ErrorKind(err),
		)
	}

	if theme, ok := themes.Find(p.catalog, title); ok {
		return theme
	}

	return fallback
}

// SaveTheme records a catalog selection for the authenticated local account.
func (p *Pages) SaveTheme(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(w, r, maxFormBodySize); err != nil {
		p.formProblem(r, w, http.StatusBadRequest, "Invalid theme form.", nil)
		return
	}

	theme, ok := themes.Find(p.catalog, r.PostForm.Get("theme"))
	if !ok {
		p.formProblem(r, w, http.StatusBadRequest, "Unknown theme.", nil)
		return
	}

	if err := p.store.SaveTheme(r.Context(), currentUser(r).Name, theme.Title); err != nil {
		p.failure(r, w, err, "Unable to save theme.")
		return
	}

	p.redirect(w, r, "/preferences")
}

// ThemeStylesheet serves only validated catalog colors under the existing same-origin style policy.
func (p *Pages) ThemeStylesheet(w http.ResponseWriter, r *http.Request) {
	theme, ok := themes.Find(p.catalog, r.URL.Query().Get("name"))
	if !ok {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "text/css; charset=utf-8")

	if err := palette.Execute(w, theme); err != nil {
		p.logger.Error("write theme stylesheet",
			"event", "theme_write_failed",
			"error_kind", security.ErrorKind(err),
		)
	}
}

// palette renders validated theme colors as a same-origin stylesheet.
var palette = template.Must(template.New("palette").Parse(`
:root {
 color-scheme: {{.ColorScheme}};
 {{with .Colors}}
 --palette-background: {{.Background}};
 --palette-surface: {{.Surface}};
 --palette-text: {{.Text}};
 --palette-muted: {{.TextSecondary}};
 --palette-border: {{.Border}};
 --palette-control: {{.BorderStrong}};
 --palette-accent: {{.Accent}};
 --palette-on-accent: {{.SelectionText}};
 --palette-success: {{.Success}};
 --palette-danger: {{.Danger}};
 --palette-waiting: {{.TextTertiary}};
}
::selection {color: {{.SelectionText}};background: {{.SelectionBackground}}}
{{end}}`))
