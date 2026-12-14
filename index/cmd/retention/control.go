package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	vc "carbon-chain-lab/paper-experiments/v2-besu/a05snapshot"
	dm "carbon-chain-lab/paper-experiments/v2-besu/a06dmt"
	"carbon-chain-lab/pkg/mpt"
)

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
		must(json.Unmarshal(data[33:], &doc))
		if kind == "endpoint" {
			doc.Payload.ValidTo ^= 1
		} else {
			doc.State = mpt.State((int(doc.State)-2+1)%5 + 2)
		}
		body, e := json.Marshal(doc)
		must(e)
		p.Records[0] = append(bytes.Clone(data[:33]), body...)
	default:
		panic(kind)
	}
	return &p
}
func oracle(L int, m string, pos int, vs map[string]val) [][]vc.Row {
	// Reconstruct only from a published coordinate, schedule and immutable inputs.
	// No projected After, publisher state, Read, or other implementation is consulted.
	x := pos
	g := 0
	rr := make([][]vc.Row, 3)
	for s, n := range []int{2, 2, L} {
		var approved []int
		for j := 1; j <= n; j++ {
			g++
			if x <= 0 {
				continue
			}
			reject := s == 2 && j != 1 && j != L && (m == "P3" || m == "P2" && j%2 != 0)
			length := 3
			if reject {
				length = 2
			}
			t := min(x, length)
			x -= t
			vr := uint32(j)
			from := int64(1000*g + 200)
			o := common(vr, from)
			val := vs[names[s]+"/"+str(j)]
			o.Payload.Value = []byte{0, 0, 0, 0, byte(val.scaled >> 24), byte(val.scaled >> 16), byte(val.scaled >> 8), byte(val.scaled)}
			o.Payload.Prov.SourceHash = val.id
			if t == 1 {
				o.State = mpt.SSubmitted
			} else if reject {
				o.State = mpt.SRejected
			} else if t == 2 {
				o.State = mpt.SVerified
			} else {
				o.State = mpt.SApproved
				o.Payload.Prov.VoterSet = "approval"
				approved = append(approved, j)
			}
			rr[s] = append(rr[s], o)
		}
		for j := 1; j < len(approved); j++ {
			prev := &rr[s][approved[j-1]-1]
			end := rr[s][approved[j]-1].Interval.From
			prev.Interval.To = end
			prev.Payload.ValidTo = end
			prev.State = mpt.SArchived
		}
	}
	insist(x == 0, "oracle unknown position: %d", pos)
	return expected(rr)
}

var _ = fmt.Sprint
