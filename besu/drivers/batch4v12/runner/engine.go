package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rpc"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Row struct {
	UID            string         `json:"uid"`
	ID             common.Hash    `json:"id"`
	CellPhase      string         `json:"cell_phase"`
	Phase          string         `json:"phase"`
	Arm            string         `json:"arm"`
	Round          int            `json:"round"`
	C              int            `json:"c"`
	D              int            `json:"d"`
	Index          int            `json:"index"`
	Address        common.Address `json:"address"`
	Signer         common.Address `json:"signer"`
	Nonce          *uint64        `json:"nonce"`
	TxHash         string         `json:"tx_hash"`
	Status         string         `json:"status"`
	Error          string         `json:"error,omitempty"`
	BlockNumber    *uint64        `json:"block_number"`
	BlockHash      string         `json:"block_hash"`
	GasUsed        uint64         `json:"gas_used"`
	ActivityTS     uint64         `json:"activity_ts"`
	Calldata       string         `json:"calldata"`
	ZeroBytes      int            `json:"zero_bytes"`
	Start          int64          `json:"start_ns"`
	SignedStart    int64          `json:"sign_start_ns"`
	Signed         int64          `json:"signed_ns"`
	SendStart      int64          `json:"send_start_ns"`
	SendEnd        int64          `json:"send_end_ns"`
	FirstPoll      int64          `json:"first_poll_ns"`
	LastPoll       int64          `json:"last_poll_ns"`
	Polls          int            `json:"poll_count"`
	PollErrors     int            `json:"poll_errors"`
	Receipt        int64          `json:"receipt_ns"`
	RPCStart       int64          `json:"rpc_start_ns"`
	RPCEnd         int64          `json:"rpc_return_ns"`
	End            int64          `json:"common_end_ns"`
	SvcStart       int64          `json:"service_start_ns"`
	RecordEnd      int64          `json:"record_return_ns"`
	SvcEnd         int64          `json:"service_end_ns"`
	Deadline       int64          `json:"timeout_ns"`
	TimeoutSeen    int64          `json:"timeout_seen_ns"`
	Matched        int            `json:"matched_version"`
	Value          int64          `json:"factor_value"`
	Emission       int64          `json:"emission_x1e4"`
	ServiceOK      *bool          `json:"service_ok"`
	SvcKind        string         `json:"service_kind"`
	SvcError       string         `json:"service_error,omitempty"`
	SvcReads       int            `json:"service_rpc_count"`
	SvcAnchorReads int            `json:"service_header_reads"`
	SvcRecord      string         `json:"record_native_bytes,omitempty"`
	ReadRaw        string         `json:"read_native_bytes,omitempty"`
	Accepted       bool           `json:"broadcast_accepted"`
	payload        []byte
	rcpt           *types.Receipt
	digest         common.Hash
}
type phase struct {
	rt                     *runtimeConf
	name, path             string
	raw, journal, receipts *stream
	claims                 chan *Row
	accepted               chan *Row
	services               chan *Row
	slots                  chan struct{}
	processed              sync.WaitGroup
	commonWG               sync.WaitGroup
	sendWG                 sync.WaitGroup
	serviceWG              sync.WaitGroup
	pollerr                atomic.Int64
	peak                   atomic.Int64
	pendingPeak            atomic.Int64
	readsPeak              atomic.Int64
	active                 atomic.Int64
	inRPC                  atomic.Int64
	unseen                 atomic.Int64
	fatal                  atomic.Bool
	headerMu               sync.Mutex
	headers                map[uint64]string
	m                      sync.Mutex
	result                 []*Row
}

