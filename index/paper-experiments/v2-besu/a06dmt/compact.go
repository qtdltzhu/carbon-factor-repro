package a06dmt

import (
	"encoding/hex"

	a05 "carbon-chain-lab/paper-experiments/v2-besu/a05snapshot"
	"carbon-chain-lab/pkg/mpt"
	"sort"
)

type Compact struct {
	Branches []mpt.Sibling
	OtherIDs []byte
	Records  [][]byte
}
type CompactStore struct{ *Store }

func pack(p *Proof, cid []byte, version uint32, err error) (*Compact, error) {
	if err != nil {
		return nil, err
	}
	c := &Compact{Records: p.Records}
	for i, b := range p.Path[:cidLen] {
		edges, err := decodeEdges(b, branchKind, []byte{byte(i)})
		if err != nil {
			return nil, err
		}
		for _, e := range edges {
			if e.slot == uint32(cid[i]) {
				continue
			}
			h, err := hex.DecodeString(e.id)
			if err != nil {
				return nil, err
			}
			c.Branches = append(c.Branches, mpt.Sibling{Depth: uint8(i), Slot: uint8(e.slot), Digest: h})
		}
	}
	if version != 0 {
		dir, err := decodeEdges(p.Path[cidLen], directoryKind, cid)
		if err != nil {
			return nil, err
		}
		for _, e := range dir {
			if e.slot == version {
				continue
			}
			h, err := hex.DecodeString(e.id)
			if err != nil {
				return nil, err
			}
			c.OtherIDs = append(c.OtherIDs, h...)
		}
	}
	return c, nil
}
func (s CompactStore) ProveVersion(pos int64, cid []byte, v uint32) (*Compact, error) {
	p, err := s.Store.ProveVersion(pos, cid, v)
	return pack(p, cid, v, err)
}
func (s CompactStore) ProveHistory(pos int64, cid []byte) (*Compact, error) {
	p, err := s.Store.ProveHistory(pos, cid)
	return pack(p, cid, 0, err)
}

// Directory slots are consecutive. Recompute record identifiers for disclosed rows.
func (c *Compact) authenticate(root string, cid []byte, v uint32) ([]edge, bool) {
	if c == nil || len(cid) != cidLen || len(c.Records) == 0 || len(c.OtherIDs)%32 != 0 {
		return nil, false
	}
	n := len(c.Records) + len(c.OtherIDs)/32
	if v == 0 && len(c.OtherIDs) > 0 || v != 0 && (len(c.Records) != 1 || uint64(v) != uint64(n)) {
		return nil, false
	}
	dir := make([]edge, n)
	for i := range dir {
		dir[i].slot = uint32(i + 1)
		if v == 0 {
			dir[i].id = objectID(c.Records[i])
		} else if i == n-1 {
			dir[i].id = objectID(c.Records[0])
		} else {
			dir[i].id = hex.EncodeToString(c.OtherIDs[i*32 : i*32+32])
		}
	}
	h := objectID(encodeEdges(directoryKind, cid, dir))
	remaining := len(c.Branches)
	for depth := cidLen - 1; depth >= 0; depth-- {
		edges := []edge{{uint32(cid[depth]), h}}
		last := 256
		for remaining > 0 && int(c.Branches[remaining-1].Depth) == depth {
			s := c.Branches[remaining-1]
			if len(s.Digest) != 32 || int(s.Slot) >= last || s.Slot == cid[depth] {
				return nil, false
			}
			edges = append(edges, edge{uint32(s.Slot), hex.EncodeToString(s.Digest)})
			last = int(s.Slot)
			remaining--
		}
		sort.Slice(edges, func(i, j int) bool { return edges[i].slot < edges[j].slot })
		h = objectID(encodeEdges(branchKind, []byte{byte(depth)}, edges))
	}
	return dir, remaining == 0 && h == root
}
func VerifyCompactTail(root string, cid []byte, v uint32, p *Compact) (a05.Row, bool) {
	if v == 0 {
		return a05.Row{}, false
	}
	if _, ok := p.authenticate(root, cid, v); !ok {
		return a05.Row{}, false
	}
	row, err := decodeRecord(p.Records[0], cid, v)
	return row, err == nil
}
func VerifyCompactHistory(root string, cid []byte, p *Compact) ([]a05.Row, bool) {
	dir, ok := p.authenticate(root, cid, 0)
	if !ok {
		return nil, false
	}
	rows, err := readHistory(cid, dir, func(e edge) ([]byte, error) { return p.Records[e.slot-1], nil })
	return rows, err == nil
}
