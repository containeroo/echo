package frontend

import (
	"strings"

	"github.com/containeroo/echo/internal/accounts"
)

// accounts keeps identity mapping choices independent of the visible user page.
func (req listRequest) accounts(v *usersData) {
	for i := range v.Users {
		user := &v.Users[i]
		if user.Enabled {
			v.AccountNames = append(v.AccountNames, user.Username)
		}
	}

	v.Users = resourcePage(req, "users", v.Users, userSearchText, userOrder)
	v.Links = resourcePage(req, "identities", v.Links, identitySearchText, identityOrder)
	v.Pending = resourcePage(req, "pending", v.Pending, pendingSubject, pendingOrder)
}

// userSearchText exposes profile and sign-in metadata without credential material.
func userSearchText(u *accounts.LocalUser) string {
	return strings.Join([]string{
		u.Profile.Label(u.Username),
		u.Username,
		u.Profile.Email,
		userStatus(u),
		userRole(u),
		userAuthentication(u),
	}, " ")
}

// userStatus describes whether the account can sign in.
func userStatus(u *accounts.LocalUser) string {
	if u.Enabled {
		return "Active"
	}
	return "Disabled"
}

// userRole distinguishes the protected initial administrator.
func userRole(u *accounts.LocalUser) string {
	if u.Founder {
		return "Initial administrator"
	}
	if u.Admin {
		return "Administrator"
	}
	return "User"
}

// userAuthentication lists configured sign-in methods.
func userAuthentication(u *accounts.LocalUser) string {
	switch {
	case u.HasExternalIdentity && u.HasLocalCredentials:
		return "External identity Local password"
	case u.HasExternalIdentity:
		return "External identity"
	case u.HasLocalCredentials:
		return "Local password"
	default:
		return ""
	}
}

// userOrder uses the same display name as the account table.
func userOrder(column string) listOrder[accounts.LocalUser] {
	switch column {
	case "username":
		return textOrder(func(u *accounts.LocalUser) string { return u.Profile.Label(u.Username) })
	case "status":
		return textOrder(userStatus)
	case "account":
		return textOrder(userRole)
	case "authentication":
		return textOrder(userAuthentication)
	}
	return listOrder[accounts.LocalUser]{}
}

// identitySearchText matches either side of an identity link.
func identitySearchText(link *accounts.IdentityLink) string {
	return link.Username + " " + link.Subject
}

// identityOrder supports both proxy usernames and OIDC subjects.
func identityOrder(column string) listOrder[accounts.IdentityLink] {
	switch column {
	case "local_account":
		return textOrder(func(link *accounts.IdentityLink) string { return link.Username })
	case "subject":
		return textOrder(func(link *accounts.IdentityLink) string { return link.Subject })
	}
	return listOrder[accounts.IdentityLink]{}
}

// pendingSubject is the only searchable value before approval.
func pendingSubject(subject *string) string { return *subject }

// pendingOrder leaves approval controls out of sorting.
func pendingOrder(column string) listOrder[string] {
	if column == "subject" {
		return textOrder(pendingSubject)
	}
	return listOrder[string]{}
}
