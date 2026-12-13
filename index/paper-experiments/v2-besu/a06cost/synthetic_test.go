package a06cost

import (
	vc "carbon-chain-lab/paper-experiments/v2-besu/a05snapshot"
	dmt "carbon-chain-lab/paper-experiments/v2-besu/a06dmt"
	"testing"
)

func exercise[P any](t *testing.T, w workload, store sideStore[P], codec witnessCodec[P]) {
	t.Helper()
	defer store.Close()
	clock, err := newMeasurementClock()
	if err != nil {
		t.Fatal(err)
	}
	roots := map[int64]string{}
	base, err := store.Head()
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range w.ops {
		op.Base, op.Position, op.ExpectedRoot = base.Position, base.Position+1, base.Root
		snap, err := store.Publish(op)
		if err != nil {
			t.Fatal(err)
		}
		roots[snap.Position] = snap.Root
		base = snap
	}
	for _, req := range w.requests {
		if req.Version == 1 {
			continue
		}
		q, err := measureQuery(store, codec, roots[req.Position], req, clock)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("synthetic only: position=%d version=%d witness_bytes=%d output=%s", req.Position, req.Version, q.WitnessBytes, q.OutputSHA256)
	}
}

func TestSyntheticProofs(t *testing.T) {
	w, err := makeWorkload(32, "reject_until_last")
	if err != nil {
		t.Fatal(err)
	}
	v, err := vc.Open(t.TempDir() + "/vc.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	exercise(t, w, vc.DirectStore{Store: v}, witnessCodec[vc.Compact]{
		func(p *vc.Compact) ([]byte, error) { return encode(p) }, decodeProof[vc.Compact], vc.VerifyCompactTail, vc.VerifyCompactHistory,
	})
	d, err := dmt.Open(t.TempDir() + "/dmt.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	exercise(t, w, dmt.CompactStore{Store: d}, witnessCodec[dmt.Compact]{
		func(p *dmt.Compact) ([]byte, error) { return encode(p) }, decodeProof[dmt.Compact], dmt.VerifyCompactTail, dmt.VerifyCompactHistory,
	})
}
