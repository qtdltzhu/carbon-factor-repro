package a05snapshot

import (
	"carbon-chain-lab/pkg/mpt"
	"fmt"
)

// Retention experiment; all proofs below are made by the existing prove function.
// The identical authenticated tree is restored once for the position, outside the individual request.
func (s *Store) V12ProofBatch(pos int64) (func([]byte, uint32) (*Proof, error), func() error, error) {
	snap, series, err := s.Read(pos)
	if err != nil {
		return nil, nil, err
	}
	var tree *mpt.VCMPT
	tree, err = buildTree(series)
	if err != nil {
		return nil, nil, err
	}
	if tree.RootVC() != snap.Root {
		return nil, nil, fmt.Errorf("batch snapshot root mismatch at %d", pos)
	}
	return func(cid []byte, v uint32) (*Proof, error) { return prove(tree, cid, v) }, func() error { return nil }, nil
}
