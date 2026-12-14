package main

import (
	"encoding/json"
	"fmt"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/holiman/uint256"
	"os"
	"path/filepath"
)

func reload() *lab {
	l := local()
	p := filepath.Join(root, "prestate")
	var a struct {
		Alloc map[string]struct {
			Balance, Nonce, Code string
			Storage              map[string]string
		}
	}
	parse(filepath.Join(p, "alloc.json"), &a)
	for h, v := range a.Alloc {
		addr := common.HexToAddress(h)
		bal, e := hexutil.DecodeBig(v.Balance)
		must(e)
		nonce, e := hexutil.DecodeUint64(v.Nonce)
		must(e)
		l.s.SetBalance(addr, uint256.MustFromBig(bal), tracing.BalanceChangeUnspecified)
		l.s.SetNonce(addr, nonce, tracing.NonceChangeUnspecified)
		if v.Code != "" {
			c, e := hexutil.Decode(v.Code)
			must(e)
			l.s.SetCode(addr, c, tracing.CodeChangeUnspecified)
		}
		for k, x := range v.Storage {
			l.s.SetState(addr, common.HexToHash(k), common.HexToHash(x))
		}
	}
	l.s.Finalise(true)
	parse(filepath.Join(p, "public.json"), &l.pub)
	return l
}
func forecast() {
	l := reload()
	out := map[string]map[int]uint64{}
	for _, f := range l.pub.Fixtures {
		if f.Round != 1 || (f.Length != 32 && f.Length != 200) || (f.Profile != "P1" && f.Profile != "P3") {
			continue
		}
		paths := map[string]uint64{"P1": start(1)}
		if f.Profile == "P3" {
			paths = map[string]uint64{"P3A": start(1), "P3B": start(f.Length - 1)}
		}
		for k, t := range paths {
			_, rr, e := l.tx(&f.Matcher, "enterprise", f.Label, k, 0, 1860000000, calc(id(1, f.Length, k, 100), t))
			must(e)
			must(rr.Err)
			if out[k] == nil {
				out[k] = map[int]uint64{}
			}
			out[k][f.Length] = rr.UsedGas
		}
	}
	for _, f := range l.pub.Fixtures {
		if f.Round != 1 || (f.Length != 32 && f.Length != 200) || (f.Profile != "P1" && f.Profile != "P3") {
			continue
		}
		v := f.Length + 1
		t := start(v)
		l.strict(&f.Registry, "expertP", f.Label, "propose", v, t-150, propose(v, t))
		l.strict(&f.Registry, "expertV", f.Label, "verify", v, t-145, lawful("verify", v))
		for j := 1; j <= 3; j++ {
			_, rx, e := l.tx(&f.Registry, fmt.Sprintf("reg%d", j), f.Label, "vote", v, t-145+uint64(j), lawful("vote", v))
			must(e)
			must(rx.Err)
			if j == 3 {
				k := "governance-" + f.Profile
				if out[k] == nil {
					out[k] = map[int]uint64{}
				}
				out[k][v] = rx.UsedGas
			}
		}
	}
	write(filepath.Join(root, "preflight", "frontier-design-only.json"), out)
	for k, a := range out {
		b := (float64(a[200]) - float64(a[32])) / 168
		fmt.Println(k, a, "forecast", int((float64(blockCap)-float64(a[32]))/b)+32)
	}
}

var _ = json.Marshal
var _ = os.Args
