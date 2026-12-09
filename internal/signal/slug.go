package signal

// PathIdentifier returns a signal's browser slug or its legacy identifier.
func (m Record) PathIdentifier() string { return pathIdentifier(m.Slug, m.ID) }

// PathIdentifier returns a receiver's browser slug or its legacy identifier.
func (r ReceiverMetadata) PathIdentifier() string { return pathIdentifier(r.Slug, r.ID) }

// PathIdentifier returns a receiver's browser slug or its legacy identifier.
func (r Receiver) PathIdentifier() string { return pathIdentifier(r.Slug, r.ID) }

// PathIdentifier returns the current signal's browser identifier in a history row.
func (e HistoryEntry) PathIdentifier() string { return pathIdentifier(e.SignalSlug, e.SignalID) }

// pathIdentifier prefers the persisted slug and supports legacy fixtures.
func pathIdentifier(slug, id string) string {
	if slug != "" {
		return slug
	}
	return id
}
