package contacts

// KnownAddresses is how many contacts the address-to-contact lookup of the suggestions holds: the whole book, not the list the
// search shows.
func (d *Dest) KnownAddresses() int { return len(d.byAddress) }

// ListedRows is how many contacts the current search matches (all pages).
func (d *Dest) ListedRows() int { return len(d.rows) }
