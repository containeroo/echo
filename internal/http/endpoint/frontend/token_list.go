package frontend

import (
	"strings"

	"github.com/containeroo/echo/internal/apitoken"
)

// tokenSearchText includes public metadata and expiry state only.
func tokenSearchText(t *apitoken.Entry) string {
	text := strings.Join([]string{t.Name, t.Description, t.CreatedBy, tokenOwner(t), tokenPermission(t)}, " ")
	if t.Expired() {
		text += " Expired"
	}
	return text
}

// tokenOwner includes the kind to distinguish personal, group and instance tokens.
func tokenOwner(t *apitoken.Entry) string {
	return string(t.Kind) + " " + t.Username + " " + t.GroupName
}

// tokenPermission describes the allowed operations.
func tokenPermission(t *apitoken.Entry) string {
	if t.ReadOnly {
		return "Read only"
	}
	return "Read write"
}

// tokenOrder compares optional timestamps only when the corresponding column is selected.
func tokenOrder(column string) listOrder[apitoken.Entry] {
	switch column {
	case "name":
		return textOrder(func(t *apitoken.Entry) string { return t.Name })
	case "owner":
		return textOrder(tokenOwner)
	case "permission":
		return textOrder(tokenPermission)
	case "last_used":
		return nativeOrder(func(a, b *apitoken.Entry) int { return compareOptionalTime(a.LastUsedAt, b.LastUsedAt) })
	case "expires":
		return nativeOrder(func(a, b *apitoken.Entry) int { return compareOptionalTime(a.ExpiresAt, b.ExpiresAt) })
	}
	return listOrder[apitoken.Entry]{}
}
