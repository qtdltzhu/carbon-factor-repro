// Installed only as a virtual test file by go test -overlay; production packages are unchanged.
package contracts_test

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/core/types"
)

func p4Must[T any](t *testing.T, v T, err error) T {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestV12Batch1E1P4(t *testing.T) {
	var plan e2RunPlan
	if err := json.Unmarshal(e2Get(os.ReadFile("protocol.json")), &plan); err != nil {
		t.Fatal(err)
	}
	out := os.Getenv("V12_E1_OUT")
	if out == "" {
		t.Skip("set V12_E1_OUT to a fresh evidence directory")
	}
	makeLog := func(name string) *json.Encoder {
		f, err := os.OpenFile(filepath.Join(out, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := f.Close(); err != nil {
				t.Error(err)
			}
		})
		return json.NewEncoder(f)
	}
	queries, events := makeLog("p4-observations.jsonl"), makeLog("p4-events.jsonl")
	write := func(w *json.Encoder, obj any) {
		if err := w.Encode(obj); err != nil {
			t.Fatal(err)
		}
	}
	fx := newFinalizedV2Fixture(t)
	defer fx.backend.Close()
	ctx := context.Background()
	typ, reason := hashOf("electricity"), hashOf("v12 batch1 E1 P4")
	const region, industry = 110000, 8
	cid, err := fx.reg.CidOf(nil, region, industry, typ)
	if err != nil {
		t.Fatal(err)
	}
	asHex := func(b [32]byte) string {
		if b == [32]byte{} {
			return "0"
		}
		return hex.EncodeToString(b[:])
	}
	header := func() *types.Header { h, e := fx.client.HeaderByNumber(ctx, nil); return p4Must(t, h, e) }
	// June/August are specified without a year. Use the next April after genesis, UTC.
	year := time.Unix(int64(header().Time), 0).UTC().Year() + 1
	at := func(m time.Month, d, h int) uint64 { return uint64(time.Date(year, m, d, h, 0, 0, 0, time.UTC).Unix()) }
	jump := func(ts uint64) {
		h := header()
		if ts < h.Time {
			t.Fatalf("nonmonotone clock %d < %d", ts, h.Time)
		}
		if ts > h.Time {
			if e := fx.advanceClock(time.Duration(ts-h.Time) * time.Second); e != nil {
				t.Fatal(e)
			}
		}
		if header().Time != ts {
			t.Fatalf("wrong header time for requested %d", ts)
		}
	}
	kind := ""
	approved := map[uint32]uint64{}
	logTx := func(tx *types.Transaction, e error) {
		rc := fx.mine(tx, e)
		h, e := fx.client.HeaderByNumber(ctx, rc.BlockNumber)
		if e != nil {
			t.Fatal(e)
		}
		got := uint32(0)
		for _, lg := range rc.Logs {
			if lg.Address != fx.regAddr {
				continue
			}
			if a, e := fx.reg.ParseApproved(*lg); e == nil {
				if a.Cid != cid || a.Version == 0 || approved[a.Version] != 0 {
					t.Fatal("invalid approval event")
				}
				approved[a.Version] = h.Time
				got = a.Version
			}
		}
		write(events, map[string]any{"kind": kind, "tx": tx.Hash().Hex(), "block": rc.BlockNumber.Uint64(), "block_hash": rc.BlockHash.Hex(), "tx_index": rc.TransactionIndex, "time": h.Time, "approved_version": got, "receipt": rc})
	}
	kind = "configure_type"
	logTx(fx.reg.ConfigureFactorType(fx.auth(fx.admin), typ, true))
	approve := func(n uint32, val int64, start uint64, owner [32]byte) {
		kind = "propose"
		logTx(fx.reg.Propose(fx.auth(fx.expert), region, industry, typ, big.NewInt(val), 0, hashOf("v12-P4-method"), start, owner))
		kind = "verify"
		logTx(fx.reg.Verify(fx.auth(fx.reviewer), cid, n))
		for _, r := range fx.regulators {
			kind = "vote"
			logTx(fx.reg.Vote(fx.auth(r), cid, n, true))
		}
		if approved[n] == 0 {
			t.Fatalf("missing Approved receipt v%d", n)
		}
	}
	query := func(id string, ts uint64, who string, want uint32) {
		caller := fx.enterprise
		if who == "V" {
			caller = fx.enterprise2
		}
		h := header()
		o := &bind.CallOpts{From: caller.addr, BlockNumber: h.Number, Context: ctx}
		role, e := fx.gov.RoleOf(o, caller.addr)
		if e != nil {
			t.Fatal(e)
		}
		org, e := fx.gov.OrgIdHashOf(o, caller.addr)
		if e != nil {
			t.Fatal(e)
		}
		sec, e := fx.reg.CidSecurityStatus(o, cid)
		if e != nil {
			t.Fatal(e)
		}
		floor, e := fx.reg.RecoveryFloorVersion(o, cid)
		if e != nil {
			t.Fatal(e)
		}
		latest, e := fx.reg.LatestVer(o, cid)
		if e != nil {
			t.Fatal(e)
		}
		factors := []map[string]any{}
		for n := uint32(1); n <= latest; n++ {
			v, e := fx.reg.Factors(o, cid, n)
			if e != nil {
				t.Fatal(e)
			}
			factors = append(factors, map[string]any{"n": n, "value": v.Value.Uint64(), "s": v.ValidFrom, "e": v.ValidTo, "state": v.State, "secure": v.SecurityArchived, "prev": v.PrevVer, "owner": asHex(v.OwnerOrgIdHash), "approved_at": v.ApprovedAt, "event_time": approved[n]})
		}
		a, e := fx.reg.FindMatch(o, cid, ts, caller.addr)
		if e != nil {
			t.Fatal(e)
		}
		b, e := fx.reg.CurrentEffectiveVersion(o, cid, ts, caller.addr)
		if e != nil {
			t.Fatal(e)
		}
		est, ee := fx.mat.EstimateEmission(o, region, industry, typ, ts, big.NewInt(2))
		obs := map[string]any{"version": 0, "value": nil, "emission": nil, "error": ""}
		if ee == nil {
			if est.Cid != cid {
				t.Fatal("estimate CID")
			}
			obs["version"], obs["value"], obs["emission"] = est.MatchedVersion, est.FactorValue.Uint64(), est.EmissionX1e4.Uint64()
		} else {
			obs["error"] = ee.Error()
		}
		write(queries, map[string]any{"id": id, "cid": "C", "physical_cid": asHex(cid), "caller": who, "address": caller.addr.Hex(), "role": role, "org": asHex(org), "disabled": sec == 1, "floor": floor, "latest": latest, "versions": factors, "t": ts, "T": h.Time, "block": h.Number.Uint64(), "hash": h.Hash().Hex(), "amount": 2, "find": []uint64{uint64(a.MatchedVersion), a.FactorValue.Uint64()}, "current": []uint64{uint64(b.MatchedVersion), b.FactorValue.Uint64()}, "estimate": obs, "intended_version": want})
		if a.MatchedVersion != want || b.MatchedVersion != want {
			t.Fatalf("%s wrong version %d %d want %d", id, a.MatchedVersion, b.MatchedVersion, want)
		}
	}
	jump(at(time.April, 15, 12))
	approve(1, plan.Versions[0].Value, at(time.May, 1, 0), [32]byte{})
	jump(at(time.June, 1, 12) - 5)
	approve(2, plan.Versions[1].Value, at(time.July, 1, 0), orgHash("enterprise-a"))
	if approved[2] != at(time.June, 1, 12) {
		t.Fatal("v2 was not approved at fixed June 1 coordinate")
	}
	t1, t2 := at(time.June, 15, 12), at(time.July, 15, 12)
	jump(at(time.June, 20, 12))
	query("P4-01-intro-june", t1, "U", 1)
	jump(at(time.August, 1, 12) - 1)
	query("P4-02-before-pause", t2, "U", 2)
	kind = "pause"
	logTx(fx.reg.StartEmergencyPause(fx.auth(fx.regulators[0]), cid, 2, reason))
	if header().Time != at(time.August, 1, 12) {
		t.Fatal("wrong Aug 1 pause coordinate")
	}
	jump(at(time.August, 2, 12))
	query("P4-03-intro-august", t2, "U", 0)
	kind = "expire_pause"
	logTx(fx.reg.ExpireEmergencyPause(fx.auth(fx.enterprise), cid, 2))
	query("P4-04-expired-pause-released", t2, "U", 2)
	kind = "pause"
	logTx(fx.reg.StartEmergencyPause(fx.auth(fx.regulators[0]), cid, 2, reason))
	query("P4-05-second-pause", t2, "U", 0)
	kind = "release_pause"
	logTx(fx.reg.ResolveEmergencyPause(fx.auth(fx.regulators[1]), cid, 2, false, reason))
	query("P4-06-allowed-owner", t2, "U", 2)
	query("P4-07-denied-other-org", t2, "V", 0)
	query("P4-06b-exact-repeat", t2, "U", 2)
	query("P4-08-before-disable", t1, "U", 1)
	kind = "propose_disable"
	logTx(fx.reg.ProposeCIDDisable(fx.auth(fx.regulators[0]), cid, reason))
	kind = "confirm_disable"
	logTx(fx.reg.ConfirmCIDDisable(fx.auth(fx.regulators[1]), cid))
	query("P4-09-disabled", t1, "U", 0)
	kind = "propose_recovery"
	logTx(fx.reg.ProposeCIDRecover(fx.auth(fx.regulators[0]), cid, 2, reason))
	kind = "confirm_recovery"
	logTx(fx.reg.ConfirmCIDRecover(fx.auth(fx.regulators[1]), cid))
	query("P4-10-below-floor", t1, "U", 0)
	query("P4-11-at-floor", t2, "U", 2)
	kind = "pause"
	logTx(fx.reg.StartEmergencyPause(fx.auth(fx.regulators[0]), cid, 2, reason))
	paused := header().Time
	kind = "security_archive"
	logTx(fx.reg.ResolveEmergencyPause(fx.auth(fx.regulators[1]), cid, 2, true, reason))
	query("P4-12-security-archive", t2, "U", 0)
	query("P4-13-archive-right-edge", paused, "U", 0)
	approve(3, plan.Versions[2].Value, at(time.August, 5, 0), [32]byte{})
	jump(at(time.August, 6, 12))
	query("P4-14-successor-of-archive", at(time.August, 5, 0), "U", 3)
	t.Logf("UTC year=%d; %s; 15 logical queries including one exact-repeat control; 45 read calls; zero formal transactions", year, fmt.Sprintf("%x", cid))
}
