package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	vc "carbon-chain-lab/paper-experiments/v2-besu/a05snapshot"
	wire "carbon-chain-lab/paper-experiments/v2-besu/a06cost"
	dm "carbon-chain-lab/paper-experiments/v2-besu/a06dmt"
	"carbon-chain-lab/pkg/mpt"
)

var names = []string{"near31", "far", "target"}
var keys = []string{strings.Repeat("\xff", 31) + "\x00", strings.Repeat("\x40", 32), strings.Repeat("\xff", 32)}

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func insist(x bool, f string, a ...any) {
	if !x {
		panic(fmt.Sprintf(f, a...))
	}
}
func str(n int) string       { return strconv.Itoa(n) }
func integer(s string) int   { n, e := strconv.Atoi(s); must(e); return n }
func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func jsonFile(path string, v any) {
	b, e := json.MarshalIndent(v, "", "  ")
	must(e)
	must(os.WriteFile(path, append(b, '\n'), 0644))
}
func rawFile(path string) []byte { b, e := os.ReadFile(path); must(e); return b }
func eachCSV(path string, fn func([]string)) {
	f, e := os.Open(path)
	must(e)
	defer f.Close()
	r := csv.NewReader(f)
	_, e = r.Read()
	must(e)
	for {
		row, e := r.Read()
		if e == io.EOF {
			break
		}
		must(e)
		fn(row)
	}
}

type logCSV struct {
	f   *os.File
	gz  *gzip.Writer
	buf *bufio.Writer
	csv *csv.Writer
}

func newCSV(path string, header string) *logCSV {
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	must(e)
	l := &logCSV{f: f}
	var dst io.Writer = f
	if strings.HasSuffix(path, ".gz") {
		l.gz, e = gzip.NewWriterLevel(f, gzip.BestSpeed)
		must(e)
		dst = l.gz
	}
	l.buf = bufio.NewWriterSize(dst, 256*1024)
	l.csv = csv.NewWriter(l.buf)
	l.row(strings.Split(header, ",")...)
	return l
}
func (l *logCSV) row(row ...string) { must(l.csv.Write(row)) }
func (l *logCSV) close() {
	l.csv.Flush()
	must(l.csv.Error())
	must(l.buf.Flush())
	if l.gz != nil {
		must(l.gz.Close())
	}
	must(l.f.Close())
}
func (s step) opJSON() any {
	return map[string]any{"logical_series": names[s.series], "cid_hex": hex.EncodeToString([]byte(s.op.CID)), "kind": s.op.Kind, "version": s.op.Version, "after": s.op.After, "relative_time": s.when, "source_record_no": s.mapping, "relative_block_ordinal": s.p, "tx_index": 0, "caller_role": map[string]string{"submit": "proposer", "verify": "verifier", "approve": "regulator_threshold", "reject": "verifier"}[s.op.Kind], "scope": "adapted post-operation fields; relative coordinates; no EVM receipt"}
}

type val struct {
	id         string
	no, scaled int
}
type step struct {
	p, series int
	op        vc.Operation
	when      int
	mapping   int
	want      [][]vc.Row
}
type choice struct{ n, single, swap, drop, foreign int }

func valMap(path string) map[string]val {
	a := map[string]val{}
	eachCSV(path, func(r []string) { a[r[0]+"/"+r[2]] = val{r[4], integer(r[3]), integer(r[5])} })
	return a
}
func choices(path string, L int, m string) map[[2]int]choice {
	a := map[[2]int]choice{}
	eachCSV(path, func(r []string) {
		if r[0] != str(L) || r[1] != m {
			return
		}
		s := slices.Index(names, r[3])
		a[[2]int{integer(r[2]), s}] = choice{integer(r[4]), integer(r[5]), integer(r[6]), integer(r[7]), integer(r[8])}
	})
	return a
}
func expected(series [][]vc.Row) [][]vc.Row {
	out := make([][]vc.Row, len(series))
	for i, rows := range series {
		out[i] = slices.Clone(rows)
		prev := ""
		for j := range out[i] {
			r := &out[i][j]
			r.Payload.PrevHash = prev
			var e error
			prev, e = mpt.VersionHashFieldsV1(r.Payload)
			must(e)
		}
	}
	return out
}
func common(v uint32, from int64) vc.Row {
	return vc.Row{Payload: mpt.VersionedValue{Version: v, ValidFrom: from, ValueDelta: 55, Attr: mpt.FactorAttr{Category: 2, Gas: 3, Sector: 4, Fuel: 5, Technology: 6, ActivityUnit: 7, FactorUnit: 8, SourceType: 9, Level: 10}, AttrCID: "attr", MethHash: "method", Prov: mpt.FactorProv{Publisher: 3, CollectDate: 5, UpdateFreq: 6, Uncertainty: 7, QARecord: "qa", TxHash: "tx"}}, Interval: mpt.Interval{Ver: v, From: from, Owner: 99, Regions: []uint32{2, 3}}, State: mpt.SSubmitted}
}
func workload(L int, m string, vs map[string]val) []step {
	var steps []step
	rr := make([][]vc.Row, 3)
	g := 0
	for s, length := range []int{2, 2, L} {
		prior := 0
		for j := 1; j <= length; j++ {
			g++
			v := uint32(j)
			val := vs[names[s]+"/"+str(j)]
			row := common(v, int64(g*1000+200))
			row.Payload.Value = binary.BigEndian.AppendUint64(nil, uint64(val.scaled))
			row.Payload.Prov.SourceHash = val.id
			rr[s] = append(rr[s], row)
			add := func(kind string, dt int, rs ...vc.Row) {
				steps = append(steps, step{len(steps) + 1, s, vc.Operation{CID: keys[s], Kind: kind, Version: v, After: rs}, g*1000 + dt, val.no, expected(rr)})
			}
			add("submit", 0, row)
			if s == 2 && j > 1 && j < L && (m == "P3" || m == "P2" && j%2 == 1) {
				row.State = mpt.SRejected
				rr[s][j-1] = row
				add("reject", 5, row)
				continue
			}
			row.State = mpt.SVerified
			rr[s][j-1] = row
			add("verify", 5, row)
			row.State = mpt.SApproved
			row.Payload.Prov.VoterSet = "approval"
			rr[s][j-1] = row
			if prior == 0 {
				add("approve", 12, row)
			} else {
				old := rr[s][prior-1]
				old.State = mpt.SArchived
				old.Interval.To = row.Interval.From
				old.Payload.ValidTo = row.Interval.From
				rr[s][prior-1] = old
				add("approve", 12, old, row)
			}
			prior = j
		}
	}
	return steps
}

