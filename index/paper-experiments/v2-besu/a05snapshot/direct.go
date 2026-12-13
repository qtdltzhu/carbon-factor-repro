package a05snapshot

import (
	"carbon-chain-lab/pkg/mpt"
	"errors"
)

// RebuildTwice is the ablation control: keep the original validated read before proving.
type DirectStore struct {
	*Store
	RebuildTwice bool
}

func (s DirectStore) ProveVersion(position int64, cid []byte, version uint32) (*Compact, error) {
	if version == 0 {
		return nil, errors.New("invalid tail version")
	}
	return s.direct(position, cid, version)
}
func (s DirectStore) ProveHistory(position int64, cid []byte) (*Compact, error) {
	return s.direct(position, cid, 0)
}
func (s DirectStore) direct(position int64, cid []byte, version uint32) (*Compact, error) {
	if len(cid) != 32 {
		return nil, errors.New("invalid CID")
	}
	var snap Snapshot
	var series Series
	var err error
	if s.RebuildTwice {
		snap, series, err = s.Read(position)
	} else {
		// The loaded rows stay local until DirectViews checks the reconstructed root.
		tx, openErr := s.db.Begin()
		if openErr != nil {
			return nil, openErr
		}
		snap, series, err = loadSnapshotRows(tx, position)
		tx.Rollback()
	}
	if err != nil {
		return nil, err
	}
	tree, err := buildTree(series)
	if err != nil {
		return nil, err
	}
	var main *mpt.MainProof
	if version == 0 {
		main, err = tree.ProveMain(cid)
	} else {
		main, err = tree.ProveTailMain(cid)
	}
	if err != nil {
		return nil, err
	}
	if version != 0 && main.Versions[0].Version != version {
		return nil, errors.New("not the tail")
	}
	sparse, err := mpt.PackMain(main)
	if err != nil {
		return nil, err
	}
	roots, interval, state, err := tree.DirectViews(snap.Root, cid, main.Versions)
	if err != nil {
		return nil, err
	}
	return &Compact{Roots: roots, Main: sparse, Interval: interval, State: state}, nil
}
