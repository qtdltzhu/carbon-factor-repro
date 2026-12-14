package main

import (
	"fmt"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (l *lab) shallow() *lab {
	n := *l
	n.s = l.s.Copy()
	n.logs = append([][]string(nil), l.logs...)
	return &n
}
func (l *lab) smallGov() {
	t := start(1) - 5000
	l.pub.Governor = l.deploy("AuthorityGovernorV2", t)
	l.pub.Counter = l.deploy("B0CountView", t)
	for j, k := range keyroles[1:] {
		role := uint8(2)
		if j >= 2 && j <= 4 {
			role = 3
		}
		if k == "enterprise" {
			role = 4
		}
		l.strict(&l.pub.Governor, "admin", "governor", "addMember", 0, t, callData("AuthorityGovernorV2", "addMember", addrs[k], role, arr("B0-org-"+k)))
	}
	l.strict(&l.pub.Governor, "admin", "governor", "finalizeBootstrap", 0, t, callData("AuthorityGovernorV2", "finalizeBootstrap"))
}
func (l *lab) approveBoundary(f fixture, v int) (string, *core.ExecutionResult) {
	s := start(v)
	ev := []string{"propose", "verify", "vote", "vote", "vote"}
	roles := []string{"expertP", "expertV", "reg1", "reg2", "reg3"}
	for j, k := range ev {
		var data []byte
		if k == "propose" {
			data = propose(v, s)
		} else {
			data = lawful(k, v)
		}
		_, rr, e := l.tx(&f.Registry, roles[j], f.Label, k, v, s-150+uint64(5*j), data)
		must(e)
		if rr.Failed() {
			return k, rr
		}
	}
	return "", nil
}
func (l *lab) rejectBoundary(f fixture, v int) (string, *core.ExecutionResult) {
	s := start(v)
	_, rr, e := l.tx(&f.Registry, "expertP", f.Label, "propose", v, s-150, propose(v, s))
	must(e)
	if rr.Failed() {
		return "propose", rr
	}
	_, rr, e = l.tx(&f.Registry, "expertV", f.Label, "reject", v, s-145, lawful("reject", v))
	must(e)
	if rr.Failed() {
		return "reject", rr
	}
	return "", nil
}
func runFront(fl string) {
	l := local()
	l.smallGov()
	f := l.newfix("frontier-"+fl, fl, 0, 0, start(1)-4000)
	path := "frontier/" + fl
	if os.Getenv("B0_FRONT_FINE") == "1" {
		path = "frontier-fine/" + fl
	}
	dir := filepath.Join(root, path)
	must(os.MkdirAll(dir, 0755))
	begin := time.Now()
	low := strings.HasSuffix(fl, "low")
	branch := "P3A"
	if strings.HasPrefix(fl, "P3B") {
		branch = "P3B"
	}
	hi := 6900
	starttest := 6200
	if branch == "P3B" {
		starttest = 5700
	}
	if os.Getenv("B0_FRONT_FINE") == "1" {
		starttest = 5120
	}
	var prev *lab
	prevN := 0
	progress := func(v int) {
		write(filepath.Join(dir, "progress.json"), map[string]any{"last_completed_version": v, "seconds": time.Since(begin).Seconds(), "mode": fl})
	}
	finish := func(world *lab, n int, m map[string]any) {
		world.pub.Fixtures[0].Length = n
		world.pub.Boundary = m
		world.export(path)
		fmt.Println("boundary finished", fl, n, m)
	}
	for v := 1; v <= hi; v++ {
		if v%128 == 0 {
			progress(v - 1)
		}
		if fl == "P1" { // Past anchored times. Pre-check the candidate without mutating the live prefix near budget.
			if v >= 6200 {
				trial := l.shallow()
				k, r := trial.approveBoundary(f, v)
				if k != "" {
					finish(l, v-1, map[string]any{"role": "P1", "route": "governance ceiling before checked next version", "next_version": v, "failed_local_stage": k, "local_decision_only": r.Err.Error(), "budget": blockCap})
					return
				}
				l = trial
			} else {
				k, r := l.approveBoundary(f, v)
				if k != "" {
					panic(fmt.Sprintf("%d %s %s", v, k, r.Err))
				}
			}
			continue
		}
		if v == 1 {
			k, r := l.approveBoundary(f, v)
			if k != "" {
				panic(r.Err)
			}
			continue
		}
		dotest := v >= starttest || v%256 == 0
		if dotest {
			trial := l.shallow()
			k, r := trial.approveBoundary(f, v)
			if k != "" {
				if low && prev != nil {
					finish(prev, prevN, map[string]any{"role": branch, "route": "last sampled reachable final state; governance reached local limit", "first_local_governance_failure": v, "failed_stage": k, "budget": blockCap})
					return
				}
				finish(l, v-1, map[string]any{"role": branch, "route": "prefix awaiting live final approval", "next_version": v, "failed_local_stage": k, "local_decision_only": r.Err.Error(), "budget": blockCap})
				return
			}
			t := start(1)
			if branch == "P3B" {
				t = start(v - 1)
			}
			probe := trial.shallow()
			_, rx, e := probe.tx(&f.Matcher, "enterprise", f.Label, "dry capacity selector", v, start(v)+1, calc(id(0, v, branch, 1), t))
			must(e)
			if rx.Failed() {
				if low && prev != nil {
					finish(prev, prevN, map[string]any{"role": branch, "route": "low candidate; actual Besu receipt required", "first_local_matching_failure": v, "last_local_matching_success": prevN, "expected_d": prevN, "budget": blockCap})
					return
				}
				finish(trial, v, map[string]any{"role": branch, "route": "high candidate; actual Besu receipt plus OOG trace required", "first_local_matching_failure": v, "last_local_matching_success": prevN, "expected_d": v, "budget": blockCap})
				return
			}
			prev, prevN = trial, v
		}
		k, r := l.rejectBoundary(f, v)
		if k != "" {
			if prev != nil {
				finish(prev, prevN, map[string]any{"role": branch, "route": "prefix extension failed", "first_failed_prefix_stage": k, "first_failed_version": v, "local_decision_only": r.Err.Error()})
				return
			}
			panic(r.Err)
		}
	}
	if fl == "P1" {
		finish(l, hi, map[string]any{"role": "P1", "route": "seed budget reached", "max": hi})
	} else {
		finish(prev, prevN, map[string]any{"role": branch, "route": "seed budget reached", "max": hi})
	}
}

var _ = common.Hash{}
