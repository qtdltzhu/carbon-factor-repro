package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rpc"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func (rt *runtimeConf) confirm() {
	idpath := filepath.Join(rawRoot, "网络", "identity.json")
	fixpath := filepath.Join(rawRoot, "夹具", "fixture-live.json")
	var net map[string]any
	parse(idpath, &net)
	gen, ok := net["genesis_hash"].(string)
	ck(ok && len(gen) == 66, "missing official network genesis")
	rt.genesis = gen
	var live map[string]any
	parse(fixpath, &live)
	ck(live["status"] == "passed" || live["status"] == "pass", "fixtures not verified by independent deployer")
	switch h := live["fixed_read_block"].(type) {
	case float64:
		rt.height = hexutil.EncodeUint64(uint64(h))
	case string:
		if strings.HasPrefix(h, "0x") {
			rt.height = h
		} else {
			n, e := strconv.ParseUint(h, 10, 64)
			must(e)
			rt.height = hexutil.EncodeUint64(n)
		}
	default:
		panic("fixed read block missing")
	}
	rt.head = fmt.Sprint(live["fixed_read_block_hash"])
	ck(len(rt.head) == 66, "missing canonical read block")
	for _, c := range []*rpc.Client{rt.a, rt.b} {
		ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		var id hexutil.Uint64
		must(c.CallContext(ctx, &id, "eth_chainId"))
		ck(uint64(id) == chain, "wrong chain ID")
		for n, h := range map[string]string{"0x0": gen, rt.height: rt.head} {
			var header struct {
				Hash     common.Hash
				GasLimit hexutil.Uint64
			}
			must(c.CallContext(ctx, &header, "eth_getBlockByNumber", n, false))
			ck(strings.EqualFold(header.Hash.Hex(), h) && uint64(header.GasLimit) == 30_000_000, "wrong public chain/commitment")
		}
		var vs []common.Address
		must(c.CallContext(ctx, &vs, "qbft_getValidatorsByBlockNumber", "latest"))
		ck(len(vs) == 4, "not a four-validator network")
		stop()
	}
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	b, e := ch(ctx, rt.a, rt.mirror, rt.c.Signer, pk("estimateEmission", uint32(310000), uint16(65535), rt.mh, rt.T, big.NewInt(100)), rt.height)
	must(e)
	vs, e := ab.Unpack("estimateEmission", b)
	must(e)
	ck(common.Hash(vs[0].([32]byte)) == rt.art.CID && int(vs[1].(uint32)) == rt.V && vs[2].(*big.Int).Int64() == rt.Value && vs[3].(*big.Int).Int64() == rt.Value*100, "fixed-block origin or native target differs")
	var code hexutil.Bytes
	must(rt.a.CallContext(ctx, &code, "eth_getCode", rt.c.Address, rt.height))
	ck(len(code) > 8, "missing runtime code at fixed block")
	if rt.c.Arm == "B2" {
		x, e := ch(ctx, rt.a, rt.c.Address, rt.c.Signer, pk("matchAndCalculate", idmake(rt.c, "gate", 0), uint32(310000), uint16(65535), rt.mh, rt.T, big.NewInt(100)), rt.height)
		must(e)
		ck(len(x) == 32 && new(big.Int).SetBytes(x).Sign() == 0, "unexpected canonical no-op return")
	}
}
func setup(f string, round int, arm string, c, d int) *runtimeConf {
	ck(runtime.GOARCH == "amd64" && runtime.GOOS == "windows", "amd64 Windows runtime required")
	rt := &runtimeConf{clk: qclock(), mh: crypto.Keccak256Hash([]byte("electricity")), a: client(39545, 128), b: client(39546, 8)}
	parse(filepath.Join(rawRoot, "夹具", "fixtures-public.json"), &rt.art)
	found := false
	for _, s := range rt.art.Cells {
		if s.Phase != f || s.Round != round || s.C != c {
			continue
		}
		if s.Arm == arm && s.D == d {
			rt.c = s
			found = true
		}
		if s.Arm == "B0" && (s.D == d || arm == "B2" && s.D == 1) {
			rt.mirror = s.Address
		}
	}
	ck(found && rt.mirror != (common.Address{}) && rt.c.Signer != (common.Address{}) && rt.c.Org != (common.Hash{}), "unknown frozen arm/cell/signer set")
	var values []int64
 parse(filepath.Join(rawRoot, "夹具", "build", "values.json"), &values)
 rt.T, rt.V, rt.Value = 1744947657, 200, values[199]
	if d == 200 {
		rt.T, rt.V, rt.Value = 1744896514, 1, values[0]
	}
	if arm != "READ" {
		var k map[string]string
		parse(filepath.Join(os.TempDir(), "codex-local-experiments", "batch4v12-fixtures-20261115", "new-signers.json"), &k)
		var e error
		rt.caller, e = crypto.HexToECDSA(strings.TrimPrefix(k[rt.c.Key], "0x"))
		must(e)
		ck(crypto.PubkeyToAddress(rt.caller.PublicKey) == rt.c.Signer, "fresh signer does not match public manifest")
	}
	rt.confirm()
	return rt
}
func main() {
	f := flag.String("phase", "", "only frozen isolated workload")
	r := flag.Int("round", -1, "frozen round")
	a := flag.String("arm", "", "B0, B2 or READ")
	c := flag.Int("c", 0, "10/50/100")
	d := flag.Int("d", 0, "1/200, or 0 for B2")
	gate := flag.Bool("gate", false, "read-only native probe, no transaction")
	flag.Parse()
	ck((*f == "pilot" && *r == 0) || (*f == "formal" && *r >= 1 && *r <= 5), "unregistered phase")
	ck(*c == 10 || *c == 50 || *c == 100, "unregistered client cap")
	ck(*a == "B2" && *d == 0 || (*a == "B0" || *a == "READ") && (*d == 1 || *d == 200), "unregistered arm")
	rt := setup(*f, *r, *a, *c, *d)
	defer rt.a.Close()
	defer rt.b.Close()
	if *gate {
		fmt.Println("read-only identity, canonical block, deployer gate, native ABI/unit, fixture and accounts verified", rt.c)
		return
	}
	out := filepath.Join(dest, *f, fmt.Sprintf("r%02d", *r), fmt.Sprintf("%s-c%03d-d%03d", *a, *c, *d))
	ck(os.MkdirAll(filepath.Dir(out), 0755) == nil, "cannot prepare parent")
	must(os.Mkdir(out, 0755))
	code := map[string]any{"phase": *f, "cell": rt.c, "head": rt.head, "read_block": rt.height, "genesis": rt.genesis, "chain_id": chain, "public_addr": rt.c.Address, "service_companion": rt.mirror, "qpc_counter_origin": rt.clk.base, "counter_hz": rt.clk.hz, "qpc_origin_utc": rt.clk.UTC, "runtime": runtime.Version() + "/" + runtime.GOOS + "/" + runtime.GOARCH, "measurement_rpc": "http://127.0.0.1:39545", "auxiliary_rpc": "http://127.0.0.1:39546", "poll_ms": 200, "request_timeout_seconds": 90, "pid": os.Getpid(), "warmup_drained_before_formal": true, "schema": "*_ns=nanoseconds since this native process QPC origin, with 0 representing not applicable/unobserved. common window from first actual admission, includes ordering for nonce; receipt_ns is first observation, not consensus time. accepted peak counts accepted hashes for which this primary client has not yet observed a receipt."}
	save(filepath.Join(out, "cell.json"), code)
	warm, N := 100, 1000
	if *f == "pilot" {
		warm = 10
		N = max(30, *c)
	}
	if *a != "READ" {
		ck(getCount(rt, "latest") == 0 && getCount(rt, "pending") == 0, "initial signer not unused: do not silently reuse interrupted cell")
	}
	w := rt.phaseRun(out, "warm", warm)
	if w["nonce_drained"] != true || w["nonce_ambiguous"] == true || w["service_failures"].(int) != 0 {
		save(filepath.Join(out, "cell-status.json"), map[string]any{"status": "warm-up gate error", "warm": w})
		panic("warmup did not drain or verify; retained originals")
	}
	v := rt.phaseRun(out, "measured", N)
	status := "complete"
	if v["nonce_drained"] != true || v["nonce_ambiguous"] == true || v["service_failures"].(int) != 0 {
		status = "review"
	}
	save(filepath.Join(out, "cell-status.json"), map[string]any{"status": status, "warm": w, "measured": v, "finished_utc": time.Now().UTC()})
	fmt.Printf("%s %d %s c=%d d=%d success=%v/%d P95ms=%v rate=%v peaks=%v/%v/%v\n", *f, *r, *a, *c, *d, v["successful"], N, v["common_p95_ms"], v["success_per_second"], v["peak_active_logical"], v["peak_accepted_unobserved"], v["peak_live_read_rpc"])
	ck(status == "complete", "cell retained for review")
}

var _ = bytes.Equal
var _ = json.Marshal
