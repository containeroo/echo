package frontend

import (
	"cmp"

	"github.com/containeroo/echo/internal/group"
)

// groupSearchText matches group names and slugs.
func groupSearchText(g *group.Group) string { return g.Name + " " + g.Slug }

// groupOrder sorts by the displayed group name.
func groupOrder(column string) listOrder[group.Group] {
	if column == "group" {
		return textOrder(func(g *group.Group) string { return g.Name })
	}
	return listOrder[group.Group]{}
}

// memberSearchText matches the profile, login and group role.
func memberSearchText(m *group.Membership) string {
	return m.DisplayName + " " + m.Username + " " + string(m.Role)
}

// memberOrder falls back to the username for accounts without a profile.
func memberOrder(column string) listOrder[group.Membership] {
	switch column {
	case "user":
		return textOrder(func(m *group.Membership) string { return cmp.Or(m.DisplayName, m.Username) })
	case "role":
		return textOrder(func(m *group.Membership) string { return string(m.Role) })
	}

	return listOrder[group.Membership]{}
}
