package frontend

import (
	"cmp"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/containeroo/echo/internal/signal"
)

// signalFilter holds the dashboard selectors independent of the search term.
type signalFilter struct {
	// Status is empty for all states.
	Status signal.Status
	// Label restricts results to one exact key and value.
	Label *labelFilter
}

// labelFilter identifies a label even when its value contains a separator.
type labelFilter struct {
	// Key is the case-sensitive label name.
	Key string
	// Value is the exact stored value.
	Value string
}

// parseSignalFilter ignores unknown statuses and malformed label pairs.
func parseSignalFilter(query url.Values) signalFilter {
	var filter signalFilter
	switch status := signal.Status(query.Get("status")); status {
	case signal.Active, signal.Waiting, signal.Missing, signal.Paused:
		filter.Status = status
	}

	raw := query.Get("label")
	if raw == "" {
		return filter
	}

	var pair []string
	if err := json.Unmarshal([]byte(raw), &pair); err != nil || len(pair) != 2 {
		return filter
	}
	filter.Label = &labelFilter{Key: pair[0], Value: pair[1]}
	return filter
}

// matches tests the exact selectors before running free-text search.
func (f signalFilter) matches(record *signal.Record) bool {
	if f.Status != "" && f.Status != record.Status {
		return false
	}
	if f.Label == nil {
		return true
	}

	value, ok := record.Labels[f.Label.Key]
	return ok && value == f.Label.Value
}

// dashboard collects counts and label choices before applying any filters.
func (req listRequest) dashboard(v *dashboardData) {
	filter := parseSignalFilter(req.query)
	v.Counts = map[string]int{"total": len(v.Signals)}
	labels := make(map[labelFilter]struct{})
	if filter.Label != nil {
		labels[*filter.Label] = struct{}{}
	}

	for i := range v.Signals {
		record := &v.Signals[i]
		v.Counts[string(record.Status)]++

		for key, value := range record.Labels {
			labels[labelFilter{Key: key, Value: value}] = struct{}{}
		}
	}

	v.LabelOptions = make(map[string]string, len(labels))
	for label := range labels {
		id, _ := json.Marshal([2]string{label.Key, label.Value})
		v.LabelOptions[string(id)] = label.Key + "=" + label.Value
	}

	var include func(*signal.Record) bool
	if filter.Status != "" || filter.Label != nil {
		include = filter.matches
	}
	v.Signals = filteredPage(req, "signals", v.Signals, include, signalSearchText, signalOrder)
}

// signalSearchText includes receiver names and key=value labels.
func signalSearchText(r *signal.Record) string {
	var text strings.Builder
	text.Grow(len(r.Title) + len(r.GroupName) + len(r.Description) + 2)
	text.WriteString(r.Title)
	text.WriteByte(' ')
	text.WriteString(r.GroupName)
	text.WriteByte(' ')
	text.WriteString(r.Description)
	for _, badge := range r.ReceiverBadges {
		text.WriteByte(' ')
		text.WriteString(badge.Name)
	}
	for key, value := range r.Labels {
		text.WriteByte(' ')
		text.WriteString(key)
		text.WriteByte('=')
		text.WriteString(value)
	}
	return text.String()
}

// signalOrder resolves the selected column once per dashboard request.
func signalOrder(column string) listOrder[signal.Record] {
	switch column {
	case "signal":
		return textOrder(func(r *signal.Record) string { return r.Title })
	case "group":
		return textOrder(func(r *signal.Record) string { return r.GroupName })
	case "status":
		return textOrder(func(r *signal.Record) string { return string(r.Status) })
	case "last_ping":
		return nativeOrder(func(a, b *signal.Record) int { return compareOptionalTime(a.LastPing, b.LastPing) })
	case "grace":
		return nativeOrder(func(a, b *signal.Record) int { return cmp.Compare(a.GracePeriod, b.GracePeriod) })
	case "schedule":
		return nativeOrder(compareSchedules)
	}
	return listOrder[signal.Record]{}
}

// compareSchedules orders cron expressions before fixed intervals.
func compareSchedules(a, b *signal.Record) int {
	switch {
	case a.Cron == "" && b.Cron == "":
		return cmp.Compare(a.ExpectedEvery, b.ExpectedEvery)
	case a.Cron == "":
		return 1
	case b.Cron == "":
		return -1
	default:
		return strings.Compare(a.Cron, b.Cron)
	}
}
