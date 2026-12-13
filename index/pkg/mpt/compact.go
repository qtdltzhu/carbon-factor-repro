package mpt

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"strconv"
)

type Sibling struct {
	Depth, Slot uint8
	Digest      []byte
}
type SparseMain struct {
	Depth    uint8
	Siblings []Sibling
	Versions []VersionedValue
}

func PackMain(p *MainProof) (SparseMain, error) {
	out := SparseMain{Depth: uint8(len(p.Levels)), Versions: p.Versions}
	for depth, lv := range p.Levels {
		if len(lv.Key) != 0 {
			return out, errors.New("unsupported branch prefix")
		}
		for slot, h := range lv.Children {
			if slot == lv.ChildIdx || h == "" {
				continue
			}
			b, err := hex.DecodeString(h)
			if err != nil {
				return out, err
			}
			out.Siblings = append(out.Siblings, Sibling{uint8(depth), uint8(slot), b})
		}
	}
	return out, nil
}

// A zero version requests the whole history. The tail is bound by its own digest.
func (p SparseMain) Verify(cid []byte, version uint32, root string) bool {
	if len(cid) != 32 || p.Depth > 64 || len(p.Versions) == 0 {
		return false
	}
	var digest string
	if version == 0 {
		for i, v := range p.Versions {
			if uint64(v.Version) != uint64(i)+1 {
				return false
			}
		}
		var ok bool
		digest, ok = leafChainHashWithCodec(p.Versions, codecFieldsV1)
		if !ok {
			return false
		}
	} else {
		v := p.Versions[0]
		if len(p.Versions) != 1 || v.Version != version || (version == 1 && v.PrevHash != "") || (version > 1 && !proofHash(v.PrevHash)) {
			return false
		}
		var err error
		digest, err = VersionHashFieldsV1(v)
		if err != nil {
			return false
		}
	}
	key := encodeKey(cid)
	h := leafSeal(key[p.Depth:], digest)
	remaining := len(p.Siblings)
	for depth := int(p.Depth) - 1; depth >= 0; depth-- {
		target := key[depth]
		var slots [16]string
		slots[target] = h
		last := 16
		for remaining > 0 && int(p.Siblings[remaining-1].Depth) == depth {
			sib := p.Siblings[remaining-1]
			if int(sib.Slot) >= last || sib.Slot == target || len(sib.Digest) != 32 {
				return false
			}
			slots[sib.Slot] = hex.EncodeToString(sib.Digest)
			last = int(sib.Slot)
			remaining--
		}
		hash := sha256.New()
		hash.Write([]byte{byte(Branch)})
		for slot, child := range slots {
			if child != "" {
				hash.Write([]byte{byte(slot)})
				hash.Write([]byte(child))
			}
		}
		h = hex.EncodeToString(hash.Sum(nil))
	}
	return remaining == 0 && h == root
}

type Multi struct {
	Depth    int
	Indices  []int
	Leaves   [][]byte
	Frontier [][]byte
}

// Traverse sibling pairs in ascending order. Only missing siblings use the frontier.
// A duplicated odd leaf is carried as an explicit sibling under the frozen root format.
func (m Multi) fold(source []*MerkleProof, frontier *[][]byte) (string, bool) {
	if len(m.Indices) == 0 || len(m.Indices) != len(m.Leaves) || m.Depth < 0 || m.Depth >= strconv.IntSize {
		return "", false
	}
	type node struct {
		index, origin int
		hash          string
	}
	nodes := make([]node, len(m.Indices))
	for i, index := range m.Indices {
		if index < 0 {
			return "", false
		}
		h := sha256.Sum256(m.Leaves[i])
		nodes[i] = node{index, i, hex.EncodeToString(h[:])}
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].index < nodes[j].index })
	for i := 1; i < len(nodes); i++ {
		if nodes[i-1].index == nodes[i].index {
			return "", false
		}
	}
	used := 0
	for level := 0; level < m.Depth; level++ {
		parents := nodes[:0]
		for i := 0; i < len(nodes); i++ {
			n := nodes[i]
			left := n.hash
			var right string
			if n.index%2 == 0 && i+1 < len(nodes) && nodes[i+1].index == n.index+1 {
				i++
				right = nodes[i].hash
			} else {
				if source != nil {
					raw, err := hex.DecodeString(source[n.origin].Siblings[level])
					if err != nil {
						return "", false
					}
					*frontier = append(*frontier, raw)
				}
				if used >= len(*frontier) || len((*frontier)[used]) != 32 {
					return "", false
				}
				right = hex.EncodeToString((*frontier)[used])
				used++
				if n.index%2 == 1 {
					left, right = right, left
				}
			}
			sum := sha256.Sum256([]byte(left + right))
			parents = append(parents, node{n.index / 2, n.origin, hex.EncodeToString(sum[:])})
		}
		nodes = parents
	}
	return nodes[0].hash, len(nodes) == 1 && nodes[0].index == 0 && used == len(*frontier)
}

func PackMulti(paths []*MerkleProof) (Multi, error) {
	var m Multi
	if len(paths) == 0 {
		return m, errors.New("empty view")
	}
	m.Depth = len(paths[0].Siblings)
	for _, p := range paths {
		if len(p.Siblings) != m.Depth {
			return m, errors.New("unequal depths")
		}
		m.Indices = append(m.Indices, p.LeafIdx)
		m.Leaves = append(m.Leaves, p.LeafData)
	}
	if _, ok := m.fold(paths, &m.Frontier); !ok {
		return m, errors.New("invalid view")
	}
	return m, nil
}

func (m Multi) verify(root string) bool {
	h, ok := m.fold(nil, &m.Frontier)
	return ok && h == root
}

func VerifyMultiViews(roots ProofRoots, cid []byte, values []VersionedValue, interval, state Multi) ([]Interval, []State, bool) {
	if len(interval.Leaves) != len(values) || len(state.Leaves) != len(values) || !interval.verify(roots.Ts) || !state.verify(roots.State) {
		return nil, nil, false
	}
	ranges := make([]Interval, len(values))
	states := make([]State, len(values))
	for i, v := range values {
		entry, status, ok := decodeViews(cid, v.Version, interval.Leaves[i], state.Leaves[i])
		if !ok || entry.From != v.ValidFrom || entry.To != v.ValidTo {
			return nil, nil, false
		}
		ranges[i], states[i] = entry, status
	}
	return ranges, states, true
}
