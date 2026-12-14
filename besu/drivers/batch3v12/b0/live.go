package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rpc"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"
)

type netRun struct {
	knownTx                        map[string]common.Hash
	logged                         map[string]bool
	rpc                            *rpc.Client
	ctx                            context.Context
	gen                            string
	pub                            public
	nonce                          map[common.Address]uint64
	blocks                         map[string]json.RawMessage
	ledger                         *os.File
	txlog                          *csv.Writer
	txfile                         *os.File
	side                           string
	np, good, negative, unexpected int
	cap                            uint64
	protocol                       struct {
		From uint64 `json:"E10_s191"`
	}
}
type request struct {
	Stage                         string
	F                             fixture
	Depth                         int
	Path                          string
	Sample, Ver                   int
	Method, Role                  string
	To                            common.Address
	Data                          []byte
	Gas, Time                     uint64
	ID                            common.Hash
	Want, Miss, Skipped, Rejected int
	Failure                       string
	ExpectedState, Vote           int
	CloseFrom                     uint64
}
type observed struct {
	Req           request
	H             common.Hash
	sendTS        time.Time
	receipt       types.Receipt
	tx, rr, block json.RawMessage
	extra         map[string]any
	ok            bool
	errorText     string
}

func (n *netRun) raw(method string, args ...any) (json.RawMessage, error) {
	var x json.RawMessage
	ctx, c := context.WithTimeout(n.ctx, 45*time.Second)
	defer c()
	e := n.rpc.CallContext(ctx, &x, method, args...)
	return x, e
}
func (n *netRun) read(method string, args ...any) json.RawMessage {
	r, e := n.raw(method, args...)
	must(e)
	return r
}
func (n *netRun) etha(a common.Address, from common.Address, data []byte, block string) ([]byte, error) {
	r, e := n.raw("eth_call", map[string]any{"from": from, "to": a, "data": hexutil.Encode(data), "gas": hexutil.EncodeUint64(blockCap)}, block)
	if e != nil {
		return nil, e
	}
	var s string
	must(json.Unmarshal(r, &s))
	return hexutil.Decode(s)
}
func (n *netRun) call(a common.Address, pkg, method string, block string, args ...any) ([]any, string) {
	b, e := n.etha(a, addrs["enterprise"], callData(pkg, method, args...), block)
	must(e)
	a1 := arts[pkg]
	v, e := a1.Unpack(method, b)
	must(e)
	return v, hexutil.Encode(b)
}
func tick(f string) { fmt.Println(time.Now().UTC().Format(time.RFC3339), f) }
func (n *netRun) send(q request) *observed {
	a := addrs[q.Role]
	key := a.Hex() + q.To.Hex() + hexutil.Encode(q.Data)
	if hh, ok := n.knownTx[key]; ok {
		return &observed{Req: q, H: hh, extra: map[string]any{"adopted_canonical_early_transaction": true, "submit_wall_time": "not captured for these recovered originals"}}
	}
	nn, ok := n.nonce[a]
	if !ok {
		r := n.read("eth_getTransactionCount", a, "pending")
		var h hexutil.Uint64
		must(json.Unmarshal(r, &h))
		nn = uint64(h)
	}
	gas := q.Gas
	if gas == 0 {
		gas = 2_000_000
	}
	txn := types.NewTx(&types.LegacyTx{Nonce: nn, To: &q.To, Gas: gas, GasPrice: big.NewInt(1_000_000_000), Value: big.NewInt(0), Data: q.Data})
	signed, e := types.SignTx(txn, types.NewEIP155Signer(big.NewInt(chainID)), keys[q.Role])
	must(e)
	b, e := signed.MarshalBinary()
	must(e)
	at := time.Now().UTC()
	r, e := n.raw("eth_sendRawTransaction", hexutil.Encode(b))
	must(e)
	var h common.Hash
	must(json.Unmarshal(r, &h))
	chk(h == signed.Hash(), "submitted hash mismatch")
	n.nonce[a] = nn + 1
	return &observed{Req: q, H: h, sendTS: at, extra: map[string]any{}}
}
func (n *netRun) receipt(o *observed) {
	t := time.Now().Add(120 * time.Second)
	for {
		r := n.read("eth_getTransactionReceipt", o.H)
		if len(r) > 0 && !bytes.Equal(r, []byte("null")) {
			o.rr = r
			must(json.Unmarshal(r, &o.receipt))
			break
		}
		if time.Now().After(t) {
			panic("timeout " + o.H.Hex())
		}
		time.Sleep(200 * time.Millisecond)
	}
	o.tx = n.read("eth_getTransactionByHash", o.H)
	k := o.receipt.BlockHash.Hex()
	if _, ok := n.blocks[k]; !ok {
		n.blocks[k] = n.read("eth_getBlockByHash", o.receipt.BlockHash, false)
	}
	o.block = n.blocks[k]
	var b struct {
		Hash      common.Hash
		Timestamp hexutil.Uint64
		GasLimit  hexutil.Uint64
		Number    hexutil.Uint64
	}
	must(json.Unmarshal(o.block, &b))
	chk(b.Hash == o.receipt.BlockHash && uint64(b.GasLimit) == blockCap, "noncanonical block or cap")
	o.extra["block_timestamp"] = b.Timestamp
	o.extra["block_number"] = uint64(b.Number)
	o.extra["code_at"] = "actual transaction receiver on approved network"
	o.extra["gas_price_wei"] = 1_000_000_000
}
func (n *netRun) inspect(o *observed) {
	q := o.Req
	s := hexutil.EncodeBig(o.receipt.BlockNumber)
	r := o.receipt
	if q.Failure == "" {
		chk(r.Status == 1, "unexpected reverted receipt "+o.H.Hex())
	} else {
		chk(r.Status == 0, "negative expected reverted but succeeded "+o.H.Hex())
	}
	nreg := arts["FactorRegistryV2"]
	mabi := arts["CarbonMatcherV2"]
	names := []string{}
	for _, l := range r.Logs {
		if len(l.Topics) == 0 {
			continue
		}
		a := nreg
		if l.Address == q.F.Matcher {
			a = mabi
		}
		ev, e := a.EventByID(l.Topics[0])
		if e == nil {
			names = append(names, ev.Name)
		}
	}
	o.extra["event_names"] = names
	if q.Stage == "E11" || q.Stage == "E11-refusal" || q.Stage == "capacity-match" {
		count := n.pub.Counter
		if q.Stage != "capacity-match" {
			xx, h := n.call(count, "B0CountView", "counted", s, q.F.Registry, cid, q.Time, addrs["enterprise"])
			o.extra["native_counter_call_output"] = h
			visits := xx[0].(*big.Int).Int64()
			skip := xx[1].(*big.Int).Int64()
			reject := xx[2].(*big.Int).Int64()
			v := xx[3].(uint32)
			val := xx[4].(*big.Int)
			o.extra["visits"] = visits
			o.extra["not_covered"] = skip
			o.extra["rejected_covered"] = reject
			o.extra["counter_selected_version"] = v
			chk(visits == int64(q.Depth) && skip == int64(q.Skipped) && reject == int64(q.Rejected) && int(v) == q.Want, "counter disagrees with declared branch/d/version "+o.H.Hex())
			if q.Want > 0 {
				chk(val.Cmp(value(q.Want)) == 0, "counter value")
			}
		}
		vals, h := n.call(q.F.Matcher, "CarbonMatcherV2", "getCalculationRecord", s, addrs["enterprise"], q.ID)
		o.extra["native_record_call_output"] = h
		vr := reflect.ValueOf(vals[0])
		exists := vr.FieldByName("Exists").Bool()
		o.extra["record_exists"] = exists
		if q.Failure != "" {
			chk(!exists, "failed calculation left record")
		} else {
			chk(exists, "missing record")
			v := vr.FieldByName("FactorVersion").Uint()
			em := vr.FieldByName("EmissionX1e4").Interface().(*big.Int)
			dt := vr.FieldByName("ActivityData").Interface().(*big.Int)
			rHash := common.Hash(vr.FieldByName("RequestHash").Interface().([32]byte))
			arg := mabi.Methods["requestHashOf"].Inputs
			b, e := arg.Pack(uint32(310000), uint16(65535), factor, q.Time, big.NewInt(100))
			must(e)
			expectedHash := crypto.Keccak256Hash(b)
			wchk := new(big.Int).Mul(value(q.Want), big.NewInt(100))
			chk(v == uint64(q.Want) && em.Cmp(wchk) == 0 && dt.Int64() == 100 && rHash == expectedHash && common.Hash(vr.FieldByName("Cid").Interface().([32]byte)) == cid && vr.FieldByName("EnterpriseAddress").Interface().(common.Address) == addrs["enterprise"], "on-chain accounting record does not match input "+o.H.Hex())
			o.extra["matched_version"] = v
			o.extra["factor_value_x1e4"] = value(q.Want).String()
			o.extra["emission_x1e4"] = em.String()
			o.extra["request_hash"] = expectedHash
			found := false
			for _, lg := range r.Logs {
				if lg.Address == q.F.Matcher && len(lg.Topics) == 4 && lg.Topics[0] == mabi.Events["EmissionCalculatedV2"].ID {
					v, e := mabi.Events["EmissionCalculatedV2"].Inputs.NonIndexed().Unpack(lg.Data)
					must(e)
					chk(lg.Topics[1] == q.ID && lg.Topics[3] == cid && v[1].(uint32) == uint32(q.Want) && v[4].(*big.Int).Cmp(wchk) == 0, "emission event fields")
					found = true
				}
			}
			chk(found, "EmissionCalculatedV2 missing")
		}
	} else if q.Stage == "E10" || q.Stage == "E10-first" || q.Stage == "capacity-governance" {
		vals, h := n.call(q.F.Registry, "FactorRegistryV2", "factors", s, cid, uint32(q.Ver))
		o.extra["factor_native_getter"] = h
		state := int(vals[5].(uint8))
		o.extra["observed_state"] = state
		if q.ExpectedState != 0 {
			chk(state == q.ExpectedState, "factor state unexpected "+o.H.Hex())
		}
		if q.Failure == "" {
			ev := map[string]string{"propose": "Proposed", "verify": "Verified", "vote1": "Voted", "vote2": "Voted", "vote3": "Approved"}[q.Method]
			need := false
			for _, n := range names {
				if n == ev {
					need = true
				}
			}
			chk(need, "required governance event absent: "+ev)
			if q.Vote > 0 {
				ok := false
				for _, lg := range r.Logs {
					if lg.Topics[0] == nreg.Events["Voted"].ID {
						v, e := nreg.Events["Voted"].Inputs.NonIndexed().Unpack(lg.Data)
						must(e)
						chk(v[2].(uint32) == uint32(q.Vote) && v[4].(uint32) == 3, "Voted tally/threshold")
						ok = true
					}
				}
				chk(ok, "missingvote")
			}
			if q.Method == "vote3" && q.Ver > 1 {
				prev, h := n.call(q.F.Registry, "FactorRegistryV2", "factors", s, cid, uint32(q.Want))
				o.extra["real_prior"] = q.Want
				o.extra["prior_native_getter"] = h
				chk(prev[1].(uint64) == q.CloseFrom && prev[5].(uint8) == 6, "prior not closed")
			}
		}
	}
	if q.Failure != "" {
		if q.Failure == "budget" {
			trace, e := n.raw("trace_transaction", o.H)
			if e == nil {
				o.extra["parity_trace"] = trace
			}
			if e != nil || !strings.Contains(strings.ToLower(string(trace)), "out of gas") {
				b, ex := n.raw("debug_traceTransaction", o.H, map[string]any{"tracer": "callTracer", "timeout": "40s"})
				if ex == nil {
					o.extra["call_trace"] = b
				}
				if ex != nil {
					o.extra["debug_error"] = ex.Error()
				}
				o.extra["trace_OOG_observed"] = (strings.Contains(strings.ToLower(string(trace)), "out of gas") || strings.Contains(strings.ToLower(string(b)), "out of gas"))
			} else {
				o.extra["trace_OOG_observed"] = true
			}
		} else {
			_, e := n.etha(q.To, addrs[q.Role], q.Data, s)
			if e != nil {
				o.extra["failed_native_call_reason"] = e.Error()
			}
		}
	}
}
func (n *netRun) save(o *observed) {
	q := o.Req
	r := o.receipt
	g := uint64(r.GasUsed)
	nz := len(q.Data) - bytes.Count(q.Data, []byte{0})
	zero := len(q.Data) - nz
	d := map[string]any{"stage": q.Stage, "round": q.F.Round, "L": q.F.Length, "actual_depth": q.Depth, "path": q.Path, "sample": q.Sample, "method": q.Method, "version": q.Ver, "expected_match": q.Want, "candidate_not_covered": q.Skipped, "candidate_rejected_covered": q.Rejected, "activity_ts": q.Time, "calculation_id": q.ID, "tx_hash": o.H, "calldata": hexutil.Encode(q.Data), "calldata_nonzero": nz, "calldata_zero": zero, "sender": addrs[q.Role], "receiver": q.To, "sent_utc": o.sendTS, "receipt": o.rr, "transaction": o.tx, "block": o.block, "checks": o.extra, "fixture": q.F.Label, "okay": o.ok, "error": o.errorText}
	b, e := json.Marshal(d)
	must(e)
	_, e = n.ledger.Write(append(b, '\n'))
	must(e)
	must(n.txlog.Write([]string{q.Stage, fmt.Sprint(q.F.Round), fmt.Sprint(q.F.Length), fmt.Sprint(q.Depth), q.Path, fmt.Sprint(q.Sample), q.Method, fmt.Sprint(q.Ver), o.H.Hex(), r.BlockNumber.String(), fmt.Sprint(r.TransactionIndex), fmt.Sprint(g), fmt.Sprint(r.Status), fmt.Sprint(zero), fmt.Sprint(nz), fmt.Sprint(o.ok), r.BlockHash.Hex(), q.F.Label, fmt.Sprint(q.Want), fmt.Sprint(q.Skipped), fmt.Sprint(q.Rejected)}))
	n.txlog.Flush()
	must(n.txlog.Error())
	n.logged[addrs[q.Role].Hex()+q.To.Hex()+hexutil.Encode(q.Data)] = true
	n.np++
	if o.ok {
		n.good++
	} else {
		n.unexpected++
	}
	if r.Status == 0 {
		n.negative++
	}
}
func (n *netRun) wave(q []request) {
	var xs []*observed
	var pending []request
	for _, z := range q {
		if !n.logged[addrs[z.Role].Hex()+z.To.Hex()+hexutil.Encode(z.Data)] {
			pending = append(pending, z)
		}
	}
	if len(pending) == 0 {
		return
	}
	if len(pending) > 5 {
		n.wave(pending[:5])
		n.wave(pending[5:])
		return
	}
	for _, z := range pending {
		xs = append(xs, n.send(z))
	}
	for _, o := range xs {
		n.receipt(o)
		func() {
			defer func() {
				if x := recover(); x != nil {
					o.errorText = fmt.Sprint(x)
				}
			}()
			n.inspect(o)
			o.ok = true
		}()
		n.save(o)
	}
	write(filepath.Join(root, n.side, "progress.json"), map[string]any{"total": n.np, "verified": n.good, "expected_rejects_so_far": n.negative, "unexpected": n.unexpected, "last": xs[len(xs)-1].Req.F.Label + "/" + xs[len(xs)-1].Req.Method})
	for _, o := range xs {
		if !o.ok {
			panic(o.errorText)
		}
	}
}
func openNet(folder string, pub public) *netRun {
	auth := struct {
		RPC, GenesisHash string
		ChainID          int
		Formal           bool
	}{}
	parse(filepath.Join(root, "live-authorized.json"), &auth)
	chk(auth.Formal && auth.ChainID == chainID && strings.HasPrefix(auth.RPC, "http://127.0.0.1:"), "formal network permit missing")
	rpc, e := rpc.DialHTTP(auth.RPC)
	must(e)
	n := &netRun{rpc: rpc, ctx: context.Background(), gen: auth.GenesisHash, pub: pub, nonce: map[common.Address]uint64{}, blocks: map[string]json.RawMessage{}, side: folder}
	r := n.read("eth_getBlockByNumber", "0x0", false)
	var g struct {
		Hash     common.Hash
		GasLimit hexutil.Uint64
	}
	must(json.Unmarshal(r, &g))
	chk(strings.EqualFold(g.Hash.Hex(), auth.GenesisHash) && uint64(g.GasLimit) == blockCap, "wrong genesis or budget")
	var actual hexutil.Uint64
	must(json.Unmarshal(n.read("eth_chainId"), &actual))
	chk(int(actual) == chainID, "wrong chain id")
	var vs []common.Address
	must(json.Unmarshal(n.read("qbft_getValidatorsByBlockNumber", "latest"), &vs))
	chk(len(vs) == 4, "not four validators")
	parse(filepath.Join(root, "protocol.json"), &n.protocol)
	path := filepath.Join(root, folder)
	must(os.MkdirAll(path, 0755))
	n.knownTx = map[string]common.Hash{}
	n.logged = map[string]bool{}
	mode := os.O_CREATE | os.O_EXCL | os.O_WRONLY
	resume := os.Getenv("B0_RESUME_MAIN") == "1" && folder == "live"
	if resume {
		mode = os.O_WRONLY | os.O_APPEND
		n.resumePublished(path)
	}
	n.ledger, e = os.OpenFile(filepath.Join(path, "events.jsonl"), mode, 0600)
	must(e)
	n.txfile, e = os.OpenFile(filepath.Join(path, "transactions.csv"), mode, 0600)
	must(e)
	n.txlog = csv.NewWriter(n.txfile)
	if !resume {
		must(n.txlog.Write(strings.Split("stage,round,L,depth,path,sample,method,version,tx_hash,block_number,transaction_index,gas_used,status,calldata_zero,calldata_nonzero,verified,block_hash,fixture,expected_version,not_covered,rejected_covered", ",")))
	}
	identityFile := "network-identity.json"
	if resume {
		identityFile = "network-resume-" + fmt.Sprint(time.Now().Unix()) + ".json"
	}
	write(filepath.Join(path, identityFile), map[string]any{"genesis": r, "validators": vs, "rpc": auth.RPC, "chainId": actual, "gasPrice": "1000000000", "poll_ms": 200, "native_unmodified_Matcher_and_Registry": true})
	return n
}
func (n *netRun) close() { n.txlog.Flush(); n.txfile.Close(); n.ledger.Close(); n.rpc.Close() }
func buildGov(f fixture, v int, stage, k, role string, from uint64, prior int, capacity bool) request {
	var d []byte
	st := 2
	vote := 0
	switch k {
	case "propose":
		d = propose(v, from)
	case "verify":
		d = lawful("verify", v)
		st = 3
	default:
		d = lawful("vote", v)
		st = 3
		vote = atoi(k[4:])
		if vote == 3 {
			st = 4
		}
	}
	gas := uint64(2_500_000)
	if capacity {
		gas = blockCap
	}
	return request{Stage: stage, F: f, Path: f.Profile, Sample: v, Ver: v, Method: k, Role: role, To: f.Registry, Data: d, Gas: gas, Want: prior, ExpectedState: st, Vote: vote, CloseFrom: from}
}
func live() {
	var p public
	parse(filepath.Join(root, "prestate", "public.json"), &p)
	n := openNet("live", p)
	defer n.close()
	for j := 0; j <= 10 && os.Getenv("B0_RESUME_MAIN") != "1"; j++ {
		v := 190 + j
		stage := "E10"
		model := "E10"
		from := n.protocol.From + 257*uint64(max(0, j-1))
		prior := v - 1
		if j == 0 {
			v = 1
			stage = "E10-first"
			model = "first"
			prior = 0
		}
		for i, k := range []string{"propose", "verify", "vote1", "vote2", "vote3"} {
			var wave []request
			for _, fx := range p.Fixtures {
				if fx.Profile != model {
					continue
				}
				f := fx
				f.Length = 200
				if j == 0 {
					f.Length = 1
				}
				q := buildGov(f, v, stage, k, []string{"expertP", "expertV", "reg1", "reg2", "reg3"}[i], from, prior, false)
				wave = append(wave, q)
			}
			n.wave(wave)
		}
		tick(fmt.Sprintf("E10 %d complete", v))
	}
	for _, f := range p.Fixtures {
		if f.Profile != "P1" && f.Profile != "P3" {
			continue
		}
		names := []string{"P1-shallow", "P1-deep"}
		if f.Profile == "P3" {
			names = []string{"P3-shallow", "P3A-deep", "P3B-deep"}
		}
		for _, path := range names {
			var qs []request
			for j := 1; j <= 10; j++ {
				q := normalQuery(f, path, j)
				qs = append(qs, q)
			}
			n.wave(qs)
		}
		tick("E11 " + f.Label)
	}
	for _, f := range p.Fixtures {
		if f.Profile == "P3" && f.Length == 200 {
			q := makeCase(f, "E11-refusal", "no-coverage", 1, 0, f.Length, f.Length, 0, start(1)-1)
			q.Failure = "no-match"
			n.wave([]request{q})
		}
	}
	// Disable already measured L4/P1 fixtures using the ordinary two-organization governance calls.
	var disable, confirm, refused []request
	for _, f := range p.Fixtures {
		if f.Profile != "P1" || f.Length != 4 {
			continue
		}
		for _, x := range []struct {
			name, role string
			dst        *[]request
		}{{"proposeCIDDisable", "reg1", &disable}, {"confirmCIDDisable", "reg2", &confirm}} {
			var args []byte
			if x.name == "confirmCIDDisable" {
				args = callData("FactorRegistryV2", x.name, cid)
			} else {
				args = callData("FactorRegistryV2", x.name, cid, arr("B0 withheld test"))
			}
			q := request{Stage: "refusal-setup", F: f, Path: "normal-governance", Ver: 0, Method: x.name, Role: x.role, To: f.Registry, Data: args, Gas: 900000}
			*x.dst = append(*x.dst, q)
		}
		q := makeCase(f, "E11-refusal", "disabled", 1, 0, 0, 0, 0, start(1))
		q.Failure = "no-match"
		refused = append(refused, q)
	}
	n.wave(disable)
	n.wave(confirm)
	n.wave(refused)
	write(filepath.Join(root, "live", "stage-status.json"), map[string]any{"status": "pass", "actual_network_transactions": n.np, "all_postconditions": n.good, "negative_receipts": n.negative, "native_gas_from": "receipt.gasUsed", "E10_note": "D=1 calculation measured separately on L200 P1 E11 governed profile; same binary and output, not the actual E10 address. See E11 P1-shallow IDs."})
}
func makeCase(f fixture, stage, path string, j, v, d, skip, rejected int, t uint64) request {
	i := id(f.Round, f.Length, path, j)
	gas := uint64(400_000 + 12000*max(1, d))
	return request{Stage: stage, F: f, Depth: d, Path: path, Sample: j, Ver: v, Method: "matchAndCalculate", Role: "enterprise", To: f.Matcher, Data: calc(i, t), Gas: gas, Time: t, ID: i, Want: v, Skipped: skip, Rejected: rejected}
}
func normalQuery(f fixture, path string, j int) request {
	v, d, sk, rej, t := 1, f.Length, f.Length-1, 0, start(1)
	if strings.HasSuffix(path, "shallow") {
		v, d, sk, t = f.Length, 1, 0, start(f.Length)
	} else if path == "P3B-deep" {
		sk, rej, t = 1, f.Length-2, start(f.Length-1)
	}
	return makeCase(f, "E11", path, j, v, d, sk, rej, t)
}

var _ = bufio.NewReader
var _ = gzip.BestSpeed
var _ = ecdsa.PrivateKey{}
var _ = sha256.Size
var _ = hex.Encode
var _ = errors.Is
var _ = strconv.Itoa
var _ = abi.ConvertType
