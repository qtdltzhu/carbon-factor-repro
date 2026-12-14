package main

import (
	"compress/gzip"
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	vmrt "github.com/ethereum/go-ethereum/core/vm/runtime"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const out = "@RUNS@/第四批实验_E12_20261115/夹具"
const chainID = 2026111504

var ids = big.NewInt(chainID)
var p map[string]any
var abiBy = map[string]abi.ABI{}
var binBy = map[string][]byte{}
var sign = map[string]*ecdsa.PrivateKey{}
var actors = map[string]common.Address{}
var values []int64
var typ = crypto.Keccak256Hash([]byte("electricity"))
var meth = crypto.Keccak256Hash([]byte("batch3-v12-method"))
var cid = common.HexToHash("0xb92a89aa5fbabe6a7bf42958c8efe2b9c0f8ee5bb654a4aa88c777ff0f5e4596")
var zero common.Hash
var wei = new(big.Int).Exp(big.NewInt(10), big.NewInt(24), nil)

func must[T any](x T, e error) T {
	if e != nil {
		panic(e)
	}
	return x
}
func ck(e error) {
	if e != nil {
		panic(e)
	}
}
func ok(x bool, reason string) {
	if !x {
		panic(reason)
	}
}
func load(f string, v any) { ck(json.Unmarshal(must(os.ReadFile(f)), v)) }
func save(f string, v any) {
	ck(os.WriteFile(filepath.Join(out, f), must(json.MarshalIndent(v, "", "  ")), 0600))
}
func packed(k, fn string, args ...any) []byte { return must(abiBy[k].Pack(fn, args...)) }
func start(v int) uint64                      { return 0x68010101 + uint64(v)*257 }
func setup(draft string) {
	load(filepath.Join(out, draft), &p)
	for _, k := range []string{"B2", "CarbonMatcherV2", "AuthorityGovernorV2", "FactorRegistryV2"} {
		b := must(os.ReadFile(filepath.Join(out, "build", k+".abi")))
		abiBy[k] = must(abi.JSON(strings.NewReader(string(b))))
		binBy[k] = must(hex.DecodeString(string(must(os.ReadFile(filepath.Join(out, "build", k+".bin"))))))
	}
	var keys map[string]string
	load(filepath.Join(os.Getenv("TEMP"), "codex-local-experiments", "batch4v12-fixtures-20261115", "new-signers.json"), &keys)
	for n, h := range keys {
		key := must(crypto.HexToECDSA(h))
		sign[n] = key
		actors[n] = crypto.PubkeyToAddress(key.PublicKey)
		ok(actors[n] == common.HexToAddress(p["participants"].(map[string]any)[n].(map[string]any)["address"].(string)), n)
	}
	load(filepath.Join(out, "build", "values.json"), &values)
}
func org(n string) common.Hash {
	return common.HexToHash(p["participants"].(map[string]any)[n].(map[string]any)["org"].(string))
}
func addr(x any) common.Address { return common.HexToAddress(x.(string)) }
func chainConfig() *params.ChainConfig {
	cc := *params.AllDevChainProtocolChanges
	cc.ChainID = ids
	cc.CancunTime = nil
	cc.PragueTime = nil
	cc.OsakaTime = nil
	return &cc
}
func prepare() {
	setup("fixtures-draft.json")
	s := must(state.New(types.EmptyRootHash, state.NewDatabaseForTesting()))
	stg := map[common.Address]map[common.Hash]bool{}
	conf := chainConfig()
	sn := types.NewEIP155Signer(ids)
	opN := 0
	clock := start(1) - 10000
	file := must(os.OpenFile(filepath.Join(out, "legal-preparation-actions.jsonl.gz"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600))
	gz := gzip.NewWriter(file)
	rec := json.NewEncoder(gz)
	send := func(who, kind string, dest *common.Address, input []byte, version int) common.Address {
		from := actors[who]
		n := s.GetNonce(from)
		to := crypto.CreateAddress(from, n)
		if dest != nil {
			to = *dest
		}
		ctx := vm.BlockContext{CanTransfer: core.CanTransfer, Transfer: core.Transfer, GetHash: func(uint64) common.Hash { return zero }, BlockNumber: big.NewInt(int64(opN + 1)), Time: clock, GasLimit: 30_000_000, Difficulty: big.NewInt(0), BaseFee: big.NewInt(0), Random: &zero}
		hooks := &tracing.Hooks{OnStorageChange: func(a common.Address, k, old, new common.Hash) {
			if stg[a] == nil {
				stg[a] = map[common.Hash]bool{}
			}
			stg[a][k] = true
		}}
		v := vm.NewEVM(ctx, state.NewHookedState(s, hooks), conf, vm.Config{})
		signed := must(types.SignTx(types.NewTx(&types.LegacyTx{Nonce: n, To: dest, Data: input, Gas: 30_000_000, Value: big.NewInt(0), GasPrice: big.NewInt(0)}), sn, sign[who]))
		m := must(core.TransactionToMessage(signed, sn, big.NewInt(0)))
		s.SetTxContext(signed.Hash(), 0)
		r := must(core.ApplyMessage(v, m, new(core.GasPool).AddGas(30_000_000)))
		ok(!r.Failed(), fmt.Sprintf("invalid legal E12 preparation %s %s v%d at %d: %v", who, kind, version, clock, r.Err))
		s.Finalise(true)
		opN++
		ck(rec.Encode(map[string]any{"step": opN, "timestamp": clock, "sender": from, "alias": who, "action": kind, "to_effective": to, "version": version, "input_keccak": crypto.Keccak256Hash(input), "signed_message_hash": signed.Hash(), "success": true}))
		return to
	}
	create := func(who, k string, args ...any) common.Address {
		return send(who, "CREATE-"+k, nil, append(slices.Clone(binBy[k]), packed(k, "", args...)...), 0)
	}
	gov := create("admin", "AuthorityGovernorV2")
	clock++
	actorNames := slices.Sorted(maps.Keys(actors))
	txAliases := []string{}
	for _, a := range actorNames {
		if a == "deployer" || a == "admin" {
			continue
		}
		role := uint8(4)
		if a == "proposer" || a == "reviewer" {
			role = 2
		} else if strings.HasPrefix(a, "reg") {
			role = 3
		} else {
			txAliases = append(txAliases, a)
		}
		send("admin", "addMember", &gov, packed("AuthorityGovernorV2", "addMember", actors[a], role, org(a)), 0)
	}
	clock++
	send("admin", "finalizeBootstrap", &gov, packed("AuthorityGovernorV2", "finalizeBootstrap"), 0)
	clock++
	reg := create("admin", "FactorRegistryV2", gov, uint64(100), uint64(10))
	send("admin", "configureFactorType", &reg, packed("FactorRegistryV2", "configureFactorType", typ, true), 0)
	for i := 1; i <= 200; i++ {
		v := uint32(i)
		t := start(i)
		clock = t - 150
		send("proposer", "propose", &reg, packed("FactorRegistryV2", "propose", uint32(310000), uint16(65535), typ, big.NewInt(values[i-1]), uint64(55), meth, t, zero), i)
		clock = t - 145
		send("reviewer", "verify", &reg, packed("FactorRegistryV2", "verify", cid, v), i)
		for j := 0; j < 3; j++ {
			clock = t - 140 + uint64(5*j)
			send(fmt.Sprintf("reg%d", j), "vote", &reg, packed("FactorRegistryV2", "vote", cid, v, true), i)
		}
	}
	targetAlloc := map[string]any{}
	for _, a := range []common.Address{gov, reg} {
		m := map[string]string{}
		for k := range stg[a] {
			value := s.GetState(a, k)
			if value != zero {
				m[k.Hex()] = value.Hex()
			}
		}
		targetAlloc[strings.ToLower(a.Hex())] = map[string]any{"balance": "0x0", "nonce": hexutil.EncodeUint64(s.GetNonce(a)), "code": hexutil.Encode(s.GetCode(a)), "storage": m}
	}
	for _, a := range actorNames {
		if a == "deployer" || slices.Contains(txAliases, a) {
			ok(s.GetNonce(actors[a]) == 0, "sample/deployer nonce polluted")
			targetAlloc[strings.ToLower(actors[a].Hex())] = map[string]any{"balance": hexutil.EncodeBig(wei), "nonce": "0x0"}
		} else {
			targetAlloc[strings.ToLower(actors[a].Hex())] = map[string]any{"balance": "0x0", "nonce": hexutil.EncodeUint64(s.GetNonce(actors[a]))}
		}
	}
	clock = start(200) + 1
	view := func(k string, to common.Address, who, fn string, args ...any) []any {
		cfg := &vmrt.Config{ChainConfig: conf, Time: clock, GasLimit: 30_000_000, State: s, BlockNumber: big.NewInt(int64(opN + 1)), Origin: actors[who]}
		r, _, e := vmrt.Call(to, packed(k, fn, args...), cfg)
		ck(e)
		return must(abiBy[k].Unpack(fn, r))
	}
	rcid := view("FactorRegistryV2", reg, "admin", "cidOf", uint32(310000), uint16(65535), typ)
	ok(rcid[0].([32]byte) == cid, "CID")
	sweep := []map[string]any{}
	for i := 1; i <= 200; i++ {
		f := view("FactorRegistryV2", reg, "admin", "factors", cid, uint32(i))
		e := uint64(0)
		state := uint8(4)
		if i < 200 {
			e = start(i + 1)
			state = 6
		}
		ok(f[0].(uint64) == start(i) && f[1].(uint64) == e && f[5].(uint8) == state && !f[6].(bool) && f[7].(uint32) == uint32(i-1) && f[8].(*big.Int).Int64() == values[i-1] && f[12].([32]byte) == zero, "unexpected authenticated history")
		sweep = append(sweep, map[string]any{"version": i, "from": start(i), "to": e, "state": state, "previous": i - 1, "value_x1e4": values[i-1], "approved_at": f[14].(uint64), "owner": "public"})
	}
	save("validated-factor-history.json", sweep)
	cells := p["cells"].([]any)
	byalias := map[string]common.Address{}
	type code struct {
		nonce   uint64
		runtime string
	}
	rt := map[string]code{}
	// Exercise the actual constructors to freeze the addresses/runtime, but export no future deployment or state to genesis.
	for _, v := range cells {
		u := v.(map[string]any)
		a := u["key_alias"].(string)
		if u["arm"] == "READ" {
			continue
		}
		arm := u["arm"].(string)
		n := s.GetNonce(actors["deployer"])
		var target common.Address
		if arm == "B0" {
			target = create("deployer", "CarbonMatcherV2", gov, reg)
		} else {
			target = create("deployer", "B2")
		}
		ok(target == crypto.CreateAddress(actors["deployer"], n), "CREATE identity")
		_, predeployed := targetAlloc[strings.ToLower(target.Hex())]
		ok(!predeployed, "not an empty pre-CREATE address")
		byalias[a] = target
		rt[a] = code{n, crypto.Keccak256Hash(s.GetCode(target)).Hex()}
		ok(view("AuthorityGovernorV2", gov, "admin", "roleOf", actors[a])[0].(uint8) == 4 && view("AuthorityGovernorV2", gov, "admin", "orgIdHashOf", actors[a])[0].([32]byte) == org(a), "enterprise or organization")
		t := start(200)
		nver := 200
		if int(u["depth"].(float64)) == 200 {
			t = start(1)
			nver = 1
		}
		if arm == "B0" {
			parsed := view("CarbonMatcherV2", target, a, "estimateEmission", uint32(310000), uint16(65535), typ, t, big.NewInt(100))
			ok(parsed[0].([32]byte) == cid && parsed[1].(uint32) == uint32(nver) && parsed[2].(*big.Int).Int64() == values[nver-1] && parsed[3].(*big.Int).Int64() == 100*values[nver-1], "local estimate business gate")
		} else {
			res := view("B2", target, a, "matchAndCalculate", crypto.Keccak256Hash([]byte("E12 fixture isolated setup")), uint32(310000), uint16(65535), typ, t, big.NewInt(100))
			ok(res[0].(*big.Int).Sign() == 0, "B2 result")
		}
	}
	for _, v := range cells {
		u := v.(map[string]any)
		alias := u["key_alias"].(string)
		u["address"] = byalias[alias]
		u["runtime_keccak"] = rt[alias].runtime
		u["deployment_nonce"] = rt[alias].nonce
	}
	p["governor"] = gov
	p["registry"] = reg
	p["deployer"] = actors["deployer"]
	p["cells"] = cells
	p["fixed_read_block_source"] = "fixture-live.json: block after all 54 real CREATE transactions and before all warm-up/samples"
	p["signer_strategy"] = "one fresh authorized enterprise per transaction cell+round; corresponding READ uses exactly that B0 signer and matcher, pinned block; all begin with same 10^24 wei and zero nonce"
	p["deployment_strategy"] = "54 independent formal-network CREATE receipts, no business matcher pre-seeded in genesis"
	p["registry_runtime_keccak"] = crypto.Keccak256Hash(s.GetCode(reg))
	p["governor_runtime_keccak"] = crypto.Keccak256Hash(s.GetCode(gov))
	save("fixtures-public.json", p)
	save("alloc-public.json", map[string]any{"chainId": chainID, "alloc": targetAlloc})
	ck(gz.Close())
	ck(file.Close())
	save("阶段02_合法前态.json", map[string]any{"status": "passed", "activation_history": 200, "logical_approved_transitions": 1000, "public_alloc_accounts": len(targetAlloc), "governance_contracts_in_genesis": 2, "working_accounts_and_signers": 54, "separate_online_deployer": actors["deployer"], "local_successful_signed_messages_including_constructor_mirror": opN, "online_deployments_expected": len(byalias), "overlapping_key_domains": 0})
	fmt.Println("FROZEN", len(targetAlloc), "public alloc accounts; 54 predicted real deployments;", len(cells), "units including pilot")
}

var modes = map[string]func(){"prepare": prepare}

func main() { ok(len(os.Args) == 2 && modes[os.Args[1]] != nil, "mode required"); modes[os.Args[1]]() }
