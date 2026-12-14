package a06cost

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"

	vc "carbon-chain-lab/paper-experiments/v2-besu/a05snapshot"
	"carbon-chain-lab/pkg/mpt"
)

// Scope describes logical data dependencies. Affected counts new/changed
// payload digests, not internal hash invocations or physical writes.
type Scope struct {
	Position int64  `json:"position"`
	First    uint32 `json:"first_affected_version"`
	Affected int    `json:"affected_payload_digests"`
}
type Factor struct {
	ID    string
	Value uint64
}

type workload struct {
	factors  []Factor
	ordinal  int
	ops      []vc.Operation
	steps    []Scope
	requests []Request
	seedOps  int
}

func inputRow(v uint32) vc.Row {
	from := 1000 + int64(v)*100
	return vc.Row{
		Payload: mpt.VersionedValue{Version: v, Value: []byte{0, 0, 0, 0, 0, 0, byte(v >> 8), byte(v)}, ValidFrom: from, ValueDelta: 55,
			Attr:    mpt.FactorAttr{Category: 2, Gas: 3, Sector: 4, Fuel: 5, Technology: 6, ActivityUnit: 7, FactorUnit: 8, SourceType: 9, Level: 10},
			AttrCID: "attr\x00\xff", MethHash: "method", Prov: mpt.FactorProv{Publisher: 3, SourceHash: "src", CollectDate: 5, UpdateFreq: 6, Uncertainty: 7, QARecord: "qa", TxHash: "tx"}},
		Interval: mpt.Interval{From: from, Ver: v, Regions: []uint32{2, 3}, Owner: 99}, State: mpt.SSubmitted,
	}
}

func (w *workload) add(cid, kind string, v uint32, first uint32, rows ...vc.Row) {
	n := 0
	if first != 0 {
		n = int(v - first + 1)
	}
	w.ops = append(w.ops, vc.Operation{CID: cid, Kind: kind, Version: v, After: rows})
	w.steps = append(w.steps, Scope{int64(len(w.ops)), first, n})
}

// Expected rows come from the authored lifecycle sequence; the client never
// uses either adapter as an oracle for the other.
func (w *workload) queries(cid string, expected []vc.Row) error {
	rows := slices.Clone(expected)
	prev := ""
	for i := range rows {
		rows[i].Payload.PrevHash = prev
		digest, err := mpt.VersionHashFieldsV1(rows[i].Payload)
		if err != nil {
			return err
		}
		prev = digest
	}
	pos := int64(len(w.ops))
	for _, v := range []uint32{1, uint32(len(rows)), 0} {
		want := rows
		if v > 0 {
			want = rows[v-1 : v]
		}
		w.requests = append(w.requests, Request{Position: pos, CID: cid, Version: v, Want: want})
	}
	return nil
}

func (w *workload) series(cid string, L int, mix string, target bool) error {
	rows := make([]vc.Row, 0, L)
	var prior uint32
	for j := 1; j <= L; j++ {
		v := uint32(j)
		row := inputRow(v)
		row.Payload.Prov.SourceHash = fmt.Sprintf("series-%02x%02x", cid[0], cid[31])
		if w.factors != nil {
			f := w.factors[w.ordinal%len(w.factors)]
			w.ordinal++
			start := int64(w.ordinal*1000 + 200)
			row.Payload.ValidFrom, row.Interval.From = start, start
			row.Payload.AttrCID = "attr"
			row.Payload.Value = binary.BigEndian.AppendUint64(nil, f.Value)
			row.Payload.Prov.SourceHash = f.ID
		}
		rows = append(rows, row)
		w.add(cid, "submit", v, v, row)
		rejected := j > 1 && j < L && (mix == "reject_until_last" || mix == "alternate_reject" && j%2 == 1)
		if rejected {
			row.State = mpt.SRejected
			rows[j-1] = row
			w.add(cid, "reject", v, 0, row)
			continue
		}
		row.State = mpt.SVerified
		rows[j-1] = row
		w.add(cid, "verify", v, 0, row)
		if target && j == L {
			if err := w.queries(cid, rows); err != nil {
				return err
			}
		}
		row.State = mpt.SApproved
		row.Payload.Prov.VoterSet = "approval"
		rows[j-1] = row
		if prior != 0 {
			closed := rows[prior-1]
			closed.State = mpt.SArchived
			closed.Payload.ValidTo, closed.Interval.To = row.Interval.From, row.Interval.From
			rows[prior-1] = closed
			w.add(cid, "approve", v, prior, closed, row)
		} else {
			w.add(cid, "approve", v, v, row)
		}
		prior = v
	}
	if target {
		return w.queries(cid, rows)
	}
	return nil
}

func makeWorkload(length int, mix string) (workload, error) {
	return buildWorkload(length, mix, nil)
}

func buildWorkload(length int, mix string, factors []Factor) (workload, error) {
	w := workload{factors: factors}
	if length < 2 || uint64(length) > 1<<16-1 {
		return w, fmt.Errorf("invalid version count %d", length)
	}
	switch mix {
	case "all_approved", "alternate_reject", "reject_until_last":
	default:
		return w, fmt.Errorf("invalid mix %q", mix)
	}
	target := string(bytes.Repeat([]byte{0xff}, 32))
	for _, cid := range []string{target[:31] + "\x00", string(bytes.Repeat([]byte{0x40}, 32))} {
		if err := w.series(cid, 2, "all_approved", false); err != nil {
			return w, err
		}
	}
	w.seedOps = len(w.ops)
	err := w.series(target, length, mix, true)
	return w, err
}

type WorkloadResult struct {
	TargetLength int        `json:"target_length"`
	Mix          string     `json:"mix"`
	Scope        []Scope    `json:"logical_dependencies"`
	Result       SideResult `json:"side"`
}

func MeasureWorkload(dir, adapter string, length int, mix string) (WorkloadResult, error) {
	w, err := makeWorkload(length, mix)
	if err != nil {
		return WorkloadResult{}, err
	}
	result, err := RunSide(dir, adapter, w.ops, w.requests, w.seedOps)
	return WorkloadResult{length, mix, w.steps, result}, err
}

// RunPaperSide uses two adjacent series and cycles the supplied panel in record order.
// The first six queries warm up the native adapter. The second six are measured.
func RunPaperSide(dir, adapter string, length int, mix string, factors []Factor) (SideResult, error) {
	if len(factors) != 93 {
		return SideResult{}, fmt.Errorf("expected 93 factors")
	}
	w, err := buildWorkload(length, mix, factors)
	if err != nil {
		return SideResult{}, err
	}
	var req []Request
	if length == 32 || length == 200 {
		req = append(w.requests, w.requests...)
	}
	return RunSide(dir, adapter, w.ops, req, w.seedOps)
}
