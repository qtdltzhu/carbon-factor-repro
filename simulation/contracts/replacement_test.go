package contracts_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	frv2 "carbon-chain-lab/contracts/generated/factorregistryv2"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

type e2RunPlan struct {
	Rounds     int `json:"rounds_g0"`
	Region     uint32
	Industry   uint16
	FactorType string `json:"factor_type"`
	Versions   []struct {
		Version uint32
		Start   uint64
		Value   int64  `json:"value_x1e4"`
		Source  string `json:"source_record_id"`
		Record  int    `json:"record_no"`
	}
	Checkpoints map[string]struct {
		At       uint64   `json:"T"`
		Activity []uint64 `json:"t"`
	}
	Paths map[string][]string
}

type e2Version struct {
	V                uint32 `json:"version"`
	Start            uint64 `json:"start"`
	End              uint64 `json:"end"`
	State            uint8  `json:"state"`
	SecurityArchived bool   `json:"security_archived"`
	ApprovedAt       uint64 `json:"approved_at"`
	Value            int64  `json:"value_x1e4"`
	Public           bool   `json:"public"`
	Visible          bool   `json:"visible"`
	Agree            uint32 `json:"agree_votes"`
	Threshold        uint32 `json:"threshold"`
	Deadline         uint64 `json:"vote_deadline"`
	PausedAt         uint64 `json:"paused_at"`
}

