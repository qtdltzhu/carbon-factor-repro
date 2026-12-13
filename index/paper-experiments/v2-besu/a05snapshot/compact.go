package a05snapshot

import "carbon-chain-lab/pkg/mpt"

type Compact struct {
	Roots           mpt.ProofRoots
	Main            mpt.SparseMain
	Interval, State mpt.Multi
}
type CompactStore struct{ TailStore }

func compact(p *Proof, err error) (*Compact, error) {
	if err != nil {
		return nil, err
	}
	main, err := mpt.PackMain(p.Main)
	if err != nil {
		return nil, err
	}
	intervals := make([]*mpt.MerkleProof, len(p.Views))
	states := make([]*mpt.MerkleProof, len(p.Views))
	for i, v := range p.Views {
		intervals[i], states[i] = v.Interval, v.State
	}
	interval, err := mpt.PackMulti(intervals)
	if err != nil {
		return nil, err
	}
	state, err := mpt.PackMulti(states)
	if err != nil {
		return nil, err
	}
	return &Compact{p.Roots, main, interval, state}, nil
}
func (s CompactStore) ProveVersion(pos int64, cid []byte, v uint32) (*Compact, error) {
	return compact(s.TailStore.ProveVersion(pos, cid, v))
}
func (s CompactStore) ProveHistory(pos int64, cid []byte) (*Compact, error) {
	return compact(s.TailStore.ProveHistory(pos, cid))
}
func (p *Compact) verify(root string, cid []byte, version uint32) ([]Row, bool) {
	if p == nil || !p.Roots.Matches(root) || !p.Main.Verify(cid, version, p.Roots.Main) {
		return nil, false
	}
	values := p.Main.Versions
	ranges, states, ok := mpt.VerifyMultiViews(p.Roots, cid, values, p.Interval, p.State)
	if !ok {
		return nil, false
	}
	rows := make([]Row, len(values))
	for i, v := range values {
		rows[i] = Row{Payload: v, Interval: ranges[i], State: states[i]}
	}
	return rows, true
}
func VerifyCompactTail(root string, cid []byte, v uint32, p *Compact) (Row, bool) {
	if v == 0 {
		return Row{}, false
	}
	rows, ok := p.verify(root, cid, v)
	if !ok {
		return Row{}, false
	}
	return rows[0], true
}
func VerifyCompactHistory(root string, cid []byte, p *Compact) ([]Row, bool) {
	return p.verify(root, cid, 0)
}
