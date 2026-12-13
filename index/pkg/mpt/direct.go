package mpt

import (
	"encoding/hex"
	"errors"
	"slices"
)

// Build each component once and use the same layers for authentication and extraction.
func (t *VCMPT) DirectViews(root string, cid []byte, values []VersionedValue) (ProofRoots, Multi, Multi, error) {
	var empty Multi
	ts, intervalRaw := tsEntries(t.Ts)
	states, stateRaw := stateEntries(t.MState)
	intervalRoot, intervalLevels := buildMerkle(ts)
	stateRoot, stateLevels := buildMerkle(states)
	roots := ProofRoots{Main: t.RootMain(), Ts: intervalRoot, State: stateRoot}
	if !roots.Matches(root) {
		return roots, empty, empty, errors.New("snapshot root mismatch")
	}
	intervals := make(map[uint32]int, len(values))
	for i, data := range intervalRaw {
		entry, key, ok := decodeTsLeaf(data)
		if !ok {
			return roots, empty, empty, errors.New("invalid interval")
		}
		if string(key) == string(cid) {
			intervals[entry.Ver] = i
		}
	}
	positions := make(map[string]int, len(stateRaw))
	for i, data := range stateRaw {
		positions[string(data[:len(data)-1])] = i
	}
	var iv, st Multi
	for _, v := range values {
		i, found := intervals[v.Version]
		j, present := positions[K(cid, v.Version)]
		if !found || !present {
			return roots, empty, empty, errors.New("missing view")
		}
		iv.Indices = append(iv.Indices, i)
		iv.Leaves = append(iv.Leaves, intervalRaw[i])
		st.Indices = append(st.Indices, j)
		st.Leaves = append(st.Leaves, stateRaw[j])
	}
	if err := iv.extract(intervalLevels); err != nil {
		return roots, empty, empty, err
	}
	if err := st.extract(stateLevels); err != nil {
		return roots, empty, empty, err
	}
	return roots, iv, st, nil
}

// Keep leaves in proposal order. Only the frontier traversal uses sorted indices.
func (m *Multi) extract(levels [][]string) error {
	if len(m.Indices) == 0 || len(levels) == 0 {
		return errors.New("empty proof")
	}
	m.Depth = len(levels) - 1
	indices := slices.Clone(m.Indices)
	slices.Sort(indices)
	for level := 0; level < m.Depth; level++ {
		layer := levels[level]
		parents := indices[:0]
		for i := 0; i < len(indices); i++ {
			index := indices[i]
			sibling := index ^ 1
			if index%2 == 0 && i+1 < len(indices) && indices[i+1] == sibling {
				i++
			} else {
				if sibling >= len(layer) {
					sibling = index
				}
				digest, err := hex.DecodeString(layer[sibling])
				if err != nil {
					return err
				}
				m.Frontier = append(m.Frontier, digest)
			}
			parents = append(parents, index/2)
		}
		indices = parents
	}
	return nil
}
