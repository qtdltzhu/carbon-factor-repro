package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"math/big"
	"os"
	"path/filepath"
	"strings"
)

const chainID = 2026111503
const region uint32 = 310000
const industry uint16 = 65535
const cutoff uint64 = 0 /* @CUTOFF@ */
const ev = "@RUNS@/第三批实验_E10-E11_20261115/对照"

var levels = []int{4, 8, 16, 32, 64, 128, 200}
var kinds = []string{"P1", "P3"}
var zero common.Hash
var typ = crypto.Keccak256Hash([]byte("electricity"))
var method = crypto.Keccak256Hash([]byte("batch3-v12-method"))
var cid = crypto.Keccak256Hash(append([]byte{0, 4, 0xba, 0xf0, 0xff, 0xff}, typ.Bytes()...))
var abis = map[string]abi.ABI{}
var bins = map[string][]byte{}
var plan struct {
	Actors    map[string]common.Address
	Governors map[string]map[string]struct {
		Role uint8
		Org  string
	}
	DefaultGovernor string
	Slots           map[string]struct {
		Governor, CID string
		Floor         uint32
		Disabled      bool
		Approved      []struct {
			V        uint32
			Value    uint64
			Owner    string
			State    uint8
			Security bool
		}
	}
	Values map[int]int64
}

type Inst struct {
	Type    string
	Address common.Address
}

var deployed = map[string]Inst{}

func must[T any](v T, e error) T {
	if e != nil {
		panic(e)
	}
	return v
}
func check(e error) {
	if e != nil {
		panic(e)
	}
}
func affirm(b bool, reason string) {
	if !b {
		panic(reason)
	}
}
func save(n string, o any) {
	b := must(json.MarshalIndent(o, "", "  "))
	check(os.WriteFile(filepath.Join(ev, n), b, 0600))
}
func abiData(k, name string, args ...any) []byte { return must(abis[k].Pack(name, args...)) }
func load() {
	check(json.Unmarshal(must(os.ReadFile(filepath.Join(ev, "fixture-plan.json"))), &plan))
	for _, k := range []string{"AuthorityGovernorV2", "G1Safe", "CarbonMatcherV2"} {
		a := must(os.ReadFile(filepath.Join(ev, "build", k+".abi")))
		abis[k] = must(abi.JSON(strings.NewReader(string(a))))
		bins[k] = must(hex.DecodeString(string(must(os.ReadFile(filepath.Join(ev, "build", k+".bin"))))))
	}
	real := []byte{byte(region >> 24), byte((region >> 16) & 255), byte((region >> 8) & 255), byte(region & 255), byte(industry >> 8), byte(industry & 255)}
	affirm(cid == crypto.Keccak256Hash(append(real, typ.Bytes()...)), "CID derivation")
}
func coord(v int) uint64                         { return 0x68010101 + 257*uint64(v) }
func val(v int) *big.Int                         { return big.NewInt(plan.Values[v]) }
func govname(k string) string                    { return "governor/" + k }
func fxname(a string, r, L int, p string) string { return fmt.Sprintf("%s/r%d/L%d/%s", a, r, L, p) }
func e10(a string, r int, first bool) string {
	if first {
		return fmt.Sprintf("%s/r%d/first", a, r)
	}
	return fmt.Sprintf("%s/r%d/terminal", a, r)
}
func calcID(r, L int, p string, j int) common.Hash {
	for salt := 0; ; salt++ {
		s := sha256.Sum256([]byte(fmt.Sprintf("batch3-v12|r=%d|L=%d|path=%s|j=%d|salt=%d", r, L, p, j, salt)))
		ok := true
		for _, b := range s {
			if b == 0 {
				ok = false
				break
			}
		}
		if ok {
			return s
		}
	}
}
func target(t string) Inst { x, ok := deployed[t]; affirm(ok, "missing instance "+t); return x }

var modes = map[string]func(){"prepare": prepare}

func main() {
	load()
	if len(os.Args) != 2 || modes[os.Args[1]] == nil {
		panic("unknown mode")
	}
	modes[os.Args[1]]()
}
