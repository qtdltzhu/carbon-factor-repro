package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"encoding/csv"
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
	"io"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"slices"

	"strings"
	"time"
)

type task struct {
	Group, Impl, Profile, Path, Actor, Name, Method, Key string
	R, L, V, D, J                                        int
	T                                                    uint64
	ID                                                   common.Hash
	Args                                                 []any
}
type job struct {
	task
	Tx       *types.Transaction
	Rc       *types.Receipt
	ArgsData []byte
}
type query struct {
	Trace, ID, Step, State_ID, Slot_Key, CID, Caller string
	T                                                uint64
	R1s_v                                            uint32
	R1s_value                                        uint64
	Oracle_v                                         uint32
	Oracle_value                                     uint64
}
type chain struct {
	ctx              context.Context
	client           *ethclient.Client
	rpc              *rpc.Client
	keys             map[string]*ecdsa.PrivateKey
	nonces           map[string]uint64
	ledger           *csv.Writer
	evidence, checks *json.Encoder
	counts           map[string]int
	prior            map[string]common.Hash
	intent           *json.Encoder
}

func readAt(c *chain, name, fn string, sender common.Address, block *big.Int, args ...any) []any {
	in := target(name)
	b := abiData(in.Type, fn, args...)
	ret := must(c.client.CallContract(c.ctx, ethereum.CallMsg{From: sender, To: &in.Address, Data: b}, block))
	return must(abis[in.Type].Unpack(fn, ret))
}
func send(c *chain, q task) *job {
	x := target(q.Name)
	data := abiData(x.Type, q.Method, q.Args...)
	addr := plan.Actors[q.Actor]
	intentKey := q.Actor + "|" + q.Name + "|" + hexutil.Encode(data)
	if hash, ok := c.prior[intentKey]; ok {
		known, _, err := c.client.TransactionByHash(c.ctx, hash)
		if err == nil {
			from := must(types.Sender(types.LatestSignerForChainID(big.NewInt(chainID)), known))
			affirm(known.Hash() == hash && from == addr && known.To() != nil && *known.To() == x.Address && bytes.Equal(known.Data(), data), "reused transaction identity mismatch")
			return &job{task: q, Tx: known, ArgsData: data}
		}
		affirm(errors.Is(err, ethereum.NotFound), "cannot establish signed-hash absence")
	}
	n, ok := c.nonces[q.Actor]
	if !ok {
		n = must(c.client.PendingNonceAt(c.ctx, addr))
	}
	gas := uint64(2800000)
	if q.Method == "matchAndCalculate" {
		gas = 600000
	}
	tx := types.NewTransaction(n, x.Address, big.NewInt(0), gas, big.NewInt(1e9), data)
	tx = must(types.SignTx(tx, types.LatestSignerForChainID(big.NewInt(chainID)), c.keys[q.Actor]))
	if original, recorded := c.prior[intentKey]; recorded {
		affirm(tx.Hash() == original, "retry must be the exact never-accepted signed transaction")
	}
	check(c.intent.Encode(map[string]any{"key": intentKey, "hash": tx.Hash(), "nonce": n}))
	if err := c.client.SendTransaction(c.ctx, tx); err != nil {
		panic(fmt.Sprintf("send %s %s nonce=%d: %v", q.Name, q.Method, n, err))
	}
	c.nonces[q.Actor] = n + 1
	return &job{task: q, Tx: tx, ArgsData: data}
}
func execute(c *chain, tasks []task) []*job {
	if len(tasks) > 5 {
		var done []*job
		for b := range slices.Chunk(tasks, 5) {
			done = append(done, execute(c, b)...)
		}
		return done
	}
	var pending []*job
	for _, t := range tasks {
		pending = append(pending, send(c, t))
	}
	deadline := time.Now().Add(4 * time.Minute)
	for _, j := range pending {
		for {
			rc, e := c.client.TransactionReceipt(c.ctx, j.Tx.Hash())
			if e == nil {
				j.Rc = rc
				record(c, j)
				affirm(rc.Status == 1, "failed "+j.Key+" "+j.Method)
				break
			}
			if !errors.Is(e, ethereum.NotFound) {
				panic(e)
			}
			if time.Now().After(deadline) {
				panic("receipt observation timeout " + j.Tx.Hash().Hex())
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
	c.ledger.Flush()
	check(c.ledger.Error())
	return pending
}
func record(c *chain, j *job) {
	tx, rc := j.Tx, j.Rc
	h := must(c.client.HeaderByNumber(c.ctx, rc.BlockNumber))
	affirm(rc.TxHash == tx.Hash(), "receipt transaction hash")
	var rawTx, rawRc json.RawMessage
	var canonical struct {
		Hash              common.Hash
		Number, Timestamp hexutil.Uint64
		Transactions      []common.Hash
	}
	rr := []rpc.BatchElem{{Method: "eth_getTransactionByHash", Args: []any{tx.Hash()}, Result: &rawTx}, {Method: "eth_getTransactionReceipt", Args: []any{tx.Hash()}, Result: &rawRc}, {Method: "eth_getBlockByNumber", Args: []any{hexutil.EncodeBig(rc.BlockNumber), false}, Result: &canonical}}
	check(c.rpc.BatchCallContext(c.ctx, rr))
	for _, r := range rr {
		check(r.Error)
	}
	affirm(canonical.Hash == rc.BlockHash && uint64(canonical.Number) == h.Number.Uint64() && uint64(canonical.Timestamp) == h.Time && int(rc.TransactionIndex) < len(canonical.Transactions) && canonical.Transactions[rc.TransactionIndex] == tx.Hash(), "QBFT canonical block/hash/index")
	check(c.evidence.Encode(map[string]any{"tx": rawTx, "receipt": rawRc, "header_number": h.Number, "header_hash": canonical.Hash, "header_time": h.Time, "key": j.Key, "group": j.Group, "method": j.Method}))
	z := bytes.Count(j.ArgsData, []byte{0})
	vals := []any{j.Group, j.Impl, j.R, j.L, j.Profile, j.Path, j.V, j.D, j.J, j.Method, j.ID.Hex(), j.T, tx.To().Hex(), tx.Hash().Hex(), rc.BlockNumber.Uint64(), rc.TransactionIndex, rc.Status, rc.GasUsed, len(j.ArgsData), z, len(j.ArgsData) - z, j.Key, plan.Actors[j.Actor].Hex(), tx.Nonce()}
	line := make([]string, len(vals))
	for i, x := range vals {
		line[i] = fmt.Sprint(x)
	}
	check(c.ledger.Write(line))
	c.counts[j.Group+"/"+j.Impl+"/"+j.Method]++
	if rc.Status == 0 {
		return
	}
}
func governance(c *chain) {
	for pass := 0; pass <= 10; pass++ {
		first := pass == 0
		v := 190 + pass
		at := cutoff + uint64(max(pass-1, 0))*257
		if first {
			v = 1
		}
		for stage := 0; stage <= 5; stage++ {
			if stage == 5 && first {
				continue
			}
			var qs []task
			for r := 1; r <= 5; r++ {
				a, n := "G1S", e10("G1S", r, first)
				actor, fn := "", ""
				var arg []any
				switch stage {
				case 0:
					actor, fn, arg = "P", "propose", []any{region, industry, typ, val(v), uint64(55), method, at, zero}
				case 1:
					actor, fn, arg = "Q", "verify", []any{cid, uint32(v)}
				case 2, 3, 4:
					actor, fn, arg = fmt.Sprintf("R%d", stage-2), "vote", []any{cid, uint32(v), true}
				case 5:
					actor, fn, arg = "R2", "finishClose", []any{cid, uint32(v - 1), uint32(v), at}
				}
				label := map[int]string{0: "proposal", 1: "verify", 2: "first_vote", 3: "second_vote", 4: "threshold_vote", 5: "close"}[stage]
				qs = append(qs, task{Group: "E10", Impl: a, Profile: "P1", Path: label, Actor: actor, Name: n, Method: fn, R: r, L: map[bool]int{true: 1, false: 200}[first], V: v, T: at, Key: fmt.Sprintf("%s/r%d/v%d", a, r, v), Args: arg})
			}
			completed := execute(c, qs)
			for _, j := range completed {
				blk := j.Rc.BlockNumber
				if stage == 4 && !first {
					x := readAt(c, j.Name, "deferred", plan.Actors["U"], blk, cid)
					affirm(x[0].(uint32) == uint32(v-1) && x[1].(uint32) == uint32(v) && x[2].(uint64) == at, "on-chain pending close")
					tuple := readAt(c, j.Name, "findMatch", plan.Actors["U"], blk, cid, coord(1), plan.Actors["U"])
					affirm(tuple[0].(uint32) == 0 && tuple[1].(*big.Int).Sign() == 0, "handoff did not fail closed")
					check(c.checks.Encode(map[string]any{"key": j.Key, "event": "threshold/fail-closed", "tx": j.Tx.Hash(), "prior": v - 1, "next": v, "cut": at, "read_version": 0}))
				}
				if stage == 5 || stage == 4 && first {
					x := readAt(c, j.Name, "factors", plan.Actors["U"], blk, cid, uint32(v))
					affirm(x[0].(uint64) == at && x[1].(uint64) == 0 && x[5].(uint8) == 4 && x[8].(*big.Int).Cmp(val(v)) == 0, "successor output")
					if !first {
						prior := readAt(c, j.Name, "factors", plan.Actors["U"], blk, cid, uint32(v-1))
						affirm(prior[1].(uint64) == at && prior[5].(uint8) == 6 && prior[6].(bool) == false, "bound predecessor output")
						readAt(c, j.Name, "finishClose", plan.Actors["R2"], blk, cid, uint32(v-1), uint32(v), at) // idempotent call, no second gas charge
					}
					check(c.checks.Encode(map[string]any{"key": j.Key, "event": "closed and published", "tx": j.Tx.Hash(), "successor": v, "cut": at, "state": 4, "value": plan.Values[v], "idempotent_readback": !first}))
				}

			}
		}
		fmt.Println("completed E10 first/terminal version", v)
	}
}
func live() {
	// Operator sets only the independently accepted public genesis block hash, never a secret.
	pin := os.Getenv("BATCH3_ACCEPTED_GENESIS")
	affirm(len(pin) == 66 && common.HexToHash(pin) != zero, "missing acceptance pin")
	check(json.Unmarshal(must(os.ReadFile(filepath.Join(ev, "instances-public.json"))), &deployed))
	ctx := context.Background()
	cl := must(ethclient.Dial("http://127.0.0.1:38545"))
	defer cl.Close()
	rpccl := cl.Client()
	affirm(must(cl.ChainID(ctx)).Int64() == chainID, "wrong chain")
	header := must(cl.HeaderByNumber(ctx, big.NewInt(0)))
	affirm(header.Hash() == common.HexToHash(pin) && header.GasLimit == 30000000, "unaccepted genesis/limits")
	var validators []common.Address
	check(rpccl.CallContext(ctx, &validators, "qbft_getValidatorsByBlockNumber", "latest"))
	affirm(len(validators) == 4, "four validators required")
	var version string
	check(rpccl.CallContext(ctx, &version, "web3_clientVersion"))
	affirm(strings.Contains(strings.ToLower(version), "besu"), "Besu required")
	c := &chain{ctx: ctx, client: cl, rpc: rpccl, keys: map[string]*ecdsa.PrivateKey{}, nonces: map[string]uint64{}, counts: map[string]int{}}
	var allocation struct {
		Alloc map[string]struct {
			Code    string
			Storage map[string]string
		}
	}
	check(json.Unmarshal(must(os.ReadFile(filepath.Join(ev, "contracts-public-alloc.json"))), &allocation))
	for _, n := range slices.Sorted(maps.Keys(deployed)) {
		i := target(n)
		a := allocation.Alloc[strings.ToLower(i.Address.Hex())]
		real := must(cl.CodeAt(ctx, i.Address, big.NewInt(0)))
		affirm(bytes.Equal(real, common.FromHex(a.Code)), "prestate runtime code "+n)
	}
	var priv map[string]string
	check(json.Unmarshal(must(os.ReadFile(filepath.Join(os.Getenv("TEMP"), "codex-local-experiments", "batch3v12-baselines-20261115", "new-signers.json"))), &priv))
	for a, v := range priv {
		k := must(crypto.HexToECDSA(v))
		affirm(crypto.PubkeyToAddress(k.PublicKey) == plan.Actors[a], "fresh signer identity")
		c.keys[a] = k
	}
	makeFile := func(s string) *os.File {
		return must(os.OpenFile(filepath.Join(ev, s), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600))
	}
	jf := makeFile("transactions.csv")
	defer jf.Close()
	c.ledger = csv.NewWriter(jf)
	check(c.ledger.Write(strings.Split("group,impl,round,L,profile,path,version,d_business,j,method,request_id,activity_ts,contract,tx_hash,block_number,tx_index,receipt_status,gas_used,calldata_bytes,calldata_zero,calldata_nonzero,logical_key,sender,nonce", ",")))
	c.ledger.Flush()
	rf := makeFile("receipts.jsonl.gz")
	defer rf.Close()
	w := gzip.NewWriter(rf)
	defer w.Close()
	c.evidence = json.NewEncoder(w)
	sf := makeFile("contract-checks.jsonl.gz")
	defer sf.Close()
	sw := gzip.NewWriter(sf)
	defer sw.Close()
	c.checks = json.NewEncoder(sw)
	c.prior = map[string]common.Hash{}
	if b, e := os.ReadFile(filepath.Join(ev, "recovery-prefix.json")); e == nil {
		var old []struct {
			Instance, Actor string
			Tx              struct {
				Input string
				Hash  common.Hash
			}
		}
		check(json.Unmarshal(b, &old))
		for _, r := range old {
			c.prior[r.Actor+"|"+r.Instance+"|"+r.Tx.Input] = r.Tx.Hash
		}
	} else if !os.IsNotExist(e) {
		panic(e)
	}
	intentFile := filepath.Join(ev, "signed-public-intents.jsonl")
	if f, e := os.Open(intentFile); e == nil {
		dec := json.NewDecoder(f)
		for {
			var r struct {
				Key  string
				Hash common.Hash
			}
			e := dec.Decode(&r)
			if e == io.EOF {
				break
			}
			check(e)
			c.prior[r.Key] = r.Hash
		}
		check(f.Close())
	} else if !os.IsNotExist(e) {
		panic(e)
	}
	inf := must(os.OpenFile(intentFile, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600))
	defer inf.Close()
	c.intent = json.NewEncoder(inf)
	governance(c)
	c.ledger.Flush()
	check(c.ledger.Error())
	check(w.Flush())
	check(sw.Flush())
	save("阶段03_正式执行.json", map[string]any{"status": "complete", "node": version, "chainID": chainID, "genesis": pin, "validators": validators, "counts": c.counts})
}
func init() { modes["live"] = live }
