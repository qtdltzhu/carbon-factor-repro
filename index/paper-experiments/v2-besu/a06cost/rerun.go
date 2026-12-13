package a06cost

import (
	vc "carbon-chain-lab/paper-experiments/v2-besu/a05snapshot"
	dmt "carbon-chain-lab/paper-experiments/v2-besu/a06dmt"
	"encoding/hex"
	"fmt"
)

func Rerun(path, side string, original []Query) ([]Query, error) {
	if side == "I0" || side == "C0" || side == "D0" || side == "F0" {
		s, err := vc.Open(path)
		if err != nil {
			return nil, err
		}
		defer s.Close()
		store := vc.TailStore{Store: s}
		if side != "I0" {
			codec := witnessCodec[vc.Compact]{func(p *vc.Compact) ([]byte, error) { return encode(p) }, decodeProof[vc.Compact], vc.VerifyCompactTail, vc.VerifyCompactHistory}
			if side != "C0" {
				return repeat(vc.DirectStore{Store: s, RebuildTwice: side == "D0"}, codec, original)
			}
			return repeat(vc.CompactStore{TailStore: store}, codec, original)
		}
		codec := witnessCodec[vc.Proof]{EncodeVC, DecodeVC, vc.VerifyTail, vc.VerifyHistory}
		return repeat(store, codec, original)
	}
	s, err := dmt.Open(path)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	if side == "C1" {
		codec := witnessCodec[dmt.Compact]{func(p *dmt.Compact) ([]byte, error) { return encode(p) }, decodeProof[dmt.Compact], dmt.VerifyCompactTail, dmt.VerifyCompactHistory}
		return repeat(dmt.CompactStore{Store: s}, codec, original)
	}
	if side != "I1" {
		return nil, fmt.Errorf("unknown adapter")
	}
	codec := witnessCodec[dmt.Proof]{EncodeDMT, DecodeDMT, dmt.VerifyVersion, dmt.VerifyHistory}
	return repeat(s, codec, original)
}

func repeat[P any](s sideStore[P], codec witnessCodec[P], original []Query) ([]Query, error) {
	clock, err := newMeasurementClock()
	if err != nil {
		return nil, err
	}
	var results []Query
	for _, ref := range original {
		if ref.Version == 1 {
			continue
		}
		cid, err := hex.DecodeString(ref.CIDHex)
		if err != nil {
			return nil, err
		}
		snap, series, err := s.Read(ref.Position)
		if err != nil {
			return nil, err
		}
		rows := series[string(cid)]
		if snap.Root != ref.Root || len(rows) == 0 {
			return nil, fmt.Errorf("frozen snapshot mismatch")
		}
		if ref.Version != 0 {
			if int(ref.Version) != len(rows) {
				return nil, fmt.Errorf("not tail")
			}
			rows = rows[len(rows)-1:]
		}
		req := Request{ref.Position, string(cid), ref.Version, rows}
		q, err := measureQuery(s, codec, ref.Root, req, clock)
		if err != nil {
			return nil, err
		}
		if q.OutputSHA256 != ref.OutputSHA256 || q.OutputBytes != ref.OutputBytes {
			return nil, fmt.Errorf("prior output mismatch")
		}
		results = append(results, q)
	}
	if len(results) != 8 {
		return nil, fmt.Errorf("unexpected query count")
	}
	return results, nil
}