type store[P any] interface {
	Head() (vc.Snapshot, error)
	Publish(vc.Operation) (vc.Snapshot, error)
	Read(int64) (vc.Snapshot, vc.Series, error)
	ProveVersion(int64, []byte, uint32) (P, error)
	ProveHistory(int64, []byte) (P, error)
	Close() error
}
type api[P any] struct {
	label  string
	open   func(string) (store[P], error)
	one    func(string, []byte, uint32, P) (vc.Row, bool)
	all    func(string, []byte, P) ([]vc.Row, bool)
	put    func(P) ([]byte, error)
	get    func([]byte) (P, error)
	edit   func(P, string, int, uint32) P
	cached bool
}

func vi(cached bool) api[*vc.Proof] {
	return api[*vc.Proof]{"I0", func(p string) (store[*vc.Proof], error) { return vc.Open(p) }, vc.VerifyVersion, vc.VerifyHistory, wire.EncodeVC, wire.DecodeVC, editVC, cached}
}
func di() api[*dm.Proof] {
	return api[*dm.Proof]{"I1", func(p string) (store[*dm.Proof], error) { return dm.Open(p) }, dm.VerifyVersion, dm.VerifyHistory, wire.EncodeDMT, wire.DecodeDMT, editDM, false}
}
func generate[P any](s store[P], pos int, cid []byte, v uint32) (P, error) {
	if v == 0 {
		return s.ProveHistory(int64(pos), cid)
	}
	return s.ProveVersion(int64(pos), cid, v)
}
func verify[P any](a api[P], r string, cid []byte, v uint32, proof P) ([]vc.Row, bool) {
	if v == 0 {
		return a.all(r, cid, proof)
	}
	one, valid := a.one(r, cid, v, proof)
	if !valid {
		return nil, false
	}
	return []vc.Row{one}, true
}
func wantRows(rows []vc.Row, v uint32) []vc.Row {
	if v == 0 {
		return rows
	}
	return rows[v-1 : v]
}
func eqRows(a, b []vc.Row) bool { return reflect.DeepEqual(a, b) }
func qname(v uint32) string {
	if v == 0 {
		return "Q2"
	}
	return "Q1+Q3"
}
func bools(b bool) string {
	if b {
		return "1"
	}
	return "0"
}
func rowStamp(rows []vc.Row) (string, string, string, string, string) {
	b, e := wire.OutputBytes(rows)
	must(e)
	if len(rows) != 1 {
		return digest(b), "", "", "", ""
	}
	r := rows[0]
	return digest(b), str(int(r.State)), fmt.Sprint(r.Interval.From), fmt.Sprint(r.Interval.To), fmt.Sprint(binary.BigEndian.Uint64(r.Payload.Value))
}
func saveP[P any](a api[P], p P, path string) {
	b, e := a.put(p)
	must(e)
	must(os.WriteFile(path, b, 0644))
}
func outname(base string, L int, m string) string {
	return filepath.Join(base, fmt.Sprintf("L%03d-%s", L, m))
}
func publication[P any](s store[P], st []step, base, label string) []string {
	h, e := s.Head()
	must(e)
	roots := []string{h.Root}
	log := newCSV(filepath.Join(base, label+"-roots.csv"), "position,root,kind,series,version")
	log.row("0", h.Root, "genesis", "", "0")
	for _, x := range st {
		o := x.op
		o.Base, o.Position, o.ExpectedRoot = h.Position, h.Position+1, h.Root
		h, e = s.Publish(o)
		must(e)
		insist(int(h.Position) == x.p, "publication position %d", x.p)
		roots = append(roots, h.Root)
		log.row(str(x.p), h.Root, o.Kind, names[x.series], fmt.Sprint(o.Version))
	}
	log.close()
	return roots
}
func rootsFrom(base, label string) []string {
	var out []string
	eachCSV(filepath.Join(base, label+"-roots.csv"), func(r []string) { insist(integer(r[0]) == len(out), "unexpected root order"); out = append(out, r[1]) })
	return out
}
func verifyFileDigest(path string, expected string) {
	insist(digest(rawFile(path)) == expected, "frozen input differs: %s", path)
}
func rowInfo(r []vc.Row) string {
	var parts []string
	for _, x := range r {
		parts = append(parts, fmt.Sprintf("v%d:%d:[%d,%d)", x.Payload.Version, x.State, x.Interval.From, x.Interval.To))
	}
	return strings.Join(parts, ";")
}

var _ = bytes.Equal
