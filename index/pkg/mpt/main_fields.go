package mpt

// VerifyMainFieldsV1 authenticates the complete ordered history for expectedCID
// against a caller-trusted fields-v1 main root. It makes no state/region claim.
func VerifyMainFieldsV1(expectedCID []byte, rootMain string, p *MainProof) bool {
	return mainPathMatches(p, expectedCID) && verifyMainWithCodec(rootMain, p, codecFieldsV1)
}