func e2Get[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestBatch1E2AtomicG0(t *testing.T) {
	pl := e2RunPlan{}
	content := e2Get(os.ReadFile("protocol.json"))
	if err := json.Unmarshal(content, &pl); err != nil {
		t.Fatal(err)
	}
	if len(pl.Versions) != 3 || pl.Rounds != 5 {
		t.Fatal("missing E2 frozen inputs")
	}
	for _, path := range []string{"a", "b", "c"} {
		for round := 1; round <= pl.Rounds; round++ {
			t.Run(fmt.Sprintf("%s-%02d", path, round), func(t *testing.T) {
				e2G0Run(t, pl, path, round)
			})
		}
	}
}

func e2G0Run(t *testing.T, pl e2RunPlan, path string, round int) {
	t.Helper()
	ctx := context.Background()
	fx := newFinalizedV2Fixture(t)
	defer fx.backend.Close()
	typ := hashOf(pl.FactorType)
	fx.mine(fx.reg.ConfigureFactorType(fx.auth(fx.admin), typ, true))
	cid := e2Get(fx.reg.CidOf(nil, pl.Region, pl.Industry, typ))
	base := e2Get(fx.client.HeaderByNumber(ctx, nil))
	abi := e2Get(frv2.FactorRegistryV2MetaData.GetAbi())
	emit := func(row map[string]any) {}
	if out := os.Getenv("BATCH1_E2_RAW_DIR"); out != "" {
		if !filepath.IsAbs(out) {
			t.Fatal("BATCH1_E2_RAW_DIR must be absolute")
		}
		f := e2Get(os.OpenFile(filepath.Join(out, fmt.Sprintf("g0-%s-%02d.jsonl", path, round)), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644))
		defer f.Close()
		enc := json.NewEncoder(f)
		emit = func(row map[string]any) {
			row["path"], row["round"], row["evidence"] = path, round, "G0_simulated_EVM"
			if err := enc.Encode(row); err != nil {
				t.Fatal(err)
			}
		}
	}
	regOrgs := []string{}
	uniqueOrgs := map[[32]byte]bool{}
	for _, r := range fx.regulators {
		o := e2Get(fx.gov.OrgIdHashOf(nil, r.addr))
		if o == ([32]byte{}) || uniqueOrgs[o] {
			t.Fatal("distinct registered regulator organizations required")
		}
		uniqueOrgs[o] = true
		regOrgs = append(regOrgs, common.Hash(o).Hex())
	}
	role := e2Get(fx.gov.RoleOf(nil, fx.enterprise.addr))
	win, delay := e2Get(fx.reg.VotingWindow(nil)), e2Get(fx.reg.ActivationDelay(nil))
	if role != 4 || len(regOrgs) != 3 || win != 100 || delay != 10 {
		t.Fatal("fixture policy mismatch")
	}
	emit(map[string]any{"kind": "fixture", "T0": base.Time, "block": base.Number.Uint64(), "block_hash": base.Hash(), "chain_id": fx.chainID.String(), "block_gas_limit": base.GasLimit, "runtime": runtime.Version(), "goarch": runtime.GOARCH, "goos": runtime.GOOS, "voting_window": win, "activation_delay": delay, "factor_registry": fx.regAddr, "registry_runtime_keccak256": crypto.Keccak256Hash(e2Get(fx.client.CodeAt(ctx, fx.regAddr, base.Number))), "target_cid": common.Hash(cid), "enterprise_address": fx.enterprise.addr, "enterprise_role": role, "enterprise_org": common.Hash(e2Get(fx.gov.OrgIdHashOf(nil, fx.enterprise.addr))), "regulator_org_hashes": regOrgs})

	// AdjustTime mines an empty block at this exact relative time. Transaction blocks follow by one second.
	advance := func(relative uint64) {
		wanted := base.Time + relative
		previous := e2Get(fx.client.HeaderByNumber(ctx, nil)).Time
		if previous > wanted {
			t.Fatalf("overshot scheduled time %d", relative)
		}
		if previous < wanted {
			if err := fx.advanceClock(time.Duration(wanted-previous) * time.Second); err != nil {
				t.Fatal(err)
			}
		}
		if e2Get(fx.client.HeaderByNumber(ctx, nil)).Time != wanted {
			t.Fatal("clock mismatch")
		}
	}
	snapshot := func(h *types.Header, operation string) []e2Version {
		o := &bind.CallOpts{BlockNumber: h.Number, From: fx.enterprise.addr, Context: ctx}
		latest, floor, security := e2Get(fx.reg.LatestVer(o, cid)), e2Get(fx.reg.RecoveryFloorVersion(o, cid)), e2Get(fx.reg.CidSecurityStatus(o, cid))
		if security != 0 || floor != 0 {
			t.Fatal("public eligible fixture deviated")
		}
		vs := []e2Version{}
		for i := uint32(1); i <= latest; i++ {
			f, b := e2Get(fx.reg.Factors(o, cid, i)), e2Get(fx.reg.VoteBox(o, cid, i))
			v := e2Version{i, f.ValidFrom, f.ValidTo, f.State, f.SecurityArchived, f.ApprovedAt, f.Value.Int64(), f.OwnerOrgIdHash == ([32]byte{}), e2Get(fx.reg.Visible(o, cid, i, fx.enterprise.addr)), b.AgreeVotes, b.TauSnap, b.Deadline, e2Get(fx.reg.PausedAt(o, cid, i))}
			if i > 3 || v.Start != base.Time+pl.Versions[i-1].Start || !v.Public || !v.Visible || v.Value != pl.Versions[i-1].Value || (v.End != 0 && v.End < v.Start) {
				t.Fatalf("unexpected public factor v%d", i)
			}
			vs = append(vs, v)
		}
		for i, a := range vs {
			for _, b := range vs[i+1:] {
				if a.ApprovedAt != 0 && b.ApprovedAt != 0 && a.Start != a.End && b.Start != b.End && (a.End == 0 || b.Start < a.End) && (b.End == 0 || a.Start < b.End) {
					t.Fatalf("approved ranges intersect: v%d,v%d", a.V, b.V)
				}
			}
		}
		emit(map[string]any{"kind": "state", "event": operation, "block": h.Number.Uint64(), "block_hash": h.Hash(), "T": h.Time, "offset": h.Time - base.Time, "floor": floor, "cid_security": security, "pending_version": e2Get(fx.reg.PendingVersion(o, cid)), "versions": vs})
		return vs
	}

	observedCheckpoints := []string{}
	checkpoint := func(id string) {
		point := pl.Checkpoints[id]
		advance(point.At)
		h := e2Get(fx.client.HeaderByNumber(ctx, nil))
		vs := snapshot(h, id)
		observedCheckpoints = append(observedCheckpoints, id)
		for i, activity := range point.Activity {
			if activity > point.At {
				t.Fatalf("%s has future activity", id)
			}
			tm := base.Time + activity
			candidates := []uint32{}
			var enum uint32
			var val int64
			for _, v := range vs {
				if v.ApprovedAt != 0 && (v.State == 4 || v.State == 6 && !v.SecurityArchived) && v.Start <= tm && (v.End == 0 || tm < v.End) && v.Public && v.Visible {
					candidates = append(candidates, v.V)
					enum = v.V
					val = v.Value
				}
			}
			opts := &bind.CallOpts{BlockNumber: h.Number, From: fx.enterprise.addr, Context: ctx}
			matched := e2Get(fx.reg.FindMatch(opts, cid, tm, fx.enterprise.addr))
			current := e2Get(fx.reg.CurrentEffectiveVersion(opts, cid, tm, fx.enterprise.addr))
			emit(map[string]any{"kind": "query", "event": id, "query_id": fmt.Sprintf("%s.%02d", id, i+1), "block": h.Number.Uint64(), "block_hash": h.Hash(), "T": h.Time, "t": tm, "activity_offset": activity, "caller": "public-enterprise", "candidates": candidates, "enum_version": enum, "enum_value": val, "find_version": matched.MatchedVersion, "find_value": matched.FactorValue.Int64(), "current_version": current.MatchedVersion, "current_value": current.FactorValue.Int64()})
			if len(candidates) > 1 || matched.MatchedVersion != enum || current.MatchedVersion != enum || matched.FactorValue.Int64() != val || current.FactorValue.Int64() != val {
				t.Fatalf("%s public matcher mismatch", id)
			}
		}
	}
	tx := func(id, actor, action string, ver uint32, at uint64, send func() (*types.Transaction, error)) {
		advance(at - 1)
		before := e2Get(fx.client.HeaderByNumber(ctx, nil))
		r := fx.mine(send())
		h := e2Get(fx.client.HeaderByNumber(ctx, r.BlockNumber))
		if h.Time != base.Time+at || h.Hash() != r.BlockHash || before.Hash() != h.ParentHash {
			t.Fatalf("unexpected receipt block %s", id)
		}
		names := []string{}
		for _, lg := range r.Logs {
			if lg.Address == fx.regAddr {
				names = append(names, e2Get(abi.EventByID(lg.Topics[0])).Name)
			}
		}
		emit(map[string]any{"kind": "receipt", "event": id, "actor": actor, "action": action, "version": ver, "expected_status": 1, "T": h.Time, "offset": at, "previous_block": before.Number.Uint64(), "previous_block_hash": before.Hash(), "event_names": names, "receipt": r})
		vs := snapshot(h, id)
		if action == "threshold" {
			successor := vs[ver-1]
			if successor.ApprovedAt != h.Time || successor.State != 4 || successor.Threshold != 3 || successor.Agree != 3 || successor.Deadline < h.Time || successor.Start < h.Time+delay {
				t.Fatalf("%s threshold postconditions", id)
			}
			approved, closed := false, false
			for _, lg := range r.Logs {
				if e, err := fx.reg.ParseApproved(*lg); err == nil {
					approved = e.Version == ver && e.Cid == cid && e.ValidFrom == successor.Start
				}
				if e, err := fx.reg.ParseNormalVersionArchived(*lg); err == nil {
					closed = e.Version+1 == ver && e.Cid == cid && e.ValidTo == successor.Start
				}
			}
			if !approved || closed != (ver > 1) || (ver > 1 && (vs[ver-2].End != successor.Start || vs[ver-2].State != 6 || vs[ver-2].SecurityArchived)) {
				t.Fatalf("%s did not close previous and approve next in the same receipt", id)
			}
		}
		if action == "pause" && (vs[1].State != 7 || vs[1].PausedAt != h.Time) {
			t.Fatal("pause postcondition")
		}
		if action == "confirm_archive" && (vs[1].State != 6 || !vs[1].SecurityArchived || vs[1].End != base.Time+pl.Checkpoints["K4"].At) {
			t.Fatal("security archive postcondition")
		}
	}
	version := func(ver uint32, firstAt uint64) {
		v := pl.Versions[ver-1]
		id := fmt.Sprintf("v%d-", ver)
		tx(id+"propose", "expert-a", "propose", ver, firstAt, func() (*types.Transaction, error) {
			return fx.reg.Propose(fx.auth(fx.expert), pl.Region, pl.Industry, typ, big.NewInt(v.Value), 0, hashOf("e2-public-method"), base.Time+v.Start, [32]byte{})
		})
		if ver == 3 {
			checkpoint("C1")
		}
		tx(id+"verify", "expert-b", "verify", ver, firstAt+2, func() (*types.Transaction, error) { return fx.reg.Verify(fx.auth(fx.reviewer), cid, ver) })
		if ver == 3 {
			checkpoint("C2")
		}
		for i, r := range fx.regulators {
			action := "vote"
			if i == 2 {
				action = "threshold"
			}
			tx(fmt.Sprintf("%svote%d", id, i+1), fmt.Sprintf("regulator-%d", i+1), action, ver, firstAt+4+uint64(i)*2, func() (*types.Transaction, error) { return fx.reg.Vote(fx.auth(r), cid, ver, true) })
			if ver == 2 && i == 1 {
				checkpoint("K0")
			}
			if ver == 3 {
				checkpoint(fmt.Sprintf("C%d", 3+i))
			}
		}
	}
	version(1, 10)
	version(2, 210)
	for _, id := range []string{"K1", "K2", "K3"} {
		checkpoint(id)
	}
	switch path {
	case "a":
	case "b":
		tx("pause-v2", "regulator-1", "pause", 2, 510, func() (*types.Transaction, error) {
			return fx.reg.StartEmergencyPause(fx.auth(fx.regulators[0]), cid, 2, hashOf("e2-public-review"))
		})
		checkpoint("K4")
		tx("archive-v2", "regulator-2", "confirm_archive", 2, 512, func() (*types.Transaction, error) {
			return fx.reg.ResolveEmergencyPause(fx.auth(fx.regulators[1]), cid, 2, true, hashOf("e2-public-confirmation"))
		})
		checkpoint("K5")
	case "c":
		version(3, 520)
		checkpoint("C6")
	default:
		t.Fatal("unknown path")
	}
	if fmt.Sprint(observedCheckpoints) != fmt.Sprint(pl.Paths[path]) {
		t.Fatal("checkpoint coverage mismatch")
	}
}
