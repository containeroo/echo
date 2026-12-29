package frontend

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
)

// dashboard collects filter choices before narrowing the visible signals.
func (req listRequest) dashboard(v *dashboardData) {
	v.Counts = map[string]int{
		"total":   len(v.Signals),
		"active":  0,
		"waiting": 0,
		"missing": 0,
		"paused":  0,
	}
	v.LabelOptions = make(map[string]string)

	status := req.query.Get("status")
	if _, ok := v.Counts[status]; !ok || status == "total" {
		status = ""
	}

	label := req.query.Get("label")

	var pair []string
	if json.Unmarshal([]byte(label), &pair) != nil || len(pair) != 2 {
		label = ""
	}

	if label != "" {
		v.LabelOptions[label] = pair[0] + "=" + pair[1]
	}

	for i := range v.Signals {
		record := &v.Signals[i]
		v.Counts[string(record.Status)]++
		for key, value := range record.Labels {
			id, _ := json.Marshal([2]string{key, value})
			v.LabelOptions[string(id)] = key + "=" + value
		}
	}

	if label == "" {
		pair = nil
	}

	rows := matchingSignals(v.Signals, status, pair)

	v.Signals = resourcePage(req, "signals", rows, signalFields)

	page := v.List("signals")
	page.Total = v.Counts["total"]

	v.Lists["signals"] = page
}

// signalFields compares durations numerically and timestamps in UTC.
func signalFields(r signal.Record, column string) (string, string) {
	fields := []string{r.Title, r.GroupName, r.Description}

	for _, b := range r.ReceiverBadges {
		fields = append(fields, b.Name)
	}

	for k, v := range r.Labels {
		fields = append(fields, k+"="+v)
	}

	var key string
	switch column {
	case "Signal":
		key = r.Title
	case "Group":
		key = r.GroupName
	case "Status":
		key = string(r.Status)
	case "Last ping":
		key = timeKey(r.LastPing)
	case "Grace":
		key = fmt.Sprintf("%020d", r.GracePeriod)
	case "Schedule":
		key = "cron " + r.Cron
		if r.Cron == "" {
			key = fmt.Sprintf("interval %020d", r.ExpectedEvery)
		}
	}

	return strings.Join(fields, " "), key
}

// timeKey places absent timestamps after known dates in ascending order.
func timeKey(t *time.Time) string {
	if t == nil {
		return "~"
	}
	return t.UTC().Format("20060102150405.000000000")
}

// accounts keeps the three independently searchable administration lists separate.
func (req listRequest) accounts(v *usersData) {
	for _, u := range v.Users {
		if u.Enabled {
			v.AccountNames = append(v.AccountNames, u.Username)
		}
	}

	v.Users = resourcePage(req, "users", v.Users, userFields)

	v.Links = resourcePage(req, "identities", v.Links, func(l accounts.IdentityLink, col string) (string, string) {
		key := l.Subject
		if col == "Local account" {
			key = l.Username
		}
		return l.Username + " " + l.Subject, key
	})

	v.Pending = resourcePage(req, "pending", v.Pending, func(s, _ string) (string, string) { return s, s })
}

// userFields indexes displayed profile and authentication metadata only.
func userFields(u accounts.LocalUser, col string) (string, string) {
	name := u.Profile.Label(u.Username)
	status, role, auth := "Disabled", "User", ""

	if u.Enabled {
		status = "Active"
	}

	if u.Admin {
		role = "Administrator"
	}

	if u.Founder {
		role = "Initial administrator"
	}

	if u.HasExternalIdentity {
		auth = "External identity "
	}

	if u.HasLocalCredentials {
		auth += "Local password"
	}

	return strings.Join([]string{
			name,
			u.Username,
			u.Profile.Email,
			status,
			role,
			auth,
		}, " "), map[string]string{
			"Username":       name,
			"Status":         status,
			"Account":        role,
			"Authentication": auth,
		}[col]
}

// receivers sorts linked signals by their assignment to this receiver.
func (req listRequest) receivers(v *receiversData) {
	v.Receivers = resourcePage(req, "receivers", v.Receivers, receiverFields)
	if v.Detail == nil {
		return
	}

	v.LinkedSignals = resourcePage(req, "receiver-signals", v.LinkedSignals, func(r signal.Record, col string) (string, string) {
		key := r.Title
		if col == "Status" {
			key = r.Status.Label()
		}

		if col == "Notifications" {
			key = "Enabled"
			for _, b := range r.ReceiverBadges {
				if b.ID == v.Detail.ID && b.Disabled {
					key = "Muted"
				}
			}
		}

		return r.Title + " " + r.GroupName + " " + r.Status.Label(), key
	})
}

// receiverFields omits endpoint settings and credentials.
func receiverFields(r signal.ReceiverMetadata, col string) (string, string) {
	search := r.Name + " " + r.Description + " " + string(r.Kind)
	if r.GroupID == "" {
		search += " Global"
	}

	notify := ""
	if !r.SkipMissing {
		notify = "Missing"
	}

	if !r.SkipRestored {
		notify += "Signal restored"
	}

	return search, map[string]string{
		"Receiver":  r.Name,
		"Type":      string(r.Kind),
		"Notify on": notify,
	}[col]
}

// groupFields searches both group names and slugs.
func groupFields(g group.Group, _ string) (string, string) { return g.Name + " " + g.Slug, g.Name }

// memberFields uses the username when no profile name is present.
func memberFields(m group.Membership, col string) (string, string) {
	key := m.DisplayName
	if key == "" {
		key = m.Username
	}

	if col == "Role" {
		key = string(m.Role)
	}

	return m.DisplayName + " " + m.Username + " " + string(m.Role), key
}

// secretFields exposes references and sources without reading values.
func secretFields(s secret.Entry, col string) (string, string) {
	source := "Mounted file"

	switch s.Source {
	case "env":
		source = "Environment"
	case "encrypted":
		source = "Encrypted"
	}

	key := s.Name

	if col == "Source" {
		key = source
	}

	if col == "Used by" {
		key = fmt.Sprintf("%020d", s.UsedBy)
	}

	return s.Name + " ${" + s.Name + "} " + source, key
}

// tokenFields uses public ownership, permission and expiry metadata.
func tokenFields(t apitoken.Entry, col string) (string, string) {
	permission := "Read write"
	if t.ReadOnly {
		permission = "Read only"
	}

	owner := string(t.Kind) + " " + t.Username + " " + t.GroupName

	text := strings.Join([]string{t.Name, t.Description, t.CreatedBy, owner, permission}, " ")

	if t.Expired() {
		text += " Expired"
	}

	return text, map[string]string{
		"Name":       t.Name,
		"Owner":      owner,
		"Permission": permission,
		"Last used":  timeKey(t.LastUsedAt),
		"Expires":    timeKey(t.ExpiresAt),
	}[col]
}

// matchingSignals applies the exact status and label selectors before free-text search.
func matchingSignals(records []signal.Record, status string, label []string) []signal.Record {
	if status == "" && len(label) == 0 {
		return records
	}

	var matches []signal.Record

	for i := range records {
		r := &records[i]
		if status != "" && string(r.Status) != status {
			continue
		}

		if len(label) == 2 {
			value, ok := r.Labels[label[0]]
			if !ok || value != label[1] {
				continue
			}
		}

		matches = append(matches, *r)
	}

	return matches
}
