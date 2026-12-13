// Package a05snapshot publishes an offline fields-v1 projection of successful
// governance operations. Operation inputs are supplied by the caller.
package a05snapshot

import (
	"fmt"
	"maps"
	"reflect"
	"slices"

	"carbon-chain-lab/pkg/mpt"
)

type Row struct {
	Payload  mpt.VersionedValue
	Interval mpt.Interval
	State    mpt.State
}

// Series uses raw bytes32 CIDs and one-based proposal order.
type Series map[string][]Row

// After contains the complete affected rows for this operation. Version and
// interval coordinates are explicit. PrevHash is derived, never supplied.
// Base and Position name publication records, even when their roots coincide.
type Operation struct {
	Base, Position int64
	ExpectedRoot   string
	Kind           string
	CID            string
	Version        uint32
	After          []Row
}

func validRow(row Row, version uint32) bool {
	p, e := row.Payload, row.Interval
	return p.Version == version && e.Ver == version && p.ValidFrom == e.From && p.ValidTo == e.To &&
		e.From > 0 && (e.To == 0 || e.To >= e.From) && len(e.Regions) <= 65535 &&
		row.State >= mpt.SSubmitted && row.State <= mpt.SArchived
}

// buildTree recreates the three original component commitments from the same
// projection. PutVersionFullChecked derives every predecessor link in order.
func buildTree(rows Series) (*mpt.VCMPT, error) {
	tree := mpt.NewVCMPTFieldsV1()
	for _, cid := range slices.Sorted(maps.Keys(rows)) {
		if len(cid) != 32 || len(rows[cid]) == 0 {
			return nil, fmt.Errorf("invalid series coordinate")
		}
		for i, row := range rows[cid] {
			v := uint32(i + 1)
			if v == 0 || !validRow(row, v) {
				return nil, fmt.Errorf("invalid row for %x/%d", cid, v)
			}
			n, err := tree.PutVersionFullChecked([]byte(cid), row.Payload, row.Interval.Regions, row.Interval.Owner)
			if err != nil {
				return nil, err
			}
			if n != v {
				return nil, fmt.Errorf("assigned version %d, expected %d", n, v)
			}
			tree.SetState([]byte(cid), v, row.State)
		}
	}
	return tree, nil
}

// equalProjection ignores the derived PrevHash. Nil and empty byte sequences
// have the same fields-v1 encoding. All other input fields are compared.
func equalProjection(a, b Row) bool {
	a.Payload.PrevHash, b.Payload.PrevHash = "", ""
	if len(a.Payload.Value) == 0 {
		a.Payload.Value = nil
	}
	if len(b.Payload.Value) == 0 {
		b.Payload.Value = nil
	}
	if len(a.Interval.Regions) == 0 {
		a.Interval.Regions = nil
	}
	if len(b.Interval.Regions) == 0 {
		b.Interval.Regions = nil
	}
	return reflect.DeepEqual(a, b)
}

func applyOperation(base Series, op Operation) (Series, error) {
	if op.Kind == "unindexed" {
		if op.CID != "" || op.Version != 0 || len(op.After) != 0 {
			return nil, fmt.Errorf("unindexed operation has indexed changes")
		}
		return base, nil
	}
	old := base[op.CID]
	if len(op.CID) != 32 || op.Version == 0 || len(op.After) == 0 || len(op.After) > 2 {
		return nil, fmt.Errorf("invalid operation coordinates or row count")
	}
	supplied := make(map[uint32]Row, len(op.After))
	for _, r := range op.After {
		v := r.Payload.Version
		if v == 0 || r.Payload.PrevHash != "" || !validRow(r, v) {
			return nil, fmt.Errorf("invalid operation row %d", v)
		}
		if _, ok := supplied[v]; ok {
			return nil, fmt.Errorf("duplicate version %d", v)
		}
		supplied[v] = r
	}
	target, ok := supplied[op.Version]
	if !ok {
		return nil, fmt.Errorf("target missing")
	}
	expected := make(map[uint32]Row)
	switch op.Kind {
	case "submit":
		if uint64(op.Version) != uint64(len(old))+1 || target.State != mpt.SSubmitted || target.Interval.To != 0 {
			return nil, fmt.Errorf("invalid proposal")
		}
		for _, r := range old {
			if r.State == mpt.SSubmitted || r.State == mpt.SVerified {
				return nil, fmt.Errorf("proposal already pending")
			}
			if r.State.Live() && target.Interval.From <= r.Interval.From {
				return nil, fmt.Errorf("proposal precedes governed version")
			}
		}
		expected[op.Version] = target
	case "verify", "approve", "reject":
		if uint64(op.Version) > uint64(len(old)) {
			return nil, fmt.Errorf("unknown version")
		}
		post := old[op.Version-1]
		switch op.Kind {
		case "verify":
			if post.State != mpt.SSubmitted {
				return nil, fmt.Errorf("verify requires submitted")
			}
			post.State = mpt.SVerified
		case "reject":
			if post.State != mpt.SSubmitted && post.State != mpt.SVerified {
				return nil, fmt.Errorf("reject requires pending proposal")
			}
			post.State = mpt.SRejected
		case "approve":
			if post.State != mpt.SVerified {
				return nil, fmt.Errorf("approve requires verified proposal")
			}
			post.State = mpt.SApproved
			post.Payload.Prov.VoterSet = target.Payload.Prov.VoterSet
			for _, prior := range old[:op.Version-1] {
				if prior.State != mpt.SApproved || prior.Interval.To != 0 {
					continue
				}
				if len(expected) != 0 || post.Interval.From <= prior.Interval.From {
					return nil, fmt.Errorf("invalid open predecessor")
				}
				prior.State = mpt.SArchived
				prior.Payload.ValidTo, prior.Interval.To = post.Interval.From, post.Interval.From
				expected[prior.Payload.Version] = prior
			}
		}
		expected[op.Version] = post
	default:
		return nil, fmt.Errorf("unknown operation %q", op.Kind)
	}
	if len(supplied) != len(expected) {
		return nil, fmt.Errorf("incomplete or extraneous operation rows")
	}
	rows := slices.Clone(old)
	if op.Kind == "submit" {
		rows = append(rows, Row{})
	}
	first := len(rows)
	for v, want := range expected {
		got, ok := supplied[v]
		if !ok || !equalProjection(got, want) {
			return nil, fmt.Errorf("unexpected post-operation fields for version %d", v)
		}
		i := int(v - 1)
		if i == len(old) || want.Payload.ValidTo != old[i].Payload.ValidTo || want.Payload.Prov.VoterSet != old[i].Payload.Prov.VoterSet {
			first = min(first, i)
		}
		rows[i] = want
	}
	// Recompute the links from the earliest changed payload through the tail,
	// including rejected versions. A state-only update leaves the links intact.
	for i := first; i < len(rows); i++ {
		if i == 0 {
			rows[i].Payload.PrevHash = ""
			continue
		}
		digest, err := mpt.VersionHashFieldsV1(rows[i-1].Payload)
		if err != nil {
			return nil, err
		}
		rows[i].Payload.PrevHash = digest
	}
	result := maps.Clone(base)
	if result == nil {
		result = Series{}
	}
	result[op.CID] = rows
	return result, nil
}
