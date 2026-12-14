package main

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/rawdb"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/types"
	vmrt "github.com/ethereum/go-ethereum/core/vm/runtime"
	"github.com/ethereum/go-ethereum/params"
	"github.com/ethereum/go-ethereum/triedb"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func prepare() {
	config := *triedb.HashDefaults
	config.Preimages = true
	tree := triedb.NewDatabase(rawdb.NewMemoryDatabase(), &config)
	db := state.NewDatabase(tree, nil)
	cc := *params.AllDevChainProtocolChanges
	cc.ChainID = big.NewInt(chainID)
	cc.CancunTime = nil
	cc.PragueTime = nil
	cc.OsakaTime = nil
	cfg := &vmrt.Config{ChainConfig: &cc, Time: coord(1) - 1500, GasLimit: 30000000, State: must(state.New(types.EmptyRootHash, db)), BlockNumber: big.NewInt(1)}
	out := must(os.OpenFile(filepath.Join(ev, "preload-message-transcript.jsonl.gz"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600))
	g := gzip.NewWriter(out)
	log := json.NewEncoder(g)
	steps := 0
	step := func(actor, n, fn string, input []byte) {
		steps++
		cfg.Origin = plan.Actors[actor]
		cfg.BlockNumber = big.NewInt(int64(steps))
		cfg.State.SetTxContext(common.BigToHash(big.NewInt(int64(steps))), 0)
		check(log.Encode(map[string]any{"n": steps, "time": cfg.Time, "actor": actor, "instance": n, "method": fn, "input": hexutil.Encode(input)}))
	}
	create := func(n, k string, args ...any) common.Address {
		b := append(slices.Clone(bins[k]), abiData(k, "", args...)...)
		step("A", n, "constructor", abiData(k, "", args...))
		_, addr, _, err := vmrt.Create(b, cfg)
		if err != nil {
			panic(fmt.Sprintf("create %s: %v", n, err))
		}
		cfg.State.Finalise(true)
		deployed[n] = Inst{k, addr}
		return addr
	}
	call := func(actor, n, fn string, args ...any) []byte {
		x := target(n)
		b := abiData(x.Type, fn, args...)
		step(actor, n, fn, b)
		res, _, e := vmrt.Call(x.Address, b, cfg)
		if e != nil {
			panic(fmt.Sprintf("%d %s %s failed: %v (%x)", steps, n, fn, e, res))
		}
		cfg.State.Finalise(true)
		return res
	}
	for _, k := range slices.Sorted(maps.Keys(plan.Governors)) {
		n := govname(k)
		create(n, "AuthorityGovernorV2")
		for _, a := range slices.Sorted(maps.Keys(plan.Governors[k])) {
			r := plan.Governors[k][a]
			if r.Role <= 1 {
				continue
			}
			call("A", n, "addMember", plan.Actors[a], r.Role, common.HexToHash(r.Org))
		}
		call("A", n, "finalizeBootstrap")
		for _, a := range slices.Sorted(maps.Keys(plan.Governors[k])) {
			r := plan.Governors[k][a]
			role := call("A", n, "roleOf", plan.Actors[a])
			org := call("A", n, "orgIdHashOf", plan.Actors[a])
			affirm(new(big.Int).SetBytes(role).Uint64() == uint64(r.Role) && common.BytesToHash(org) == common.HexToHash(r.Org), "role/org mismatch")
		}
	}
	def := target(govname(plan.DefaultGovernor)).Address
	for r := 1; r <= 5; r++ {
		for _, first := range []bool{false, true} {
			gname := e10("G1S", r, first)
			create(gname, "G1Safe", def, uint64(100), uint64(10))
			call("A", gname, "configureFactorType", typ, true)
			}}
// Legal official-governance calls in monotonically advancing synthetic block time, across all five rounds.
	for v := 1; v <= 190; v++ {
		s := coord(v)
		for phase := 0; phase < 6; phase++ {
			cfg.Time = s - 150 + uint64(phase*5)
			for r := 1; r <= 5; r++ {
				n := e10("G1S", r, false)
				
				switch phase {
				case 0:
					call("P", n, "propose", region, industry, typ, val(v), uint64(55), method, s, zero)
				case 1:
					call("Q", n, "verify", cid, uint32(v))
				case 2, 3, 4:
					call(fmt.Sprintf("R%d", phase-2), n, "vote", cid, uint32(v), true)
				case 5:
					if v > 1 {
						call("R2", n, "finishClose", cid, uint32(v-1), uint32(v), s)
					}
					
				}
			}
		}
	}
	for r := 1; r <= 5; r++ {
		n := e10("G1S", r, false)
		raw := call("U", n, "latestVer", cid)
		affirm(new(big.Int).SetBytes(raw).Uint64() == 190, "prefix length")
		ret := call("U", n, "findMatch", cid, coord(190), plan.Actors["U"])
		affirm(new(big.Int).SetBytes(ret[:32]).Uint64() == 190, "prefix correctness")
	}
	root := must(cfg.State.Commit(uint64(steps), true, false))
	check(tree.Commit(root, true))
	tree.WritePreimages()
	rd := must(state.New(root, db))
	dump := rd.RawDump(&state.DumpConfig{OnlyWithAddresses: true})
	alloc := map[string]any{}
	total := 0
	seen := map[common.Address]bool{}
	for _, x := range deployed {
		a := dump.Accounts[x.Address.String()]
		affirm(len(a.Code) > 0 && a.Nonce > 0, "missing exported account "+x.Address.String())
		slots := map[string]string{}
		for key, v := range a.Storage {
			val := common.HexToHash(v)
			affirm(rd.GetState(x.Address, key) == val, "storage roundtrip")
			slots[key.Hex()] = val.Hex()
		}
		if x.Type == "G1Safe" {
			affirm(len(slots) > 0, "empty registry storage")
		}
		seen[x.Address] = true
		total += len(slots)
		alloc[strings.ToLower(x.Address.Hex())] = map[string]any{"balance": "0x0", "nonce": hexutil.EncodeUint64(a.Nonce), "code": hexutil.Encode(a.Code), "storage": slots}
	}
	affirm(len(seen) == len(deployed), "contract address reused unintentionally")
	save("contracts-public-alloc.json", map[string]any{"chainId": chainID, "alloc": alloc})
	save("instances-public.json", deployed)
	check(g.Close())
	check(out.Close())
	save("阶段02_预置.json", map[string]any{"status": "prepared", "chainId": chainID, "fork": "Shanghai", "EVM_messages": steps, "prestate_origins": "public fresh local identities; constructors and real restricted methods executed as legal local EVM messages, no Besu receipts claimed", "instances": len(deployed), "nonzero_storage_slots": total, "preloaded_state_root": root.Hex(), "admin_virtual_CREATE_nonce": cfg.State.GetNonce(plan.Actors["A"])})
	fmt.Println("prepared", len(deployed), "contracts,", total, "nonzero storage slots,", steps, "public EVM messages")
}
