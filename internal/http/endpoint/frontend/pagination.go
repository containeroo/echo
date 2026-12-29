package frontend

import (
	"cmp"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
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
	// SortColumn is the stable identifier for both current and saved queries.
	SortColumn string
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
		v.ManagedGroups = resourcePage(req, "groups", v.ManagedGroups, groupSearchText, groupOrder)
	case *groupSettingsData:
		v.Members = resourcePage(req, "members", v.Members, memberSearchText, memberOrder)
	case *secretsData:
		v.Secrets = resourcePage(req, "secrets", v.Secrets, secretSearchText, secretOrder)
	case *tokenData:
		v.APITokens = resourcePage(req, "api-tokens", v.APITokens, tokenSearchText, tokenOrder)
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
		Name:       name,
		SortColumn: sortColumn(req.query.Get(listPrefix(name) + "sort")),
		Size:       req.size,
		Number:     n,
		Pages:      pages,
		Total:      total,
		Matches:    len(rows),
		Last:       end,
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

// listOrder selects a text key or a native comparison for a single column.
type listOrder[T any] struct {
	// text is normalized once per matching row.
	text func(*T) string
	// compare handles durations, counts and timestamps without string conversion.
	compare func(*T, *T) int
}

// textOrder sorts public text without regard to case.
func textOrder[T any](key func(*T) string) listOrder[T] {
	return listOrder[T]{text: key}
}

// nativeOrder compares values in their original types.
func nativeOrder[T any](compare func(*T, *T) int) listOrder[T] {
	return listOrder[T]{compare: compare}
}

// compareOptionalTime places missing dates last in ascending order.
func compareOptionalTime(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	default:
		return a.Compare(*b)
	}
}

// sortColumn also accepts the heading text stored by older saved views.
func sortColumn(value string) string {
	switch value {
	case "OIDC subject", "Proxy username":
		return "subject"
	}
	return strings.ReplaceAll(strings.ToLower(value), " ", "_")
}

// resourcePage applies text search across the entire authorized list.
func resourcePage[T any](
	req listRequest,
	name string,
	rows []T,
	search func(*T) string,
	order func(string) listOrder[T],
) []T {
	return filteredPage(req, name, rows, nil, search, order)
}

// filteredPage keeps row indices until the requested page is known.
func filteredPage[T any](
	req listRequest,
	name string,
	rows []T,
	include func(*T) bool,
	search func(*T) string,
	order func(string) listOrder[T],
) []T {
	prefix := listPrefix(name)
	text := strings.ToLower(strings.TrimSpace(req.query.Get(prefix + "q")))
	column := sortColumn(req.query.Get(prefix + "sort"))
	if include == nil && text == "" && column == "" {
		return pageSlice(req, name, rows, len(rows))
	}

	indices := make([]int, 0, len(rows))
	for i := range rows {
		if include != nil && !include(&rows[i]) {
			continue
		}
		if text != "" && !strings.Contains(strings.ToLower(search(&rows[i])), text) {
			continue
		}
		indices = append(indices, i)
	}

	if column != "" {
		order(column).sort(rows, indices, req.query.Get(prefix+"desc") == "1")
	}

	page := pageSlice(req, name, indices, len(rows))
	result := make([]T, len(page))
	for i, index := range page {
		result[i] = rows[index]
	}
	return result
}

// sort preserves repository order for equal keys in either direction.
func (o listOrder[T]) sort(rows []T, indices []int, descending bool) {
	if len(indices) < 2 || o.text == nil && o.compare == nil {
		return
	}

	var keys []string
	if o.text != nil {
		keys = make([]string, len(rows))
		for _, i := range indices {
			keys[i] = strings.ToLower(o.text(&rows[i]))
		}
	}

	slices.SortFunc(indices, func(i, j int) int {
		left, right := i, j
		if descending {
			left, right = j, i
		}
		if keys != nil {
			return cmp.Or(strings.Compare(keys[left], keys[right]), cmp.Compare(i, j))
		}
		return cmp.Or(o.compare(&rows[left], &rows[right]), cmp.Compare(i, j))
	})
}

// pageLink keeps filters and sibling page numbers intact when JavaScript is unavailable.
func (req listRequest) pageLink(name string, n int) string {
	params := make(url.Values, len(req.query))
	maps.Copy(params, req.query)
	params.Set(listPrefix(name)+"page", strconv.Itoa(n))

	return "?" + params.Encode()
}
