package contracts_test

import (
	"context"
	"crypto/ecdsa"
	"math/big"
	"testing"
	"time"

	agv2 "carbon-chain-lab/contracts/generated/authoritygovernorv2"
	cmv2 "carbon-chain-lab/contracts/generated/carbonmatcherv2"
	frv2 "carbon-chain-lab/contracts/generated/factorregistryv2"

	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient/simulated"
)

const v2VotingWindow uint64 = 100
const v2ActivationDelay uint64 = 10

type v2Account struct {
	key  *ecdsa.PrivateKey
	addr common.Address
}

type v2Fixture struct {
	t       *testing.T
	backend *simulated.Backend
	client  simulated.Client
	chainID *big.Int

	admin       v2Account
	expert      v2Account
	reviewer    v2Account
	regulators  []v2Account
	enterprise  v2Account
	enterprise2 v2Account
	replacement v2Account
	extra       v2Account

	govAddr common.Address
	gov     *agv2.AuthorityGovernorV2
	regAddr common.Address
	reg     *frv2.FactorRegistryV2
	mat     *cmv2.CarbonMatcherV2
}

func newV2Fixture(t *testing.T) *v2Fixture {
	t.Helper()
	accounts := []v2Account{}
	for i := 0; i < 10; i++ {
		accounts = append(accounts, newAccount(t))
	}

	alloc := core.GenesisAlloc{}
	for _, account := range accounts {
		alloc[account.addr] = types.Account{Balance: new(big.Int).Mul(big.NewInt(1000), big.NewInt(1e18))}
	}
	backend := simulated.NewBackend(alloc, simulated.WithBlockGasLimit(30_000_000))
	client := backend.Client()
	chainID, err := client.ChainID(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	fx := &v2Fixture{
		t:           t,
		backend:     backend,
		client:      client,
		chainID:     chainID,
		admin:       accounts[0],
		expert:      accounts[1],
		reviewer:    accounts[2],
		regulators:  accounts[3:6],
		enterprise:  accounts[6],
		enterprise2: accounts[7],
		replacement: accounts[8],
		extra:       accounts[9],
	}

	govAddr, tx, gov, err := agv2.DeployAuthorityGovernorV2(fx.auth(fx.admin), client)
	if err != nil {
		t.Fatal(err)
	}
	fx.mine(tx, err)

	regAddr, tx, reg, err := frv2.DeployFactorRegistryV2(fx.auth(fx.admin), client, govAddr, v2VotingWindow, v2ActivationDelay)
	if err != nil {
		t.Fatal(err)
	}
	fx.mine(tx, err)

	_, tx, mat, err := cmv2.DeployCarbonMatcherV2(fx.auth(fx.admin), client, govAddr, regAddr)
	if err != nil {
		t.Fatal(err)
	}
	fx.mine(tx, err)

	fx.govAddr = govAddr
	fx.gov = gov
	fx.regAddr = regAddr
	fx.reg = reg
	fx.mat = mat

	fx.mine(gov.AddMember(fx.auth(fx.admin), fx.expert.addr, 2, orgHash("expert-a")))
	fx.mine(gov.AddMember(fx.auth(fx.admin), fx.reviewer.addr, 2, orgHash("expert-b")))
	for i, regAcct := range fx.regulators {
		fx.mine(gov.AddMember(fx.auth(fx.admin), regAcct.addr, 3, orgHash("regulator-"+string(rune('a'+i)))))
	}
	fx.mine(gov.AddMember(fx.auth(fx.admin), fx.enterprise.addr, 4, orgHash("enterprise-a")))
	fx.mine(gov.AddMember(fx.auth(fx.admin), fx.enterprise2.addr, 4, orgHash("enterprise-b")))

	return fx
}

func newFinalizedV2Fixture(t *testing.T) *v2Fixture {
	t.Helper()
	fx := newV2Fixture(t)
	fx.mine(fx.gov.FinalizeBootstrap(fx.auth(fx.admin)))
	return fx
}

func newAccount(t *testing.T) v2Account {
	t.Helper()
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return v2Account{key: key, addr: crypto.PubkeyToAddress(key.PublicKey)}
}

func (fx *v2Fixture) auth(account v2Account) *bind.TransactOpts {
	auth, err := bind.NewKeyedTransactorWithChainID(account.key, fx.chainID)
	if err != nil {
		fx.t.Fatal(err)
	}
	auth.GasLimit = 8_000_000
	return auth
}

func (fx *v2Fixture) mine(tx *types.Transaction, err error) *types.Receipt {
	fx.t.Helper()
	if err != nil {
		fx.t.Fatal(err)
	}
	fx.backend.Commit()
	rc, err := bind.WaitMined(context.Background(), fx.client, tx)
	if err != nil {
		fx.t.Fatal(err)
	}
	if rc.Status != types.ReceiptStatusSuccessful {
		fx.t.Fatalf("tx %s failed with status %d", tx.Hash(), rc.Status)
	}
	return rc
}

func hashOf(value string) [32]byte {
	return crypto.Keccak256Hash([]byte(value))
}

func orgHash(value string) [32]byte {
	return hashOf("org:" + value)
}

// The previous receipt can be visible before the simulated pool drops the mined
// transaction. AdjustTime rejects that case before sealing or changing time.
func (fx *v2Fixture) advanceClock(delta time.Duration) error {
	deadline := time.Now().Add(2 * time.Second)
	for {
		err := fx.backend.AdjustTime(delta)
		if err == nil || err.Error() != "could not adjust time on non-empty block" || time.Now().After(deadline) {
			return err
		}
		time.Sleep(time.Millisecond)
	}
}
