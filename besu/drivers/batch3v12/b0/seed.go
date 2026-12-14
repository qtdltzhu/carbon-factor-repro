package main

import (
	"encoding/hex"
	"fmt"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

type lab struct {
	s    *state.StateDB
	cfg  params.ChainConfig
	seen map[common.Address]map[common.Hash]bool
	logs [][]string
	pub  public
	n    int
}

func local() *lab {
	s, e := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	must(e)
	cc := *params.AllDevChainProtocolChanges
	cc.ChainID = big.NewInt(chainID)
	cc.CancunTime = nil
	cc.PragueTime = nil
	cc.OsakaTime = nil
	l := &lab{s: s, cfg: cc, seen: map[common.Address]map[common.Hash]bool{}, logs: [][]string{{"seq", "fixture", "operation", "role", "contract", "version", "local_timestamp", "success", "calldata_keccak"}}, pub: public{CID: cid, Accounts: addrs, Boundary: map[string]any{}}}
	balance := uint256.MustFromBig(new(big.Int).Exp(big.NewInt(10), big.NewInt(25), nil))
	for _, a := range addrs {
		s.SetBalance(a, balance, tracing.BalanceIncreaseGenesisBalance)
		l.seen[a] = map[common.Hash]bool{}
	}
	return l
}
func (l *lab) tx(dest *common.Address, role, tag, kind string, v int, t uint64, input []byte) (common.Address, *core.ExecutionResult, error) {
	from := addrs[role]
	n := l.s.GetNonce(from)
	to := common.Address{}
	if dest == nil {
		to = crypto.CreateAddress(from, n)
	} else {
		to = *dest
	}
	hooks := &tracing.Hooks{OnStorageChange: func(a common.Address, k, pre, post common.Hash) {
		if l.seen[a] == nil {
			l.seen[a] = map[common.Hash]bool{}
		}
		l.seen[a][k] = true
	}}
	db := state.NewHookedState(l.s, hooks)
	h := common.Hash{}
	b := big.NewInt(int64(l.n + 1))
	ctx := vm.BlockContext{CanTransfer: core.CanTransfer, Transfer: core.Transfer, GetHash: func(uint64) common.Hash { return h }, BlockNumber: b, Time: t, GasLimit: blockCap, Difficulty: big.NewInt(0), BaseFee: big.NewInt(0), Random: &h}
	evm := vm.NewEVM(ctx, db, &l.cfg, vm.Config{})
	tx := types.NewTx(&types.LegacyTx{Nonce: n, To: dest, Data: input, Gas: blockCap, Value: big.NewInt(0), GasPrice: big.NewInt(0)})
	signed, e := types.SignTx(tx, types.NewEIP155Signer(big.NewInt(chainID)), keys[role])
	must(e)
	message, e := core.TransactionToMessage(signed, types.NewEIP155Signer(big.NewInt(chainID)), big.NewInt(0))
	must(e)
	l.s.SetTxContext(signed.Hash(), 0)
	result, e := core.ApplyMessage(evm, message, new(core.GasPool).AddGas(blockCap))
	l.s.Finalise(true)
	l.n++
	if l.seen[to] == nil {
		l.seen[to] = map[common.Hash]bool{}
	}
	success := e == nil && result != nil && !result.Failed()
	l.logs = append(l.logs, []string{fmt.Sprint(l.n), tag, kind, role, to.Hex(), fmt.Sprint(v), fmt.Sprint(t), fmt.Sprint(success), crypto.Keccak256Hash(input).Hex()})
	return to, result, e
}
func (l *lab) strict(dest *common.Address, role, tag, kind string, v int, t uint64, data []byte) common.Address {
	a, r, e := l.tx(dest, role, tag, kind, v, t, data)
	must(e)
	if r.Failed() {
		panic(fmt.Sprintf("prestate %s %s v%d at %d: %v %s", tag, kind, v, t, r.Err, hex.EncodeToString(r.Revert())))
	}
	return a
}
func (l *lab) deploy(name string, t uint64, args ...any) common.Address {
	return l.strict(nil, "admin", name, "CREATE", 0, t, callData(name, "", args...))
}
func (l *lab) newfix(tag, profile string, round, n int, t uint64) fixture {
	rf := l.deploy("FactorRegistryV2", t, l.pub.Governor, big.NewInt(100).Uint64(), uint64(10))
	l.strict(&rf, "admin", tag, "configureFactorType", 0, t, callData("FactorRegistryV2", "configureFactorType", factor, true))
	ma := l.deploy("CarbonMatcherV2", t, l.pub.Governor, rf)
	f := fixture{tag, round, n, rf, ma, profile}
	l.pub.Fixtures = append(l.pub.Fixtures, f)
	return f
}
func (l *lab) def() {
	t := start(1) - 10000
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
		l.strict(&l.pub.Governor, "admin", "governor", "addMember", 0, t+1, callData("AuthorityGovernorV2", "addMember", addrs[k], role, arr("B0-org-"+k)))
	}
	l.strict(&l.pub.Governor, "admin", "governor", "finalizeBootstrap", 0, t+2, callData("AuthorityGovernorV2", "finalizeBootstrap"))
	for r := 1; r <= 5; r++ {
		for _, n := range []int{4, 8, 16, 32, 64, 128, 200} {
			for _, m := range []string{"P1", "P3"} {
				l.newfix(fmt.Sprintf("r%d-L%d-%s", r, n, m), m, r, n, t+3)
			}
		}
		l.newfix(fmt.Sprintf("r%d-E10", r), "E10", r, 190, t+3)
		l.newfix(fmt.Sprintf("r%d-first", r), "first", r, 0, t+3)
	}
}
func (l *lab) bulk() {
	for v := 1; v <= 200; v++ {
		s := start(v)
		for phase := 0; phase < 5; phase++ {
			for _, f := range l.pub.Fixtures {
				if v > f.Length {
					continue
				}
				rejected := f.Profile == "P3" && v != 1 && v != f.Length
				role, k, dt := "expertP", "propose", uint64(150)
				var b []byte
				if phase == 0 {
					b = propose(v, s)
				} else if rejected {
					if phase != 1 {
						continue
					}
					role, k, dt = "expertV", "reject", 145
					b = lawful(k, v)
				} else if phase == 1 {
					role, k, dt = "expertV", "verify", 145
					b = lawful(k, v)
				} else {
					role, k, dt = fmt.Sprintf("reg%d", phase-1), "vote", uint64(140-5*(phase-2))
					b = lawful(k, v)
				}
				l.strict(&f.Registry, role, f.Label, k, v, s-dt, b)
			}
		}
		if v%25 == 0 {
			fmt.Println("legal seed", v, l.n)
		}
	}
}
func (l *lab) export(prefix string) {
	type acct struct {
		Balance string            `json:"balance"`
		Nonce   string            `json:"nonce"`
		Code    string            `json:"code,omitempty"`
		Storage map[string]string `json:"storage,omitempty"`
	}
	alloc := map[string]acct{}
	for a, slots := range l.seen {
		code := l.s.GetCode(a)
		s := map[string]string{}
		for k := range slots {
			x := l.s.GetState(a, k)
			if x != (common.Hash{}) {
				s[k.Hex()] = x.Hex()
			}
		}
		c := ""
		if len(code) > 0 {
			c = hexutil.Encode(code)
		}
		alloc[a.Hex()] = acct{hexutil.EncodeBig(l.s.GetBalance(a).ToBig()), hexutil.EncodeUint64(l.s.GetNonce(a)), c, s}
	}
	out := filepath.Join(root, prefix)
	must(os.MkdirAll(out, 0755))
	write(filepath.Join(out, "alloc.json"), map[string]any{"alloc": alloc})
	l.pub.EVMCalls = l.n
	write(filepath.Join(out, "public.json"), l.pub)
	gzrows(filepath.Join(out, "legal-local-actions.csv.gz"), l.logs)
	write(filepath.Join(out, "status.json"), map[string]any{"status": "ready", "alloc_sha256": hash(read(filepath.Join(out, "alloc.json"))), "public_accounts_or_contracts": len(alloc), "local_signed_calls": l.n, "prep": "signed EIP155 transaction ApplyMessage at original 30M, actual constructors and ABI; storage keys observed on state hooks, values read from the native final StateDB; no manual factor-slot injection; local gas never counted as network measurement", "utc": time.Now().UTC()})
}
