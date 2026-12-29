package frontend

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

const (
	// defaultPageSize bounds an initial resource list.
	defaultPageSize = 25
	// sizeCookie shares the selected row count between lists.
	sizeCookie = "echo-page-size"
)

// listPage describes a single table within a potentially multi-table response.
type listPage struct {
	// Name scopes controls and URL parameters.
	Name string
	// Total and Matches count authorized rows before and after filtering.
	Total, Matches int
	// Number and Pages use one-based numbering even for an empty result.
	Number, Pages int
	// Size is the requested page capacity.
	Size int
	// First and Last delimit the displayed range, or zero when empty.
	First, Last int
	// Previous and Next preserve other filters for ordinary browser navigation.
	Previous, Next string
}

// List looks up the metadata for a resource table.
func (d layoutData) List(name string) listPage {
	return d.Lists[name]
}

// listRequest keeps all tables in one response on the same page size.
type listRequest struct {
	// layout receives the metadata alongside each rendered slice.
	layout *layoutData
	// query contains independently scoped filters and page numbers.
	query url.Values
	// size is restricted to the choices offered by the UI.
	size int
}

// paginate prepares list views after authorization and before template execution.
func paginate(r *http.Request, view pageView) {
	d := view.layout()
	d.Lists = make(map[string]listPage)
	req := listRequest{layout: d, query: r.URL.Query(), size: defaultPageSize}
	if cookie, err := r.Cookie(sizeCookie); err == nil {
		switch cookie.Value {
		case "10", "25", "50", "100":
			req.size, _ = strconv.Atoi(cookie.Value)
		}
	}
	switch v := view.(type) {
	case *dashboardData:
		req.dashboard(v)
	case *usersData:
		req.accounts(v)
	case *receiversData:
		req.receivers(v)
	case *groupsData:
		v.ManagedGroups = resourcePage(req, "groups", v.ManagedGroups, groupFields)
	case *groupSettingsData:
		v.Members = resourcePage(req, "members", v.Members, memberFields)
	case *secretsData:
		v.Secrets = resourcePage(req, "secrets", v.Secrets, secretFields)
	case *tokenData:
		v.APITokens = resourcePage(req, "api-tokens", v.APITokens, tokenFields)
	case *historyData:
		v.Executions.Runs = pageSlice(req, "executions", v.Executions.Runs, len(v.Executions.Runs))
		for i := range v.MetricCharts {
			chart := &v.MetricCharts[i]
			name := "metric-" + strconv.Itoa(i)
			chart.Reported = pageSlice(req, name, chart.Samples, len(chart.Samples))
			chart.Pager = d.List(name)
		}
	}
}

// listPrefix keeps the original dashboard URLs and isolates secondary lists.
func listPrefix(name string) string {
	if name == "signals" {
		return ""
	}
	return name + "-"
}

// pageSlice clamps stale or untrusted page numbers before computing offsets.
func pageSlice[T any](req listRequest, name string, rows []T, total int) []T {
	n, _ := strconv.Atoi(req.query.Get(listPrefix(name) + "page"))
	pages := max(1, (len(rows)+req.size-1)/req.size)
	n = min(max(1, n), pages)
	start := (n - 1) * req.size
	end := min(start+req.size, len(rows))

	meta := listPage{
		Name:    name,
		Size:    req.size,
		Number:  n,
		Pages:   pages,
		Total:   total,
		Matches: len(rows),
		Last:    end,
	}

	if end > start {
		meta.First = start + 1
	}

	if n > 1 {
		meta.Previous = req.pageLink(name, n-1)
	}

	if n < pages {
		meta.Next = req.pageLink(name, n+1)
	}

	req.layout.Lists[name] = meta

	return rows[start:end]
}

// listFields exposes searchable public text and the selected sort key.
type listFields[T any] func(T, string) (string, string)

// resourcePage filters before ordering and keeps the repository order for ties.
func resourcePage[T any](req listRequest, name string, rows []T, fields listFields[T]) []T {
	prefix := listPrefix(name)
	text := strings.ToLower(strings.TrimSpace(req.query.Get(prefix + "q")))
	column := req.query.Get(prefix + "sort")
	if text == "" && column == "" {
		return pageSlice(req, name, rows, len(rows))
	}

	type match struct {
		index int
		key   string
	}

	matches := make([]match, 0, len(rows))
	for i, row := range rows {
		search, key := fields(row, column)
		if text != "" && !strings.Contains(strings.ToLower(search), text) {
			continue
		}

		matches = append(matches, match{i, strings.ToLower(key)})
	}

	if column != "" {
		desc := req.query.Get(prefix+"desc") == "1"
		slices.SortStableFunc(matches, func(a, b match) int {
			if desc {
				return strings.Compare(b.key, a.key)
			}
			return strings.Compare(a.key, b.key)
		})
	}

	page := pageSlice(req, name, matches, len(rows))
	result := make([]T, len(page))
	for i, m := range page {
		result[i] = rows[m.index]
	}

	return result
}

// pageLink keeps filters and sibling page numbers intact when JavaScript is unavailable.
func (req listRequest) pageLink(name string, n int) string {
	params := make(url.Values, len(req.query))
	maps.Copy(params, req.query)
	params.Set(listPrefix(name)+"page", strconv.Itoa(n))

	return "?" + params.Encode()
}
