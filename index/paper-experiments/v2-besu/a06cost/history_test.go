package a06cost

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	vc "carbon-chain-lab/paper-experiments/v2-besu/a05snapshot"
	dm "carbon-chain-lab/paper-experiments/v2-besu/a06dmt"
	"carbon-chain-lab/pkg/mpt"
)

func TestHistoricalRoots(t *testing.T) {
	cid := string(bytes.Repeat([]byte{0xff}, 32))
	var rows [3]vc.Row
	for i, start := range []int64{100, 140, 200} {
		v := uint32(i + 1)
		r := inputRow(v)
		r.Payload.ValidFrom, r.Interval.From = start, start
		r.Payload.Value = []byte{byte(v), 0, 255}
		r.Payload.MethHash = "meth"
		r.Payload.Prov.SourceHash = "source"
		rows[i] = r
	}
	a, b, c := rows[0], rows[1], rows[2]
	var ops []vc.Operation
	add := func(kind string, v uint32, after ...vc.Row) {
		ops = append(ops, vc.Operation{CID: cid, Kind: kind, Version: v, After: after})
	}
	add("submit", 1, a)
	a.State = mpt.SVerified
	add("verify", 1, a)
	a.State = mpt.SApproved
	add("approve", 1, a)
	add("submit", 2, b)
	b.State = mpt.SRejected
	add("reject", 2, b)
	add("submit", 3, c)
	c.State = mpt.SVerified
	add("verify", 3, c)
	a.State = mpt.SArchived
	a.Payload.ValidTo, a.Interval.To = 200, 200
	c.State = mpt.SApproved
	c.Payload.Prov.VoterSet = "approval"
	add("approve", 3, a, c)
	ops = append(ops, vc.Operation{Kind: "unindexed"})
	t.Run("VC", func(t *testing.T) {
		s, err := vc.Open(t.TempDir() + "/vc.sqlite")
		if err != nil {
			t.Fatal(err)
		}
		checkMatrix(t, s, ops, vc.VerifyVersion, vc.VerifyHistory, editVC)
	})
	t.Run("DMT", func(t *testing.T) {
		s, err := dm.Open(t.TempDir() + "/dmt.sqlite")
		if err != nil {
			t.Fatal(err)
		}
		checkMatrix(t, s, ops, dm.VerifyVersion, dm.VerifyHistory, editDM)
	})
}

func checkMatrix[P any](t *testing.T, s sideStore[P], ops []vc.Operation,
	single func(string, []byte, uint32, *P) (vc.Row, bool),
	history func(string, []byte, *P) ([]vc.Row, bool), edit func(*P, string, int, uint32) *P) {
	defer s.Close()
	cid := []byte(ops[0].CID)
	snap, err := s.Head()
	if err != nil {
		t.Fatal(err)
	}
	roots := map[int64]string{}
	for _, op := range ops {
		op.Base, op.Position, op.ExpectedRoot = snap.Position, snap.Position+1, snap.Root
		snap, err = s.Publish(op)
		if err != nil {
			t.Fatal(err)
		}
		roots[snap.Position] = snap.Root
	}
	if roots[7] == roots[8] || roots[8] != roots[9] {
		t.Fatal("unexpected root relation")
	}
	var counts [3][3]int
	for pos := int64(7); pos <= 9; pos++ {
		for version := uint32(0); version <= 3; version++ {
			var proof *P
			if version == 0 {
				proof, err = s.ProveHistory(pos, cid)
			} else {
				proof, err = s.ProveVersion(pos, cid, version)
			}
			if err != nil {
				t.Fatal(err)
			}
			verify := func(root string, p *P) bool {
				if version != 0 {
					_, ok := single(root, cid, version, p)
					return ok
				}
				rr, ok := history(root, cid, p)
				if ok {
					if len(rr) != 3 || rr[1].State != mpt.SRejected {
						t.Fatal("incorrect proposal history")
					}
					if pos == 7 && (rr[0].Interval.To != 0 || rr[0].State != mpt.SApproved || rr[2].State != mpt.SVerified) {
						t.Fatal("before approval")
					}
					if pos >= 8 && (rr[0].Interval.To != 200 || rr[0].State != mpt.SArchived || rr[2].State != mpt.SApproved) {
						t.Fatal("after approval")
					}
				}
				return ok
			}
			for trusted := int64(7); trusted <= 9; trusted++ {
				ok := verify(roots[trusted], proof)
				if ok != (roots[pos] == roots[trusted]) {
					t.Fatalf("root %d proof %d version %d", trusted, pos, version)
				}
				if ok {
					counts[trusted-7][pos-7]++
				}
			}
			kinds := []string{"state", "endpoint"}
			if version == 0 {
				kinds = []string{"swap", "delete_rejected"}
			}
			for _, kind := range kinds {
				if verify(roots[pos], edit(proof, kind, 1, version)) {
					t.Fatalf("accepted %s", kind)
				}
			}
		}
	}
	t.Logf("trusted roots x proof positions: %v, acceptance counts: %v", []string{roots[7], roots[8], roots[9]}, counts)
}

// A changed field is applied only to a new proof/view object. Issued witnesses stay immutable.
func editVC(src *vc.Proof, kind string, idx int, v uint32) *vc.Proof {
	p := *src
	switch kind {
	case "endpoint", "state":
		p.Views = slices.Clone(src.Views)
		j := 0
		if kind == "endpoint" {
			a := *p.Views[j].Interval
			a.LeafData = bytes.Clone(a.LeafData)
			a.LeafData[15] ^= 1
			p.Views[j].Interval = &a
		} else {
			a := *p.Views[j].State
			a.LeafData = bytes.Clone(a.LeafData)
			last := len(a.LeafData) - 1
			a.LeafData[last] = byte((int(a.LeafData[last])-2+1)%5 + 2)
			p.Views[j].State = &a
		}
	case "swap", "delete_rejected":
		m := *src.Main
		m.Versions = slices.Clone(m.Versions)
		p.Main = &m
		p.Views = slices.Clone(src.Views)
		if kind == "swap" {
			m.Versions[idx], m.Versions[idx+1] = m.Versions[idx+1], m.Versions[idx]
			p.Views[idx], p.Views[idx+1] = p.Views[idx+1], p.Views[idx]
		} else {
			m.Versions = slices.Delete(m.Versions, idx, idx+1)
			p.Views = slices.Delete(p.Views, idx, idx+1)
		}
	default:
		panic(kind)
	}
	return &p
}
func editDM(src *dm.Proof, kind string, idx int, v uint32) *dm.Proof {
	p := *src
	p.Records = slices.Clone(src.Records)
	switch kind {
	case "swap":
		p.Records[idx], p.Records[idx+1] = p.Records[idx+1], p.Records[idx]
	case "delete_rejected":
		p.Records = slices.Delete(p.Records, idx, idx+1)
	case "endpoint", "state":
		data := src.Records[0]
		var doc struct {
			Payload mpt.VersionedValue
			Regions []uint32
			Owner   uint64
			State   mpt.State
		}
		if err := json.Unmarshal(data[33:], &doc); err != nil {
			panic(err)
		}
		if kind == "endpoint" {
			doc.Payload.ValidTo ^= 1
		} else {
			doc.State = mpt.State((int(doc.State)-2+1)%5 + 2)
		}
		body, e := json.Marshal(doc)
		if e != nil {
			panic(e)
		}
		p.Records[0] = append(bytes.Clone(data[:33]), body...)
	default:
		panic(kind)
	}
	return &p
}
