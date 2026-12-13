package mpt

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
)

// Matches checks the existing three-component commitment for a nonempty snapshot.
func (roots ProofRoots) Matches(expectedRootVC string) bool {
	if !proofHash(roots.Main) || !proofHash(roots.Ts) || !proofHash(roots.State) {
		return false
	}
	h := sha256.Sum256([]byte(roots.Main + roots.Ts + roots.State))
	return hex.EncodeToString(h[:]) == expectedRootVC
}

// VerifyHistoricalViews verifies the two side entries against already trusted
// component roots. The returned fields have no live-state or visibility filter.
func VerifyHistoricalViews(roots ProofRoots, cid []byte, version uint32, interval, state *MerkleProof) (Interval, State, bool) {
	if version == 0 || !verifyMerkle(roots.Ts, interval) || !verifyMerkle(roots.State, state) {
		return Interval{}, SNil, false
	}
	return decodeViews(cid, version, interval.LeafData, state.LeafData)
}
func decodeViews(cid []byte, version uint32, interval, state []byte) (Interval, State, bool) {
	e, key, ok := decodeTsLeaf(interval)
	if !ok || e.Ver != version || !bytes.Equal(key, cid) {
		return Interval{}, SNil, false
	}
	stateKey := K(cid, version)
	if len(state) != len(stateKey)+1 || !bytes.Equal(state[:len(stateKey)], []byte(stateKey)) {
		return Interval{}, SNil, false
	}
	return e, State(state[len(stateKey)]), true
}
