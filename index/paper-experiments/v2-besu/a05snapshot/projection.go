package a05snapshot

// ApplyProjection applies the common logical field rules to an adapter's own
// validated base. It computes successor digests from those rows. The caller
// validates the base root and position, then publishes its own commitment.
// Unchanged slices may be shared; treat the input and output as read-only.
func ApplyProjection(base Series, op Operation) (Series, error) {
	return applyOperation(base, op)
}
