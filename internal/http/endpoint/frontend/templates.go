package frontend

import (
	"fmt"
	"html/template"
	"io/fs"
	"path"
	"strings"

	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/web"
)

// parseTemplates clones the shared layout for each independent page at startup.
func parseTemplates(assets fs.FS, funcs template.FuncMap) (map[string]*template.Template, error) {
	base, err := template.New("base").Funcs(funcs).ParseFS(assets, "templates/layouts/*.html", "templates/components/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse shared templates: %w", err)
	}

	if _, err := base.Parse(web.StatusBadge); err != nil {
		return nil, fmt.Errorf("parse badge preview: %w", err)
	}

	files, err := fs.Glob(assets, "templates/pages/*.html")
	if err != nil {
		return nil, fmt.Errorf("list pages: %w", err)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no page templates found")
	}

	pages := make(map[string]*template.Template, len(files))
	for _, file := range files {
		page, err := base.Clone()
		if err != nil {
			return nil, fmt.Errorf("clone shared templates: %w", err)
		}

		if _, err := page.ParseFS(assets, file); err != nil {
			return nil, fmt.Errorf("parse page %q: %w", file, err)
		}

		content := page.Lookup("content")
		if !hasPageContent(content) {
			return nil, fmt.Errorf("page %q has no content block", file)
		}

		name := strings.TrimSuffix(path.Base(file), ".html")
		pages[name] = page
	}

	return pages, nil
}

// pageNavigation selects the sidebar link for the current resource and scope.
func pageNavigation(view pageView) string {
	data := view.layout()
	switch data.Page {
	case "dashboard", "signal-detail", "ping-token":
		return "signals"
	case "receivers", "secrets":
		if data.Global {
			return "global-" + data.Page
		}
		return data.Page
	case "group-settings":
		return "settings"
	case "api-tokens":
		if data.GroupID != "" {
			return "group-tokens"
		}
		if tokens, ok := view.(*tokenData); ok && tokens.TokenKind == apitoken.AllKinds {
			return "instance-tokens"
		}
		return "personal-tokens"
	case "history", "groups", "users", "system", "maintenance", "password":
		return data.Page
	default:
		return ""
	}
}

// hasPageContent reports whether the page defines a nonempty content block.
func hasPageContent(content *template.Template) bool {
	return content != nil &&
		content.Tree != nil &&
		strings.TrimSpace(content.Tree.Root.String()) != ""
}
