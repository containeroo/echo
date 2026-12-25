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

// pageNavigation maps a view to its workspace tab and administrative context.
func pageNavigation(view pageView) (activeNav, workspaceContext string) {
	data := view.layout()
	switch data.Page {
	case "dashboard", "signal-detail", "ping-token":
		return "signals", ""
	case "receivers":
		return scopedPageNavigation(data.Global, "receivers", "Instance / Global receivers")
	case "secrets":
		return scopedPageNavigation(data.Global, "secrets", "Instance / Global secrets")
	case "history":
		return "history", ""
	case "api-tokens":
		return tokenPageNavigation(view)
	case "group-settings":
		return "settings", ""
	case "groups":
		return "", "Instance / Groups"
	case "users":
		return "", "Instance / Users"
	case "system":
		return "", "Instance / System"
	case "maintenance":
		return "", "Instance / Maintenance"
	default:
		return "", ""
	}
}

// scopedPageNavigation distinguishes group resources from instance administration.
func scopedPageNavigation(global bool, tab, workspaceContext string) (string, string) {
	if global {
		return "", workspaceContext
	}
	return tab, ""
}

// tokenPageNavigation distinguishes group, instance and personal token management.
func tokenPageNavigation(view pageView) (string, string) {
	if view.layout().GroupID != "" {
		return "settings", ""
	}

	if tokens, ok := view.(*tokenData); ok && tokens.TokenKind == apitoken.AllKinds {
		return "", "Instance / API tokens"
	}

	return "", "Account / API tokens"
}

// hasPageContent reports whether the page defines a nonempty content block.
func hasPageContent(content *template.Template) bool {
	return content != nil &&
		content.Tree != nil &&
		strings.TrimSpace(content.Tree.Root.String()) != ""
}
