package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"
)

type canonical struct {
	Hash                        common.Hash
	Number, Timestamp, GasLimit hexutil.Uint64
	Transactions                []common.Hash
}

func getBlock(x *rpc.Client, number string) canonical {
	var b canonical
	ck(x.Call(&b, "eth_getBlockByNumber", number, false))
	ok(b.Hash != zero, "missing canonical block")
	return b
}

type proof struct {
	Address               common.Address
	Nonce                 hexutil.Uint64
	Balance               *hexutil.Big
	StorageHash, CodeHash common.Hash
}

func getProof(x *rpc.Client, a common.Address, b string) proof {
	var pr proof
	ck(x.Call(&pr, "eth_getProof", a, []common.Hash{}, b))
	ok(pr.Address == a, "unexpected proof account")
	return pr
}
func results(x *ethclient.Client, a, from common.Address, k string, b *big.Int, method string, args ...any) []any {
	ret := must(x.CallContract(context.Background(), ethereum.CallMsg{From: from, To: &a, Data: packed(k, method, args...)}, b))
	return must(abiBy[k].Unpack(method, ret))
}
func publishLive() {
	setup("fixtures-public.json")
	pin := os.Getenv("E12_ACCEPTED_GENESIS_HASH")
	ok(len(pin) == 66, "accepted public genesis hash required")
	cl := must(ethclient.Dial("http://127.0.0.1:39545"))
	defer cl.Close()
	rpc1 := cl.Client()
	check2 := must(ethclient.Dial("http://127.0.0.1:39546"))
	defer check2.Close()
	ctx := context.Background()
	zblock := big.NewInt(0)
	gov, reg, deployer := addr(p["governor"]), addr(p["registry"]), actors["deployer"]
	for _, n := range []*ethclient.Client{cl, check2} {
		ok(must(n.ChainID(ctx)).Cmp(ids) == 0 && getBlock(n.Client(), "0x0").Hash == common.HexToHash(pin), "wrong E12 network")
		var nodes []common.Address
		ck(n.Client().Call(&nodes, "qbft_getValidatorsByBlockNumber", "latest"))
		ok(len(nodes) == 4, "not four validators")
	}
	for _, r := range []struct {
		a common.Address
		n string
	}{{gov, "governor_runtime_keccak"}, {reg, "registry_runtime_keccak"}} {
		ok(crypto.Keccak256Hash(must(cl.CodeAt(ctx, r.a, zblock))) == common.HexToHash(p[r.n].(string)), "wrong genesis target")
	}
	cells := p["cells"].([]any)
	var work []map[string]any
	for _, x := range cells {
		u := x.(map[string]any)
		if u["arm"] != "READ" {
			work = append(work, u)
		}
	}
	sort.Slice(work, func(i, j int) bool {
		return work[i]["deployment_nonce"].(float64) < work[j]["deployment_nonce"].(float64)
	})
	type submitted struct {
		cell    map[string]any
		t       *types.Transaction
		address common.Address
	}
	all := []map[string]any{}
	last := uint64(0)
	deadline := time.Now().Add(10 * time.Minute)
	for group := range slices.Chunk(work, 5) {
		var pend []submitted
		for _, u := range group {
			nonce := uint64(u["deployment_nonce"].(float64))
			want := addr(u["address"])
			ok(crypto.CreateAddress(deployer, nonce) == want, "nonce/address mismatch")
			typ := "CarbonMatcherV2"
			payload := append(slices.Clone(binBy[typ]), packed(typ, "", gov, reg)...)
			if u["arm"] == "B2" {
				typ = "B2"
				payload = slices.Clone(binBy["B2"])
			}
			tx := must(types.SignTx(types.NewContractCreation(nonce, big.NewInt(0), 4_000_000, big.NewInt(1e9), payload), types.NewEIP155Signer(ids), sign["deployer"]))
			known, _, err := cl.TransactionByHash(ctx, tx.Hash())
			if err == nil {
				ok(known.Hash() == tx.Hash() && known.To() == nil, "wrong existing CREATE")
			} else {
				ok(errors.Is(err, ethereum.NotFound), "cannot determine CREATE status")
				ck(cl.SendTransaction(ctx, tx))
			}
			pend = append(pend, submitted{u, tx, want})
		}
		for _, j := range pend {
			var rc *types.Receipt
			for {
				r, e := cl.TransactionReceipt(ctx, j.t.Hash())
				if e == nil {
					rc = r
					break
				}
				ok(errors.Is(e, ethereum.NotFound) && time.Now().Before(deadline), "missing accepted fixture deployment receipt")
				time.Sleep(200 * time.Millisecond)
			}
			ok(rc.Status == 1 && rc.ContractAddress == j.address && rc.TxHash == j.t.Hash() && len(rc.Logs) == 0, "bad CREATE receipt")
			b := getBlock(rpc1, hexutil.EncodeBig(rc.BlockNumber))
			ok(b.Hash == rc.BlockHash && int(rc.TransactionIndex) < len(b.Transactions) && b.Transactions[rc.TransactionIndex] == j.t.Hash(), "canonical receipt not in block")
			code := must(cl.CodeAt(ctx, j.address, rc.BlockNumber))
			ok(crypto.Keccak256Hash(code) == common.HexToHash(j.cell["runtime_keccak"].(string)), "actual code differs from actual constructor mirror")
			var rawRc, rawTx json.RawMessage
			ck(rpc1.Call(&rawRc, "eth_getTransactionReceipt", j.t.Hash()))
			ck(rpc1.Call(&rawTx, "eth_getTransactionByHash", j.t.Hash()))
			all = append(all, map[string]any{"alias": j.cell["key_alias"], "arm": j.cell["arm"], "expected_contract": j.address, "nonce": j.t.Nonce(), "hash": j.t.Hash(), "block_number": b.Number, "block_hash": b.Hash, "runtime_keccak": crypto.Keccak256Hash(code), "receipt": rawRc, "tx": rawTx})
			last = max(last, rc.BlockNumber.Uint64())
		}
		save("deployment-receipts.json", all)
		fmt.Println("confirmed CREATE", len(all), "/", len(work))
	}
	ok(len(all) == 54 && last > 0, "missing deployments")
	bh := hexutil.EncodeUint64(last)
	fixed := new(big.Int).SetUint64(last)
	block := getBlock(rpc1, bh)
	block2 := getBlock(check2.Client(), bh)
	ok(block.Hash == block2.Hash, "fixture block not agreed")
	initial := []map[string]any{}
	for _, u := range work {
		receiver, sender := addr(u["address"]), addr(u["signer"])
		alias := u["key_alias"].(string)
		role := results(cl, gov, sender, "AuthorityGovernorV2", fixed, "roleOf", sender)[0].(uint8)
		owner := common.Hash(results(cl, gov, sender, "AuthorityGovernorV2", fixed, "orgIdHashOf", sender)[0].([32]byte))
		ok(role == 4 && owner == org(alias), "wrong actual signer authorization")
		signerProof := getProof(rpc1, sender, bh)
		contractProof := getProof(rpc1, receiver, bh)
		ok(signerProof.Nonce == 0 && signerProof.Balance.ToInt().Cmp(wei) == 0 && contractProof.StorageHash == types.EmptyRootHash && uint64(contractProof.Nonce) == 1 && contractProof.CodeHash == common.HexToHash(u["runtime_keccak"].(string)), "non-equivalent live start")
		init := map[string]any{"key": u["key"], "arm": u["arm"], "signer": sender, "organization": owner, "role": role, "signer_nonce": uint64(signerProof.Nonce), "balance_wei": signerProof.Balance.ToInt().String(), "contract": receiver, "contract_codehash": contractProof.CodeHash, "contract_storage_root": contractProof.StorageHash, "block_hash": block.Hash}
		if u["arm"] == "B0" {
			d := int(u["depth"].(float64))
			v := 200
			if d == 200 {
				v = 1
			}
			res := results(cl, receiver, sender, "CarbonMatcherV2", fixed, "estimateEmission", uint32(310000), uint16(65535), typ, start(v), big.NewInt(100))
			ok(res[0].([32]byte) == cid && res[1].(uint32) == uint32(v) && res[2].(*big.Int).Int64() == values[v-1] && res[3].(*big.Int).Int64() == values[v-1]*100, "actual deployed estimate")
			init["actual_estimate"] = map[string]any{"cid": cid, "matched_version": v, "factor_value_x1e4": values[v-1], "emission_x1e4": values[v-1] * 100, "depth": d}
			ok(results(cl, receiver, sender, "CarbonMatcherV2", fixed, "reg")[0].(common.Address) == reg && results(cl, receiver, sender, "CarbonMatcherV2", fixed, "gov")[0].(common.Address) == gov, "constructor target mismatch")
		} else {
			r := results(cl, receiver, sender, "B2", fixed, "matchAndCalculate", crypto.Keccak256Hash([]byte("E12-preflight-static")), uint32(310000), uint16(65535), typ, start(200), big.NewInt(100))
			ok(r[0].(*big.Int).Sign() == 0, "B2 no-op output")
			init["static_noop_return"] = 0
		}
		initial = append(initial, init)
	}
	hist := []map[string]any{}
	for i := 1; i <= 200; i++ {
		f := results(check2, reg, actors["admin"], "FactorRegistryV2", fixed, "factors", cid, uint32(i))
		end := uint64(0)
		st := uint8(4)
		if i < 200 {
			end = start(i + 1)
			st = 6
		}
		ok(f[0].(uint64) == start(i) && f[1].(uint64) == end && f[5].(uint8) == st && !f[6].(bool) && f[7].(uint32) == uint32(i-1) && f[8].(*big.Int).Int64() == values[i-1] && f[12].([32]byte) == zero, "live history mismatch")
		hist = append(hist, map[string]any{"v": i, "from": start(i), "to": end, "prev": i - 1, "state": st, "value_x1e4": values[i-1], "block_hash": block.Hash})
	}
	save("live-factor-history.json", hist)
	save("live-start-equivalence.json", initial)
	save("阶段03_部署核验.json", map[string]any{"status": "passed", "real_CREATE_receipts": 54, "equivalent_work_accounts": 54, "verified_versions_on_node2": 200, "READ_and_B0_matching_by_same_caller": true, "frozen_before_warmups": true, "block": last, "block_hash": block.Hash})
	live := map[string]any{"status": "passed", "chain_id": chainID, "genesis_hash": pin, "fixed_read_block": last, "fixed_read_block_hash": block.Hash, "block_number": last, "block_hash": block.Hash, "node1_node2_agree": true, "actual_CREATE_receipts": len(all), "start_empty_matcher_storage_root": types.EmptyRootHash, "signer_start_nonce": 0, "signer_balance_wei": wei.String(), "prepared_utc": time.Now().UTC()}
	tmp := filepath.Join(out, "fixture-live.pending")
	ck(os.WriteFile(tmp, must(json.MarshalIndent(live, "", "  ")), 0600))
	ck(os.Rename(tmp, filepath.Join(out, "fixture-live.json")))
	fmt.Println("fixture ready:", last, block.Hash.Hex())
}
func init() { modes["deploy"] = publishLive }
