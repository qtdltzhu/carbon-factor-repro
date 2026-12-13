package mpt

// VersionHashFieldsV1 returns the canonical digest used as the next version's
// PrevHash. The snapshot store uses it as an immutable payload object address.
func VersionHashFieldsV1(v VersionedValue) (string, error) {
	return computeVersionHashFieldsV1(v)
}
