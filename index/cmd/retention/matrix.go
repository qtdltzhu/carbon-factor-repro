package main

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"

	vc "carbon-chain-lab/paper-experiments/v2-besu/a05snapshot"
	"carbon-chain-lab/pkg/mpt"
)

type counts map[string]int
type batcher[P any] interface {
	V12ProofBatch(int64) (func([]byte, uint32) (P, error), func() error, error)
}

func bump(c counts, k string, n int) { c[k] += n }
func grade(c counts, b bool, k string) {
	if !b {
		c["mismatch"]++
		c["failure_"+k]++
	}
}
func strat(rows []vc.Row, v, j uint32) string {
	if v == 0 {
		return "ordered-history"
	}
	var t []string
	if v == 1 {
		t = append(t, "first")
	}
	if v == j {
		t = append(t, "last-existing")
	}
	r := rows[v-1]
	if r.State == mpt.SRejected {
		t = append(t, "rejected")
	}
	if r.Interval.To != 0 {
		t = append(t, "closed")
	} else {
		t = append(t, "open")
	}
	return strings.Join(t, ";")
}
func physical(dir, label string) string {
	f := label + ".sqlite"
	if label == "I3" {
		f = "I3-only.sqlite"
	}
	return filepath.Join(dir, f)
}
func logs(dir, label string) (*logCSV, *logCSV) {
	a := newCSV(filepath.Join(dir, label+"-requests.csv.gz"), "position,phase,series,query,version,strata,path,witness_position,trusted_root,generated,native_accepted,fields_equal,endpoints_equal,expected_n,verified_n,expected_fields_sha256,verified_fields_sha256,verified_state,verified_from,verified_to,verified_value_x1e4,source_record_id,generator_error")
	b := newCSV(filepath.Join(dir, label+"-mutations.csv.gz"), "position,series,query,version,mutation,edited_version,reference_position,applicable,expected_accept,native_accepted,passed")
	return a, b
}
func evaluate[P any](base, dir string, L int, m string, st []step, a api[P], ch map[[2]int]choice, freezeVals map[string]val) {
	label := a.label
	ro := label
	if label == "I3" {
		ro = "I0"
	}
	roots := rootsFrom(dir, ro)
	last := len(st)
	s, e := a.open(physical(dir, label))
	must(e)
	defer s.Close()
	directStore := s
	if label == "I1" && L > 8 {
		directStore, e = a.open(physical(dir, label))
		must(e)
		defer directStore.Close()
	}
	c := counts{}
	qlog, mlog := logs(dir, label)
	for _, x := range st {
		pos := x.p
		phase := "target"
		if pos <= 12 {
			phase = "preload"
		}
		pgen := pos
		if label == "I3" && roots[pos] == roots[last] {
			pgen = last
		}
		missing := label == "I3" && roots[pos] != roots[last]
		if label != "I3" {
			insist(roots[pos-1] != roots[pos], "foreign root at %d is same despite frozen distinct schedule", pos)
		}
		query := func(cid []byte, v uint32) (P, error) { return generate(s, pgen, cid, v) }
		mode := "Store"
		finish := func() error { return nil }
		if L > 8 && !missing {
			b, ok := s.(batcher[P])
			insist(ok, "build with native overlay to use cached snapshot")
			query, finish, e = b.V12ProofBatch(int64(pgen))
			must(e)
			mode = "native-batch"
		} else if missing {
			mode = "Store-missing-position"
		}
		rr := oracle(L, m, pos, freezeVals)
		for id, rows := range rr {
			n := len(rows)
			if n == 0 {
				continue
			}
			coord, ok := ch[[2]int{pos, id}]
			insist(ok && coord.n == n, "unexpected mutation coordinate")
			cid := []byte(keys[id])
			for iv := 0; iv <= n; iv++ {
				v := uint32(iv)
				expect := wantRows(rows, v)
				req := qname(v)
				t := strat(rows, v, uint32(n))
				wantHash, _, _, _, _ := rowStamp(expect)
				record := ""
				if v != 0 {
					record = expect[0].Payload.Prov.SourceHash
				}
				p, err := query(cid, v)
				bump(c, "requests", 1)
				bump(c, req+"_requested", 1)
				bump(c, phase+"_"+req, 1)
				bump(c, "generator_"+mode, 1)
				if err != nil {
					legitMissing := missing && errors.Is(err, sql.ErrNoRows)
					grade(c, legitMissing, "issuance")
					bump(c, req+"_unavailable", 1)
					qlog.row(str(pos), phase, names[id], req, str(iv), t, mode, str(pgen), roots[pos], "0", "NA", "NA", "NA", str(len(expect)), "NA", wantHash, "", "", "", "", "", record, err.Error())
					continue
				}
				grade(c, !missing, "unexpected issuance")
				bump(c, req+"_generated", 1)
				got, ok := verify(a, roots[pos], cid, v, p)
				fieldEq := ok && eqRows(got, expect)
				endEq := ok && len(got) == len(expect)
				if endEq {
					for j := range got {
						if got[j].Interval.From != expect[j].Interval.From || got[j].Interval.To != expect[j].Interval.To || got[j].Payload.ValidFrom != expect[j].Payload.ValidFrom || got[j].Payload.ValidTo != expect[j].Payload.ValidTo {
							endEq = false
							break
						}
					}
				}
				grade(c, fieldEq && endEq, "legal proof")
				if ok {
					bump(c, req+"_native_verified", 1)
				}
				if fieldEq && endEq {
					bump(c, req+"_passed", 1)
				}
				observed, sstate, sfrom, sto, sval := rowStamp(got)
				qlog.row(str(pos), phase, names[id], req, str(iv), t, mode, str(pgen), roots[pos], "1", bools(ok), bools(fieldEq), bools(endEq), str(len(expect)), str(len(got)), wantHash, observed, sstate, sfrom, sto, sval, record, "")
				if mode == "native-batch" && id == 2 && (pos == 13 || pos == last) && (v == 0 || iv == n) {
					direct, e := generate(directStore, pgen, cid, v)
					must(e)
					bump(c, "Store_equivalence_extra", 1)
					grade(c, reflect.DeepEqual(direct, p), "direct path proof comparison")
					got2, ok := verify(a, roots[pos], cid, v, direct)
					grade(c, ok && eqRows(got2, expect), "direct path row comparison")
				}
				test := func(kind string, at int, rootPos int, pp P) {
					_, accept := verify(a, roots[rootPos], cid, v, pp)
					bump(c, "mutation_"+kind, 1)
					bump(c, "mutations", 1)
					if !accept {
						bump(c, "mutations_rejected", 1)
					}
					grade(c, !accept, "mutation_"+kind)
					mlog.row(str(pos), names[id], req, str(iv), kind, str(at), str(rootPos), "1", "0", bools(accept), bools(!accept))
				}
				if v == 0 {
					test("foreign_history", 0, coord.foreign, p)
					if coord.swap > 0 {
						test("swap", coord.swap, pos, a.edit(p, "swap", coord.swap-1, 0))
					}
					if coord.drop > 0 {
						insist(rows[coord.drop-1].State == mpt.SRejected, "frozen deletion not a rejected version")
						test("delete_rejected", coord.drop, pos, a.edit(p, "delete_rejected", coord.drop-1, 0))
					}
				}
				if iv == coord.single {
					test("foreign_single", iv, coord.foreign, p)
					test("endpoint", iv, pos, a.edit(p, "endpoint", 0, v))
					test("state", iv, pos, a.edit(p, "state", 0, v))
				}
			}
		}
		must(finish())
		if pos%32 == 0 || pos == last {
			jsonFile(filepath.Join(dir, label+"-progress.json"), map[string]any{"phase": "queries", "completed_position": pos, "planned_positions": last, "counts": c})
		}
	}
	qlog.close()
	mlog.close()
	jsonFile(filepath.Join(dir, label+"-status.json"), map[string]any{"impl": label, "L": L, "mix": m, "counts": c, "positions": last, "runtime": runtime.Version() + "/" + runtime.GOOS + "/" + runtime.GOARCH, "result": map[bool]string{true: "pass", false: "counterexample"}[c["mismatch"] == 0], "cost": "none"})
	fmt.Printf("%s L%d %s: %d requests, %d mutations, %d mismatch\n", label, L, m, c["requests"], c["mutations"], c["mismatch"])
	insist(c["mismatch"] == 0, "%s %s L%d mismatches: %+v", label, m, L, c)
}
func runSide[P any](base, dir string, L int, m string, st []step, a api[P], ch map[[2]int]choice, vals map[string]val) {
	s, e := a.open(physical(dir, a.label))
	must(e)
	publication(s, st, dir, a.label)
	must(s.Close())
	evaluate(base, dir, L, m, st, a, ch, vals)
}
func runCell(base string, L int, m string) {
	dir := outname(base, L, m)
	must(os.Mkdir(dir, 0755))
	b := rawFile(filepath.Join(base, "freeze.json"))
	var fr struct {
		Map string `json:"map_sha256"`
		M   string `json:"mutation_manifest_sha256"`
	}
	decode(b, &fr)
	vp := filepath.Join(base, "source-map.csv")
	mp := filepath.Join(base, "frozen-mutation-coordinates.csv")
	verifyFileDigest(vp, fr.Map)
	verifyFileDigest(mp, fr.M)
	vals := valMap(vp)
	st := workload(L, m, vals)
	for i := range st {
		st[i].want = nil
	}
	ch := choices(mp, L, m)
	ol := newCSV(filepath.Join(dir, "operations.csv.gz"), "position,phase,series,cid_hex,kind,version,record_no,relative_time,relative_block,tx_index,after_json")
	for _, x := range st {
		phase := "target"
		if x.p <= 12 {
			phase = "preload"
		}
		ol.row(str(x.p), phase, names[x.series], fmt.Sprintf("%x", x.op.CID), x.op.Kind, fmt.Sprint(x.op.Version), str(x.mapping), str(x.when), str(x.p), "0", enjson(x.op.After))
	}
	ol.close()
	co := make(chan any, 2)
	go func() { defer func() { co <- recover() }(); runSide(base, dir, L, m, st, di(), ch, vals) }()
	go func() {
		defer func() { co <- recover() }()
		runSide(base, dir, L, m, st, vi(false), ch, vals)
		roots := rootsFrom(dir, "I0")
		sa := seal(physical(dir, "I0"), dir, len(st), roots[len(st)])
		insist(sa.RetainedPositions == 1, "seal not terminal")
		v := vi(false)
		v.label = "I3"
		evaluate(base, dir, L, m, st, v, ch, vals)
	}()
	var errs []string
	for i := 0; i < 2; i++ {
		if e := <-co; e != nil {
			errs = append(errs, fmt.Sprint(e))
		}
	}
	insist(len(errs) == 0, "%s", strings.Join(errs, ";"))
}

var _ = vc.Row{}
