package main

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/rpc"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type bits struct {
	v        int
	from, to uint64
	state    uint8
	security bool
	prev     uint32
	value    string
}

func (n *netRun) sourceTable(f fixture, nmax int, b string) []bits {
	dir := filepath.Join(root, n.side)
	ff, e := os.OpenFile(filepath.Join(dir, fmt.Sprint("getter-proof-", b, ".jsonl.gz")), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	must(e)
	defer ff.Close()
	z := gzip.NewWriter(ff)
	wr := bufio.NewWriter(z)
	rows := make([]bits, nmax+1)
	for lo := 1; lo <= nmax; lo += 32 {
		hi := min(nmax+1, lo+32)
		results := make([]string, hi-lo)
		req := make([]rpc.BatchElem, hi-lo)
		for v := lo; v < hi; v++ {
			call := map[string]any{"to": f.Registry, "data": hexutil.Encode(callData("FactorRegistryV2", "factors", cid, uint32(v)))}
			req[v-lo] = rpc.BatchElem{Method: "eth_call", Args: []any{call, b}, Result: &results[v-lo]}
		}
		ctx, cancel := context.WithTimeout(n.ctx, 45*time.Second)
		e = n.rpc.BatchCallContext(ctx, req)
		cancel()
		must(e)
		for v := lo; v < hi; v++ {
			j := v - lo
			must(req[j].Error)
			data, e := hexutil.Decode(results[j])
			must(e)
			vals, e := arts["FactorRegistryV2"].Unpack("factors", data)
			must(e)
			rows[v] = bits{v, vals[0].(uint64), vals[1].(uint64), vals[5].(uint8), vals[6].(bool), vals[7].(uint32), fmt.Sprint(vals[8])}
			row, e := json.Marshal(map[string]any{"v": v, "block": b, "registry": f.Registry, "cid": cid, "native_factor_getter": results[j]})
			must(e)
			_, e = wr.Write(append(row, '\n'))
			must(e)
		}
		time.Sleep(5 * time.Millisecond)
	}
	must(wr.Flush())
	must(z.Close())
	return rows
}
func independently(rows []bits, t uint64) (v, d, miss, rej int) {
	for j := len(rows) - 1; j > 0; {
		d++
		r := rows[j]
		chk(r.v == j, "unknown version")
		if t < r.from || (r.to != 0 && t >= r.to) {
			miss++
		} else if r.state == 7 || r.state == 6 && r.security {
			return 0, d, miss, rej
		} else if r.state == 4 || r.state == 6 {
			return j, d, miss, rej
		} else if r.state == 5 {
			rej++
		}
		chk(int(r.prev) < j, "not a descending history")
		j = int(r.prev)
	}
	return
}
func boundnet(fl string) {
	os.Setenv("B0_KEY_SUFFIX", "-"+fl)
	readKeys(false)
	prefix := "frontier-fine"
	if fl == "P1" {
		prefix = "frontier"
	}
	var p public
	parse(filepath.Join(root, prefix, fl, "public.json"), &p)
	n := openNet("capacity/"+fl, p)
	defer n.close()
	f := p.Fixtures[0]
	role := p.Boundary["role"].(string)
	rangeInfo := []map[string]any{}
	if fl == "P1" || strings.HasSuffix(fl, "low") {
		var head struct{ Number string }
		must(json.Unmarshal(n.read("eth_getBlockByNumber", "latest", false), &head))
		rows := n.sourceTable(f, f.Length, head.Number)
		probes := []int{f.Length}
		if fl == "P1" {
			probes = []int{200, 1000, 2000, 4000, 6000, f.Length}
		}
		for j, d := range probes {
			activity := start(1)
			if fl == "P1" {
				activity = start(f.Length - d + 1)
			} else if role == "P3B" {
				activity = start(f.Length - 1)
			}
			v, nd, skip, rej := independently(rows, activity)
			chk(v > 0 && nd == d, "frontier independent gateway error")
			q := makeCase(f, "capacity-match", role+"-guarded", j+1, v, d, skip, rej, activity)
			q.Gas = blockCap
			o := n.send(q)
			n.receipt(o)
			if o.receipt.Status == 0 {
				q.Failure = "budget"
				o.Req = q
			}
			o.extra["getter_ledger_block"] = head.Number
			o.extra["visits"] = d
			o.extra["not_covered"] = skip
			o.extra["rejected_covered"] = rej
			o.extra["branch_source"] = "same untouched registry scanned via actual canonical eth_call factors getters, descending prevVer; rooted record checked on receipt block"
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
			chk(o.ok, o.errorText)
			rangeInfo = append(rangeInfo, map[string]any{"d": d, "tx_hash": o.H, "status": o.receipt.Status, "gasUsed": o.receipt.GasUsed, "trace_OOG_observed": o.extra["trace_OOG_observed"]})
		}
	}
	if fl == "P1" || strings.HasSuffix(fl, "high") {
		// Probe administrative feasibility at the real chain budget, singly, with a fresh ballot and a future activation.
		nv := f.Length + 1
		when := uint64(time.Now().Unix() + 3600)
		prior := 1
		if fl == "P1" {
			prior = nv - 1
		}
		for j, k := range []string{"propose", "verify", "vote1", "vote2", "vote3"} {
			q := buildGov(f, nv, "capacity-governance", k, []string{"expertP", "expertV", "reg1", "reg2", "reg3"}[j], when, prior, true)
			o := n.send(q)
			n.receipt(o)
			if o.receipt.Status == 0 {
				q.Failure = "budget"
				q.ExpectedState = 0
				o.Req = q
			}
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
			chk(o.ok, o.errorText)
			rangeInfo = append(rangeInfo, map[string]any{"stage": k, "version": nv, "tx_hash": o.H, "status": o.receipt.Status, "gasUsed": o.receipt.GasUsed, "trace_OOG_observed": o.extra["trace_OOG_observed"]})
			if o.receipt.Status == 0 {
				break
			}
		}
	}
	write(filepath.Join(root, n.side, "stage-status.json"), map[string]any{"status": "pass-recorded", "domain": fl, "prestate_position": f.Length, "role": role, "explicit_budget": blockCap, "probes": rangeInfo, "total": n.np, "negative_receipts": n.negative, "absent_proof": "Do not identify this as matching capacity if the preceding governance action cannot finalize later versions. No gasLimit reduction."})
}

var _ = common.Address{}
