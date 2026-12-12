package signal

// PathIdentifier returns the signal's browser slug.
func (m Record) PathIdentifier() string { return m.Slug }

// PathIdentifier returns the receiver's browser slug.
func (r ReceiverMetadata) PathIdentifier() string { return r.Slug }

// PathIdentifier returns the receiver's browser slug.
func (r Receiver) PathIdentifier() string { return r.Slug }

// PathIdentifier returns the current signal's browser slug in a history row.
func (e HistoryEntry) PathIdentifier() string { return e.SignalSlug }
