package main

import (
	"bytes"
	"compress/gzip"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/binary"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const output = "@RUNS@/第三批实验_E10-E11_20261115/B0"
const chainID = 2026111503
const blockCap = 30_000_000

var root = filepath.Clean(output)
var arts = map[string]abi.ABI{}
var bins = map[string][]byte{}
var values []int
var keyroles = []string{"admin", "expertP", "expertV", "reg1", "reg2", "reg3", "enterprise"}
var keys = map[string]*ecdsa.PrivateKey{}
var addrs = map[string]common.Address{}
var factor = crypto.Keccak256Hash([]byte("electricity"))
var method = crypto.Keccak256Hash([]byte("batch3-v12-method"))
var cid common.Hash
var empty common.Hash

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func chk(v bool, s string) {
	if !v {
		panic(s)
	}
}
func read(path string) []byte { b, e := os.ReadFile(path); must(e); return b }
func write(path string, v any) {
	b, e := json.MarshalIndent(v, "", "  ")
	must(e)
	must(os.MkdirAll(filepath.Dir(path), 0755))
	must(os.WriteFile(path, append(b, '\n'), 0600))
}
func parse(p string, v any)    { must(json.Unmarshal(read(p), v)) }
func hash(b []byte) string     { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func arr(s string) common.Hash { return crypto.Keccak256Hash([]byte(s)) }
func start(v int) uint64       { return 0x68010101 + 257*uint64(v) }
func value(v int) *big.Int {
	if v > len(values) {
		return big.NewInt(int64(values[(v-1)%93]))
	}
	return big.NewInt(int64(values[v-1]))
}
func initInfo() {
	for _, n := range []string{"AuthorityGovernorV2", "FactorRegistryV2", "CarbonMatcherV2", "B0CountView"} {
		p := filepath.Join(root, "build", n)
		a, e := abi.JSON(bytes.NewReader(read(p + ".abi")))
		must(e)
		arts[n] = a
		b, e := hex.DecodeString(string(read(p + ".bin")))
		must(e)
		bins[n] = b
	}
	parse(filepath.Join(root, "build", "values.json"), &values)
	prefix := binary.BigEndian.AppendUint32(nil, 310000)
	prefix = binary.BigEndian.AppendUint16(prefix, 65535)
	cid = crypto.Keccak256Hash(prefix, factor[:])
}
func readKeys(create bool) {
	p := filepath.Join(os.Getenv("LOCALAPPDATA"), "CarbonIndexBatch3", "B0-only"+os.Getenv("B0_KEY_SUFFIX"))
	must(os.MkdirAll(p, 0700))
	pm := map[string]string{}
	for _, k := range keyroles {
		f := filepath.Join(p, k+".key")
		if _, e := os.Stat(f); os.IsNotExist(e) && create {
			sk, e := crypto.GenerateKey()
			must(e)
			must(crypto.SaveECDSA(f, sk))
		}
		sk, e := crypto.LoadECDSA(f)
		must(e)
		keys[k] = sk
		addrs[k] = crypto.PubkeyToAddress(sk.PublicKey)
		pm[k] = addrs[k].Hex()
	}
	if create {
		write(filepath.Join(root, "public-accounts"+os.Getenv("B0_KEY_SUFFIX")+".json"), pm)
	}
}

type fixture struct {
	Label             string
	Round, Length     int
	Registry, Matcher common.Address
	Profile           string
}
type public struct {
	Governor, Counter common.Address
	CID               common.Hash
	Fixtures          []fixture
	Accounts          map[string]common.Address
	EVMCalls          int
	Boundary          map[string]any
}

func callData(n, m string, args ...any) []byte {
	a := arts[n]
	b, e := a.Pack(m, args...)
	must(e)
	if m == "" {
		return append(append([]byte(nil), bins[n]...), b...)
	}
	return b
}
func propose(v int, s uint64) []byte {
	return callData("FactorRegistryV2", "propose", uint32(310000), uint16(65535), factor, value(v), uint64(55), method, s, empty)
}
func lawful(k string, v int) []byte {
	switch k {
	case "verify":
		return callData("FactorRegistryV2", "verify", cid, uint32(v))
	case "reject":
		return callData("FactorRegistryV2", "reject", cid, uint32(v), "scenario reject")
	case "vote":
		return callData("FactorRegistryV2", "vote", cid, uint32(v), true)
	}
	panic(k)
}
func id(r, l int, path string, j int) common.Hash {
	for salt := 0; ; salt++ {
		a := sha256.Sum256([]byte(fmt.Sprintf("batch3-v12|r=%d|L=%d|path=%s|j=%d|salt=%d", r, l, path, j, salt)))
		if !bytes.Contains(a[:], []byte{0}) {
			return a
		}
	}
}
func calc(i common.Hash, t uint64) []byte {
	return callData("CarbonMatcherV2", "matchAndCalculate", i, uint32(310000), uint16(65535), factor, t, big.NewInt(100))
}
func atoi(s string) int { v, e := strconv.Atoi(s); must(e); return v }
func gzrows(path string, rs [][]string) {
	must(os.MkdirAll(filepath.Dir(path), 0755))
	f, e := os.Create(path)
	must(e)
	z := gzip.NewWriter(f)
	w := csv.NewWriter(z)
	must(w.WriteAll(rs))
	w.Flush()
	must(w.Error())
	must(z.Close())
	must(f.Close())
}

var _ = strings.TrimSpace