func maxAtomic(a *atomic.Int64, n int64) {
	for {
		p := a.Load()
		if p >= n || a.CompareAndSwap(p, n) {
			return
		}
	}
}
func (p *phase) evt(r *Row, tag string, t int64) {
	p.journal.line(map[string]any{"uid": r.UID, "idx": r.Index, "event": tag, "ns": t, "nonce": r.Nonce, "tx_hash": r.TxHash, "status": r.Status})
}
func (p *phase) terminal(r *Row) { p.raw.line(r); p.processed.Done() }
func (p *phase) done(r *Row, status string, at int64, err error) {
	r.Status = status
	r.Error = short(err)
	r.End = at
	late := at >= r.Deadline
	if late {
		r.TimeoutSeen = at
		r.End = r.Deadline
		r.Status = "timeout"
	}
	p.active.Add(-1)
	<-p.slots
	p.commonWG.Done()
	p.evt(r, "common-terminal", r.End)
	if r.Receipt > 0 && r.rcpt != nil && r.rcpt.Status == 1 {
		p.services <- r
	} else {
		p.terminal(r)
	}
}
func (p *phase) ensureReceipt(r *Row, raw json.RawMessage, now int64) bool {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return false
	}
	var t types.Receipt
	if e := json.Unmarshal(raw, &t); e != nil {
		return false
	}
	if t.TxHash.Hex() != r.TxHash || t.BlockNumber == nil || t.BlockHash == (common.Hash{}) {
		return false
	}
	r.rcpt = &t
	r.Receipt = now
	r.BlockHash = t.BlockHash.Hex()
	n := t.BlockNumber.Uint64()
	r.BlockNumber = &n
	r.GasUsed = t.GasUsed
	p.unseen.Add(-1)
	status := "receipt_success"
	if t.Status == 0 {
		status = "receipt_revert"
	}
	p.receipts.line(map[string]any{"uid": r.UID, "index": r.Index, "receipt_observed_ns": now, "receipt": raw})
	p.done(r, status, now, nil)
	return true
}
func (p *phase) polling() {
	defer p.sendWG.Done()
	rt := p.rt
	ts := time.NewTicker(pollInterval)
	defer ts.Stop()
	pending := map[int]*Row{}
	in := p.accepted
	for {
		if in == nil && len(pending) == 0 {
			return
		}
		select {
		case r, ok := <-in:
			if !ok {
				in = nil
			} else {
				pending[r.Index] = r
			}
		case <-ts.C:
			if len(pending) == 0 {
				continue
			}
			now := rt.clk.ns()
			list := make([]*Row, 0, len(pending))
			for i, r := range pending {
				if now >= r.Deadline {
					p.unseen.Add(-1)
					p.done(r, "timeout", now, fmt.Errorf("receipt deadline"))
					delete(pending, i)
				} else {
					list = append(list, r)
				}
			}
			if len(list) == 0 {
				continue
			}
			sort.Slice(list, func(i, j int) bool { return list[i].Index < list[j].Index })
			batch := make([]rpc.BatchElem, len(list))
			outputs := make([]json.RawMessage, len(list))
			for i, r := range list {
				r.Polls++
				r.LastPoll = now
				if r.FirstPoll == 0 {
					r.FirstPoll = now
				}
				batch[i] = rpc.BatchElem{Method: "eth_getTransactionReceipt", Args: []any{r.TxHash}, Result: &outputs[i]}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			err := rt.a.BatchCallContext(ctx, batch)
			cancel()
			seen := rt.clk.ns()
			if err != nil {
				for _, r := range list {
					r.PollErrors++
				}
				p.pollerr.Add(1)
				continue
			}
			for i, r := range list {
				if batch[i].Error != nil {
					r.PollErrors++
					continue
				}
				if p.ensureReceipt(r, outputs[i], seen) {
					delete(pending, r.Index)
				}
			}
		}
	}
}
func (p *phase) sending(next uint64) {
	defer close(p.accepted)
	defer p.sendWG.Done()
	rt := p.rt
	signer := types.NewEIP155Signer(big.NewInt(chain))
	for r := range p.claims {
		now := rt.clk.ns()
		if now >= r.Deadline {
			p.done(r, "timeout", now, fmt.Errorf("deadline in ordered signing queue"))
			continue
		}
		if p.fatal.Load() {
			p.done(r, "send_error", now, fmt.Errorf("prior sender outcome ambiguous; stopped to preserve nonce ordering"))
			continue
		}
		r.SignedStart = now
		this := next
		r.Nonce = &this
		tx := types.NewTx(&types.LegacyTx{Nonce: this, To: &rt.c.Address, Gas: gasCap, GasPrice: big.NewInt(1_000_000_000), Data: r.payload, Value: big.NewInt(0)})
		x, e := types.SignTx(tx, signer, rt.caller)
		if e != nil {
			p.done(r, "send_error", rt.clk.ns(), e)
			continue
		}
		b, e := x.MarshalBinary()
		must(e)
		r.TxHash = x.Hash().Hex()
		r.Signed = rt.clk.ns()
		p.evt(r, "signed", r.Signed)
		r.SendStart = rt.clk.ns()
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(max(1, r.Deadline-r.SendStart)))
		var accepted common.Hash
		e = rt.a.CallContext(ctx, &accepted, "eth_sendRawTransaction", hexutil.Encode(b))
		cancel()
		r.SendEnd = rt.clk.ns()
		if e != nil {
			var response rpc.Error
			_ = response
			em := strings.ToLower(e.Error())
			definitive := strings.Contains(em, "nonce is too distant") || strings.Contains(em, "insufficient funds") || strings.Contains(em, "exceeds block gas limit")
			if !definitive {
				p.fatal.Store(true)
			}
			p.done(r, "send_error", r.SendEnd, e)
			continue
		}
		if accepted != x.Hash() {
			p.fatal.Store(true)
			p.done(r, "send_error", r.SendEnd, fmt.Errorf("RPC returned different transaction hash"))
			continue
		}
		next++
		r.Accepted = true
		maxAtomic(&p.pendingPeak, p.unseen.Add(1))
		p.evt(r, "broadcast-accepted", r.SendEnd)
		p.accepted <- r
	}
}
func (p *phase) view(r *Row) {
	rt := p.rt
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(max(1, r.Deadline-rt.clk.ns())))
	defer cancel()
	r.RPCStart = rt.clk.ns()
	maxAtomic(&p.readsPeak, p.inRPC.Add(1))
	b, e := ch(ctx, rt.a, rt.c.Address, rt.c.Signer, r.payload, rt.height)
	r.RPCEnd = rt.clk.ns()
	p.inRPC.Add(-1)
	if e != nil {
		p.done(r, "rpc_error", r.RPCEnd, e)
		return
	}
	vals, e := ab.Unpack("estimateEmission", b)
	if e != nil {
		p.done(r, "application_error", rt.clk.ns(), e)
		return
	}
	r.ReadRaw = hexutil.Encode(b)
	r.Matched = int(vals[1].(uint32))
	r.Value = decBig(vals[2]).Int64()
	r.Emission = decBig(vals[3]).Int64()
	if common.Hash(vals[0].([32]byte)) != rt.art.CID || r.Matched != rt.V || r.Value != rt.Value || r.Emission != rt.Value*100 {
		p.done(r, "application_error", rt.clk.ns(), fmt.Errorf("read response does not match frozen version/value"))
		return
	}
	r.BlockHash = rt.head
	bn, e := hexutil.DecodeUint64(rt.height)
	must(e)
	r.BlockNumber = &bn
	p.done(r, "read_success", rt.clk.ns(), nil)
}
func (p *phase) header(r *Row) error {
	p.headerMu.Lock()
	defer p.headerMu.Unlock()
	rn := *r.BlockNumber
	if k, ok := p.headers[rn]; ok {
		if k != r.BlockHash {
			return fmt.Errorf("canonical service block changed")
		}
		return nil
	}
	until := time.Now().Add(6 * time.Second)
	for {
		ctx, c := context.WithTimeout(context.Background(), 2*time.Second)
		var h *struct{ Hash common.Hash }
		e := p.rt.b.CallContext(ctx, &h, "eth_getBlockByNumber", hexutil.EncodeUint64(rn), false)
		c()
		r.SvcAnchorReads++
		if e == nil && h != nil {
			if h.Hash.Hex() != r.BlockHash {
				return fmt.Errorf("secondary node returned different receipt block hash")
			}
			p.headers[rn] = r.BlockHash
			return nil
		}
		if time.Now().After(until) {
			return fmt.Errorf("service node lacks receipt block")
		}
		time.Sleep(60 * time.Millisecond)
	}
}
func (p *phase) service(r *Row) error {
	rt := p.rt
	arm := rt.c.Arm
	r.SvcKind = "B0-event-and-record"
	if arm == "B2" {
		r.SvcKind = "B2-no-business-event-and-auxiliary-empty-record"
		if len(r.rcpt.Logs) != 0 {
			return fmt.Errorf("B2 emitted a business event")
		}
	} else {
		event := ab.Events["EmissionCalculatedV2"]
		if len(r.rcpt.Logs) != 1 {
			return fmt.Errorf("wrong B0 event count")
		}
		ev := r.rcpt.Logs[0]
		if ev.Address != rt.c.Address || len(ev.Topics) != 4 || ev.Topics[0] != event.ID || ev.Topics[1] != r.ID || common.BytesToAddress(ev.Topics[2].Bytes()) != rt.c.Signer || ev.Topics[3] != rt.art.CID {
			return fmt.Errorf("wrong B0 event coordinates")
		}
		v, e := event.Inputs.NonIndexed().Unpack(ev.Data)
		if e != nil {
			return e
		}
		if common.Hash(v[0].([32]byte)) != rt.c.Org || int(v[1].(uint32)) != rt.V || common.Hash(v[2].([32]byte)) != r.digest || decBig(v[3]).Int64() != 100 || decBig(v[4]).Int64() != rt.Value*100 {
			return fmt.Errorf("B0 event fields differ")
		}
	}
	if e := p.header(r); e != nil {
		return e
	}
	to := rt.c.Address
	if arm == "B2" {
		to = rt.mirror
	}
	ctx, c := context.WithTimeout(context.Background(), 8*time.Second)
	b, e := ch(ctx, rt.b, to, rt.c.Signer, pk("getCalculationRecord", rt.c.Signer, r.ID), hexutil.EncodeUint64(*r.BlockNumber))
	c()
	r.RecordEnd = rt.clk.ns()
	r.SvcReads++
	if e != nil {
		return e
	}
	r.SvcRecord = hexutil.Encode(b)
	vals, e := ab.Unpack("getCalculationRecord", b)
	if e != nil {
		return e
	}
	v := reflect.ValueOf(vals[0])
	exists := v.FieldByName("Exists").Bool()
	if arm == "B2" {
		if exists {
			return fmt.Errorf("unexpected business record from B2 no-op")
		}
		return nil
	}
	if !exists || v.FieldByName("EnterpriseAddress").Interface().(common.Address) != rt.c.Signer || common.Hash(v.FieldByName("OrgIdHash").Interface().([32]byte)) != rt.c.Org || common.Hash(v.FieldByName("Cid").Interface().([32]byte)) != rt.art.CID || common.Hash(v.FieldByName("RequestHash").Interface().([32]byte)) != r.digest || int(v.FieldByName("FactorVersion").Uint()) != rt.V || decBig(v.FieldByName("ActivityData").Interface()).Int64() != 100 || decBig(v.FieldByName("EmissionX1e4").Interface()).Int64() != rt.Value*100 {
		return fmt.Errorf("B0 persisted fields differ")
	}
	r.Matched = rt.V
	r.Value = rt.Value
	r.Emission = rt.Value * 100
	return nil
}
func (p *phase) serviceWorker() {
	defer p.serviceWG.Done()
	for r := range p.services {
		r.SvcStart = p.rt.clk.ns()
		e := p.service(r)
		r.SvcEnd = p.rt.clk.ns()
		r.SvcError = short(e)
		ok := e == nil
		r.ServiceOK = &ok
		p.terminal(r)
	}
}
func (rt *runtimeConf) phaseRun(dir, name string, N int) map[string]any {
	pa := filepath.Join(dir, name)
	must(os.Mkdir(pa, 0755))
	p := &phase{rt: rt, name: name, path: pa, raw: openStream(filepath.Join(pa, "requests.jsonl")), journal: openStream(filepath.Join(pa, "journal.jsonl")), receipts: openStream(filepath.Join(pa, "receipts.jsonl")), claims: make(chan *Row, rt.c.C), accepted: make(chan *Row, rt.c.C), services: make(chan *Row, N), slots: make(chan struct{}, rt.c.C), headers: map[uint64]string{}}
	rows := make([]*Row, N)
	dt := uint64(0)
	_ = dt
	var nonce *uint64
	initial := 0
	if rt.c.Arm != "READ" {
		n := getCount(rt, "latest")
		np := getCount(rt, "pending")
		ck(n == np, "phase started with pending transactions")
		nonce = &n
		initial = int(n)
		p.sendWG.Add(2)
		go p.sending(n)
		go p.polling()
		for i := 0; i < 8; i++ {
			p.serviceWG.Add(1)
			go p.serviceWorker()
		}
	}
	digb, e := ab.Methods["requestHashOf"].Inputs.Pack(uint32(310000), uint16(65535), rt.mh, rt.T, big.NewInt(100))
	must(e)
	dg := crypto.Keccak256Hash(digb)
	for i := range rows {
		ix := i + 1
		id := idmake(rt.c, name, ix)
		r := &Row{UID: fmt.Sprintf("%s/r%02d/%s-c%03d-d%03d/%s/%04d", rt.c.Phase, rt.c.Round, rt.c.Arm, rt.c.C, rt.c.D, name, ix), ID: id, Phase: name, CellPhase: rt.c.Phase, Arm: rt.c.Arm, Round: rt.c.Round, C: rt.c.C, D: rt.c.D, Index: ix, Address: rt.c.Address, Signer: rt.c.Signer, ActivityTS: rt.T, digest: dg}
		if rt.c.Arm == "READ" {
			r.payload = pk("estimateEmission", uint32(310000), uint16(65535), rt.mh, rt.T, big.NewInt(100))
		} else {
			r.payload = pk("matchAndCalculate", id, uint32(310000), uint16(65535), rt.mh, rt.T, big.NewInt(100))
		}
		r.Calldata = hexutil.Encode(r.payload)
		r.ZeroBytes = bytes.Count(r.payload, []byte{0})
		rows[i] = r
	}
	save(filepath.Join(pa, "began.json"), map[string]any{"phase": name, "n": N, "utc": time.Now().UTC(), "initial_nonce": nonce, "qpc_origin": rt.clk.base, "qpc_hz": rt.clk.hz, "qpc_origin_utc": rt.clk.UTC, "read_block": rt.height, "read_hash": rt.head})
	p.commonWG.Add(N)
	p.processed.Add(N)
	for _, r := range rows {
		p.slots <- struct{}{}
		r.Start = rt.clk.ns()
		r.Deadline = r.Start + int64(perReq)
		maxAtomic(&p.peak, p.active.Add(1))
		p.evt(r, "admitted", r.Start)
		if rt.c.Arm == "READ" {
			go p.view(r)
		} else {
			p.claims <- r
		}
	}
	if rt.c.Arm != "READ" {
		close(p.claims)
	}
	p.commonWG.Wait()
	if rt.c.Arm != "READ" {
		p.sendWG.Wait()
		close(p.services)
		p.serviceWG.Wait()
	}
	p.processed.Wait()
	p.raw.close()
	p.journal.close()
	p.receipts.close()
	status := map[string]int{}
	var ls, svc, over, wait []int64
	end := int64(0)
	start := rows[0].Start
	acceptedN := 0
	svcBad := 0
	svcRPC := 0
	hdrRPC := 0
	for _, r := range rows {
		status[r.Status]++
		if r.End > end {
			end = r.End
		}
		if r.Start < start {
			start = r.Start
		}
		if r.Accepted {
			acceptedN++
		}
		if r.Status == "receipt_success" || r.Status == "read_success" {
			ls = append(ls, r.End-r.Start)
		}
		if r.ServiceOK != nil {
			if !*r.ServiceOK {
				svcBad++
			} else {
				svc = append(svc, r.SvcEnd-r.Start)
				over = append(over, r.SvcEnd-r.End)
				wait = append(wait, r.SvcStart-r.End)
			}
		}
		svcRPC += r.SvcReads
		hdrRPC += r.SvcAnchorReads
	}
	var last any
	nonceDrained := true
	if rt.c.Arm != "READ" {
		nn := getCount(rt, "latest")
		pn := getCount(rt, "pending")
		last = nn
		nonceDrained = nn == pn && int(nn) == initial+acceptedN
	}
	v := map[string]any{"phase": name, "round": rt.c.Round, "arm": rt.c.Arm, "c": rt.c.C, "d": rt.c.D, "planned": N, "attempted": len(rows), "successful": len(ls), "status_counts": status, "broadcasts_accepted": acceptedN, "initial_nonce": nonce, "final_nonce": last, "nonce_drained": nonceDrained, "start_ns": start, "end_ns": end, "window_seconds": float64(end-start) / 1e9, "success_per_second": float64(len(ls)) * 1e9 / float64(end-start), "metric_unit": map[bool]string{true: "QPS", false: "TPS"}[rt.c.Arm == "READ"], "common_p95_ms": ranked(ls), "service_p95_ms": ranked(svc), "after_receipt_service_p95_ms": ranked(over), "service_queue_p95_ms": ranked(wait), "service_failures": svcBad, "service_rpc_calls": svcRPC, "service_header_calls": hdrRPC, "peak_active_logical": p.peak.Load(), "peak_accepted_unobserved": p.pendingPeak.Load(), "peak_live_read_rpc": p.readsPeak.Load(), "batch_poll_transport_errors": p.pollerr.Load(), "nonce_ambiguous": p.fatal.Load(), "timeout_s": 90, "all_auxiliary_drained": true}
	save(filepath.Join(pa, "summary.json"), v)
	return v
}
