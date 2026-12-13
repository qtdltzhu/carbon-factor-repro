package a05snapshot

import (
	"bytes"
	"fmt"

	"carbon-chain-lab/pkg/mpt"
)

// Proof discloses the full fields-v1 payload chain. A single-version proof
// adds one pair of side entries; a history proof includes a pair per version.
type Proof struct {
	Roots mpt.ProofRoots
	Main  *mpt.MainProof
	Views []ViewProof
}

type ViewProof struct {
	Interval *mpt.MerkleProof
	State    *mpt.MerkleProof
}

// ProveVersion obtains Q1/Q3 material from a specific published position.
func (s *Store) ProveVersion(position int64, cid []byte, version uint32) (*Proof, error) {
	if version == 0 {
		return nil, fmt.Errorf("version must be positive")
	}
	return s.proofAt(position, cid, version)
}

// ProveHistory obtains Q2 material including rejected and pending proposals.
func (s *Store) ProveHistory(position int64, cid []byte) (*Proof, error) {
	return s.proofAt(position, cid, 0)
}

func (s *Store) proofAt(position int64, cid []byte, version uint32) (*Proof, error) {
	if len(cid) != 32 {
		return nil, fmt.Errorf("CID must be 32 bytes")
	}
	snap, series, err := s.Read(position)
	if err != nil {
		return nil, err
	}
	tree, err := buildTree(series)
	if err != nil {
		return nil, err
	}
	if tree.RootVC() != snap.Root {
		return nil, fmt.Errorf("reconstructed commitment differs from snapshot %d", position)
	}
	return prove(tree, cid, version)
}

// TailStore is used only for requests explicitly asking for the last proposal.
type TailStore struct{ *Store }

func (s TailStore) ProveVersion(position int64, cid []byte, version uint32) (*Proof, error) {
	if version == 0 || len(cid) != 32 {
		return nil, fmt.Errorf("invalid tail request")
	}
	snap, series, err := s.Read(position)
	if err != nil {
		return nil, err
	}
	tree, err := buildTree(series)
	if err != nil {
		return nil, err
	}
	if tree.RootVC() != snap.Root {
		return nil, fmt.Errorf("snapshot root mismatch")
	}
	main, err := tree.ProveTailMain(cid)
	if err != nil {
		return nil, err
	}
	if main.Versions[0].Version != version {
		return nil, fmt.Errorf("requested version is not the tail")
	}
	return proveViews(tree, cid, main, main.Versions)
}

func VerifyTail(root string, cid []byte, version uint32, p *Proof) (Row, bool) {
	if p == nil || len(cid) != 32 || len(p.Views) != 1 || !p.Roots.Matches(root) || !mpt.VerifyTailMain(cid, p.Roots.Main, version, p.Main) {
		return Row{}, false
	}
	return p.openView(cid, p.Main.Versions[0], p.Views[0])
}

func prove(tree *mpt.VCMPT, cid []byte, version uint32) (*Proof, error) {
	main, err := tree.ProveMain(cid)
	if err != nil {
		return nil, err
	}
	if uint64(version) > uint64(len(main.Versions)) {
		return nil, fmt.Errorf("version %d absent from chain", version)
	}
	requested := main.Versions
	if version != 0 {
		requested = requested[version-1 : version]
	}
	return proveViews(tree, cid, main, requested)
}
func proveViews(tree *mpt.VCMPT, cid []byte, main *mpt.MainProof, requested []mpt.VersionedValue) (*Proof, error) {
	p := &Proof{
		Roots: mpt.ProofRoots{Main: tree.RootMain(), Ts: tree.RootTs(), State: tree.RootState()},
		Main:  main,
	}
	for _, payload := range requested {
		interval, err := tree.ProveTs(cid, payload.Version)
		if err != nil {
			return nil, err
		}
		state, err := tree.ProveState(cid, payload.Version)
		if err != nil {
			return nil, err
		}
		p.Views = append(p.Views, ViewProof{Interval: interval, State: state})
	}
	return p, nil
}

// VerifyVersion returns all declared fields for a request using the caller's
// independently selected snapshot commitment. Checking the two authenticated
// times implements Q3 on the same material as Q1. Position/freshness requires
// a trusted publication record outside this proof.
func VerifyVersion(root string, cid []byte, version uint32, p *Proof) (Row, bool) {
	if p == nil || p.Main == nil || version == 0 || uint64(version) > uint64(len(p.Main.Versions)) || len(p.Views) != 1 || !p.authenticatesChain(root, cid) {
		return Row{}, false
	}
	return p.openView(cid, p.Main.Versions[version-1], p.Views[0])
}

// VerifyHistory checks the complete proposal order and both side entries of
// every committed version. Its only trusted inputs are the root and CID.
func VerifyHistory(root string, cid []byte, p *Proof) ([]Row, bool) {
	if p == nil || p.Main == nil || len(p.Views) != len(p.Main.Versions) || !p.authenticatesChain(root, cid) {
		return nil, false
	}
	rows := make([]Row, len(p.Views))
	for i, view := range p.Views {
		row, ok := p.openView(cid, p.Main.Versions[i], view)
		if !ok {
			return nil, false
		}
		rows[i] = row
	}
	return rows, true
}

func (p *Proof) authenticatesChain(root string, cid []byte) bool {
	return len(cid) == 32 && p.Roots.Matches(root) && mpt.VerifyMainFieldsV1(cid, p.Roots.Main, p.Main)
}

func (p *Proof) openView(cid []byte, payload mpt.VersionedValue, view ViewProof) (Row, bool) {
	interval, state, ok := mpt.VerifyHistoricalViews(p.Roots, cid, payload.Version, view.Interval, view.State)
	if !ok || payload.ValidFrom != interval.From || payload.ValidTo != interval.To {
		return Row{}, false
	}
	payload.Value = bytes.Clone(payload.Value)
	return Row{Payload: payload, Interval: interval, State: state}, true
}
