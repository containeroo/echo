// Package accounts owns administrator policies and the directory persistence contract.
package accounts

// LocalUser describes one account in the administration directory.
type LocalUser struct {
	// Profile contains non-authoritative account presentation fields.
	Profile Profile
	// Username is the local sign-in identifier.
	Username string
	// HasLocalCredentials indicates that the account has a local password.
	HasLocalCredentials bool
	// HasExternalIdentity indicates that an external identity is linked to the account.
	HasExternalIdentity bool
	// Enabled determines whether the account can sign in.
	Enabled bool
	// Admin grants instance-wide administration.
	Admin bool
	// Founder identifies the bootstrap administrator whose access is protected.
	Founder bool
}

// IdentityLink binds a verified provider subject to one local account.
type IdentityLink struct {
	// Issuer identifies the authority that verifies the subject.
	Issuer string
	// Subject is the stable external subject or legacy trusted proxy username.
	Subject string
	// Username owns the mapping in the local directory.
	Username string
}

// User is a verified Echo user identity.
type User struct {
	// Profile contains non-authoritative account presentation fields.
	Profile Profile
	// Name is the account username in the local directory.
	Name string
	// Local identifies administrator sessions created through local credentials.
	Local bool
	// Issuer identifies the authority used for external authentication.
	Issuer string
	// Subject identifies the verified external principal.
	Subject string
}
