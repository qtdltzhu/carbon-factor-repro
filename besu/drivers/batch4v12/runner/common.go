package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rpc"
	"golang.org/x/sys/windows"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"
)

//go:embed matcher.abi.json
var ABI []byte
var ab abi.ABI
var rawRoot = "@RUNS@/第四批实验_E12_20261115"
var dest = filepath.Join(rawRoot, "采集")

const chain = 2026111504
const gasCap = 2_200_000
const perReq = 90 * time.Second
const pollInterval = 200 * time.Millisecond

func ck(x bool, msg string) {
	if !x {
		panic(msg)
	}
}
func must(e error) {
	if e != nil {
		panic(e)
	}
}
func read(p string) []byte {
	b, e := os.ReadFile(p)
	must(e)
	return bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})
}
func parse(p string, v any) { must(json.Unmarshal(read(p), v)) }
func save(p string, v any) {
	b, e := json.MarshalIndent(v, "", "  ")
	must(e)
	must(os.WriteFile(p+".partial", append(b, '\n'), 0600))
	must(os.Rename(p+".partial", p))
}
func short(e error) string {
	if e == nil {
		return ""
	}
	a := e.Error()
	if len(a) > 600 {
		return a[:600]
	}
	return a
}
func hash(b []byte) string            { x := sha256.Sum256(b); return hex.EncodeToString(x[:]) }
func pk(m string, args ...any) []byte { b, e := ab.Pack(m, args...); must(e); return b }

type timer struct {
	p        *windows.LazyProc
	hz, base int64
	UTC      string
}

func (t *timer) ticks() int64 {
	var x int64
	r, _, e := t.p.Call(uintptr(unsafe.Pointer(&x)))
	if r == 0 {
		panic(e)
	}
	return x
}
func (t *timer) ns() int64 { x := t.ticks() - t.base; return x/t.hz*1e9 + (x%t.hz)*1e9/t.hz }
func qclock() *timer {
	d := windows.NewLazySystemDLL("kernel32.dll")
	t := &timer{p: d.NewProc("QueryPerformanceCounter")}
	f := d.NewProc("QueryPerformanceFrequency")
	r, _, e := f.Call(uintptr(unsafe.Pointer(&t.hz)))
	if r == 0 {
		panic(e)
	}
	t.base = t.ticks()
	t.UTC = time.Now().UTC().Format(time.RFC3339Nano)
	return t
}

type stream struct {
	mu   sync.Mutex
	file *os.File
	w    *bufio.Writer
	enc  *json.Encoder
	n    int
}

func openStream(p string) *stream {
	f, e := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(e)
	s := &stream{file: f, w: bufio.NewWriterSize(f, 64*1024)}
	s.enc = json.NewEncoder(s.w)
	return s
}
func (s *stream) line(v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	must(s.enc.Encode(v))
	s.n++
	if s.n%16 == 0 {
		must(s.w.Flush())
	}
}
func (s *stream) close() { s.mu.Lock(); defer s.mu.Unlock(); must(s.w.Flush()); must(s.file.Close()) }

type cell struct {
	Phase   string         `json:"phase"`
	Round   int            `json:"round"`
	Arm     string         `json:"arm"`
	C       int            `json:"concurrency"`
	D       int            `json:"depth"`
	Address common.Address `json:"address"`
	Signer  common.Address `json:"signer"`
	Key     string         `json:"key_alias"`
	Org     common.Hash    `json:"org"`
}
type fixture struct {
	Governor common.Address `json:"governor"`
	Registry common.Address `json:"registry"`
	CID      common.Hash    `json:"cid"`
	Cells    []cell         `json:"cells"`
}
type runtimeConf struct {
	c                   cell
	mirror              common.Address
	caller              *ecdsa.PrivateKey
	mh                  common.Hash
	head, height        string
	genesis             string
	T                   uint64
	V                   int
	Value               int64
	num, den            int
	clk                 *timer
	a, b                *rpc.Client
	art                 fixture
	endpoint, serviceEP string
}

func transport(max int) *http.Client {
	return &http.Client{Transport: &http.Transport{Proxy: nil, DisableCompression: true, ForceAttemptHTTP2: false, MaxConnsPerHost: max, MaxIdleConnsPerHost: max, MaxIdleConns: max, IdleConnTimeout: 90 * time.Second}, Timeout: 0}
}
func client(port int, max int) *rpc.Client {
	ck(port == 39545 || port == 39546, "isolated RPC only")
	r, e := rpc.DialOptions(context.Background(), fmt.Sprintf("http://127.0.0.1:%d", port), rpc.WithHTTPClient(transport(max)))
	must(e)
	return r
}
func raw(ctx context.Context, cli *rpc.Client, m string, args ...any) (json.RawMessage, error) {
	var v json.RawMessage
	e := cli.CallContext(ctx, &v, m, args...)
	return v, e
}
func ch(ctx context.Context, c *rpc.Client, dst, who common.Address, data []byte, block any) ([]byte, error) {
	var b hexutil.Bytes
	e := c.CallContext(ctx, &b, "eth_call", map[string]any{"to": dst, "from": who, "data": hexutil.Encode(data), "gas": hexutil.EncodeUint64(gasCap)}, block)
	return b, e
}
func getCount(r *runtimeConf, b string) uint64 {
	ctx, c := context.WithTimeout(context.Background(), 5*time.Second)
	defer c()
	var n hexutil.Uint64
	must(r.a.CallContext(ctx, &n, "eth_getTransactionCount", r.c.Signer, b))
	return uint64(n)
}
func elapsed(start, end int64) float64 { return float64(end-start) / 1e6 }
func ranked(x []int64) any {
	if len(x) == 0 {
		return nil
	}
	sort.Slice(x, func(i, j int) bool { return x[i] < x[j] })
	return float64(x[(95*len(x)+99)/100-1]) / 1e6
}
func idmake(c cell, s string, idx int) common.Hash {
	for k := 0; ; k++ {
		h := sha256.Sum256([]byte(fmt.Sprintf("v12-E12|%s|%d|%s|%d|%d|%s|%d|%d", c.Phase, c.Round, c.Arm, c.C, c.D, s, idx, k)))
		if bytes.IndexByte(h[:], 0) < 0 {
			return h
		}
	}
}
func init()                 { var e error; ab, e = abi.JSON(strings.NewReader(string(ABI))); must(e) }
func decBig(v any) *big.Int { return v.(*big.Int) }

var _ = crypto.Keccak256Hash
