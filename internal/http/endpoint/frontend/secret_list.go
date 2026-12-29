package frontend

import (
	"cmp"

	"github.com/containeroo/echo/internal/secret"
)

// secretSearchText indexes the reference and its source without accessing the value.
func secretSearchText(s *secret.Entry) string {
	return s.Name + " ${" + s.Name + "} " + secretSource(s)
}

// secretSource describes where the secret is resolved.
func secretSource(s *secret.Entry) string {
	switch s.Source {
	case "env":
		return "Environment"
	case "encrypted":
		return "Encrypted"
	default:
		return "Mounted file"
	}
}

// secretOrder compares assignment counts numerically.
func secretOrder(column string) listOrder[secret.Entry] {
	switch column {
	case "name", "reference":
		return textOrder(func(s *secret.Entry) string { return s.Name })
	case "source":
		return textOrder(secretSource)
	case "used_by":
		return nativeOrder(func(a, b *secret.Entry) int { return cmp.Compare(a.UsedBy, b.UsedBy) })
	}
	return listOrder[secret.Entry]{}
}
