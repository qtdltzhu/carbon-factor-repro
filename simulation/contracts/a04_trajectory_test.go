package contracts_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/ethereum/go-ethereum/ethclient"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	agv2 "carbon-chain-lab/contracts/generated/authoritygovernorv2"
	cmv2 "carbon-chain-lab/contracts/generated/carbonmatcherv2"
	frv2 "carbon-chain-lab/contracts/generated/factorregistryv2"
	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient/simulated"
)

// A thin transport seam leaves simulated EVM execution real while exercising
// capture's error paths and the two-header binding.
type a04CaptureClient struct {
	simulated.Client
	headerCalls, failHeader           int
	changeHash, wrongNumber, failCall bool
}

func (c *a04CaptureClient) HeaderByNumber(ctx context.Context, n *big.Int) (*types.Header, error) {
	c.headerCalls++
	if c.headerCalls == c.failHeader {
		return nil, fmt.Errorf("capture header transport sentinel")
	}
	h, err := c.Client.HeaderByNumber(ctx, n)
	if err == nil && c.headerCalls == 2 {
		h = types.CopyHeader(h)
		if c.changeHash {
			h.Time++
		}
		if c.wrongNumber {
			h.Number = new(big.Int).Add(h.Number, big.NewInt(1))
		}
	}
	return h, err
}
func (c *a04CaptureClient) CallContract(ctx context.Context, msg ethereum.CallMsg, n *big.Int) ([]byte, error) {
	if c.failCall {
		return nil, fmt.Errorf("capture getter transport sentinel")
	}
	return c.Client.CallContract(ctx, msg, n)
}

func a04FreezeHistory(h a04History, proposed, approved []string) a04History {
	h.ExpectedProposed = append(append([]string{}, h.ExpectedProposed...), proposed...)
	h.ExpectedApproved = append(append([]string{}, h.ExpectedApproved...), approved...)
	h.ObservedProposed = append([]string{}, h.ObservedProposed...)
	h.ObservedApproved = append([]string{}, h.ObservedApproved...)
	h.Facts = append([]a04HistoryFact{}, h.Facts...)
	return h
}
func a04ObserveReceipt(fx *v2Fixture, scope a04Scope, receipt *types.Receipt, h *a04History) error {
	if receipt == nil || h == nil || receipt.BlockNumber == nil {
		return fmt.Errorf("receipt history requires mined receipt and ledger")
	}
	ctx := context.Background()
	actual, err := fx.client.TransactionReceipt(ctx, receipt.TxHash)
	if err != nil {
		return fmt.Errorf("receipt history provenance: %w", err)
	}
	if actual == nil || actual.BlockHash != receipt.BlockHash || actual.BlockNumber == nil || actual.BlockNumber.Cmp(receipt.BlockNumber) != 0 || actual.Status != receipt.Status || !reflect.DeepEqual(actual.Logs, receipt.Logs) {
		return fmt.Errorf("receipt history provenance mismatch")
	}
	header, err := fx.client.HeaderByNumber(ctx, receipt.BlockNumber)
	if err != nil {
		return fmt.Errorf("receipt history header: %w", err)
	}
	if header == nil || header.Number == nil || header.Number.Cmp(receipt.BlockNumber) != 0 || header.Hash() != receipt.BlockHash {
		return fmt.Errorf("receipt history header mismatch")
	}
	if receipt.Status != types.ReceiptStatusSuccessful {
		return nil
	}
	proposedID := common.HexToHash("0x7f843665dee391ed8b4c7d4d81f1ac6902411225925ecb8a8234b8204a149456")
	approvedID := common.HexToHash("0x760d5ba3458decf2e47cd1dd86cd123439d66b144292c4c9aeb14d4c165baa90")
	names := map[[32]byte]string{}
	for name, cid := range scope.Series {
		names[cid] = name
	}
	// Decode into a detached accumulator; any bad log leaves both ledgers intact.
	next := a04FreezeHistory(*h, nil, nil)
	for _, log := range receipt.Logs {
		if log == nil {
			return fmt.Errorf("receipt history nil log")
		}
		if log.Address != scope.Contracts[1] || len(log.Topics) == 0 || (log.Topics[0] != proposedID && log.Topics[0] != approvedID) {
			continue
		}
		if log.Removed || log.BlockHash != receipt.BlockHash || log.BlockNumber != receipt.BlockNumber.Uint64() || log.TxHash != receipt.TxHash {
			return fmt.Errorf("receipt history log provenance mismatch")
		}
		var cid [32]byte
		var version uint32
		kind := "Proposed"
		if log.Topics[0] == proposedID {
			event, e := fx.reg.ParseProposed(*log)
			if e != nil {
				return fmt.Errorf("receipt history Proposed: %w", e)
			}
			cid, version = event.Cid, event.Version
		} else {
			event, e := fx.reg.ParseApproved(*log)
			if e != nil {
				return fmt.Errorf("receipt history Approved: %w", e)
			}
			cid, version = event.Cid, event.Version
			kind = "Approved"
		}
		name := names[cid]
		if name == "" || version == 0 {
			return fmt.Errorf("receipt history undeclared CID/version")
		}
		key := name + "/" + fmt.Sprint(version)
		for _, fact := range next.Facts {
			if fact.Kind == kind && fact.Key == key {
				return fmt.Errorf("receipt history duplicate %s %s", kind, key)
			}
		}
		if kind == "Proposed" {
			next.ObservedProposed = append(next.ObservedProposed, key)
		} else {
			next.ObservedApproved = append(next.ObservedApproved, key)
		}
		next.Facts = append(next.Facts, a04HistoryFact{Key: key, Kind: kind, Emitter: log.Address.Hex(), Mined: true, Status: receipt.Status, Time: header.Time, BlockHash: header.Hash().Hex(), Complete: true})
	}
	*h = next
	return nil
}

// Scope is frozen before a write. Organization IDs are their public bytes so
// the same identity can be used by F1's independent packed vote formulas.
type a04Scope struct {
	Series        map[string][32]byte
	Versions      map[string][]uint32
	Actors        map[string]common.Address
	Organizations map[string][32]byte
	Proposals     map[string]*big.Int
	Records       map[string]a04RecordIdentity
	FactorTypes   [][32]byte
	Contracts     [3]common.Address
}

func a04Capture(t *testing.T, fx *v2Fixture, number *big.Int, scope a04Scope) (a04Snapshot, error) {
	t.Helper()
	s := a04Snapshot{Origin: "simulated", SpecID: a04Spec, Scope: []string{}, Raw: map[string]string{}, Manifest: map[string][]string{}, RecordKeys: map[string]a04RecordIdentity{}, Errors: []string{}}
	failed := func(path string, err error) { s.Errors = append(s.Errors, fmt.Sprintf("%s: %v", path, err)) }
	done := func() (a04Snapshot, error) {
		if len(s.Errors) > 0 {
			return s, fmt.Errorf("capture: %s", strings.Join(s.Errors, "; "))
		}
		s.Complete = true
		return s, nil
	}
	if number == nil || number.Sign() < 0 {
		failed("block_number", fmt.Errorf("explicit nonnegative block required"))
		return done()
	}
	number = new(big.Int).Set(number)
	ctx := context.Background()
	header, err := fx.client.HeaderByNumber(ctx, number)
	if err != nil {
		failed("header.initial", err)
		return done()
	}
	if header == nil || header.Number == nil || header.Number.Cmp(number) != 0 {
		failed("header.initial", fmt.Errorf("requested block mismatch"))
		return done()
	}
	s.BlockNumber, s.BlockHash, s.Time = number.String(), header.Hash().Hex(), header.Time
	chainID, err := fx.client.ChainID(ctx)
	if err != nil {
		failed("chain_id", err)
		return done()
	}
	if chainID == nil || chainID.Sign() < 0 {
		failed("chain_id", fmt.Errorf("missing chain identity"))
		return done()
	}
	s.ChainID = chainID.String()
	if scope.Contracts[0] != fx.govAddr || scope.Contracts[1] != fx.regAddr {
		failed("contracts", fmt.Errorf("fixture governor/registry address mismatch"))
		return done()
	}
	for i, address := range scope.Contracts {
		s.Contracts[i] = address.Hex()
		if address == (common.Address{}) {
			failed(fmt.Sprintf("contracts.%d", i), fmt.Errorf("zero deployment identity"))
			continue
		}
		code, e := fx.client.CodeAt(ctx, address, number)
		if e != nil {
			failed(fmt.Sprintf("contracts.%d.code", i), e)
		} else if len(code) == 0 {
			failed(fmt.Sprintf("contracts.%d.code", i), fmt.Errorf("no deployed code at block"))
		}
	}
	if len(s.Errors) > 0 {
		return done()
	}
	gov, err := agv2.NewAuthorityGovernorV2(scope.Contracts[0], fx.client)
	if err != nil {
		failed("governor.binding", err)
		return done()
	}
	reg, err := frv2.NewFactorRegistryV2(scope.Contracts[1], fx.client)
	if err != nil {
		failed("registry.binding", err)
		return done()
	}
	mat, err := cmv2.NewCarbonMatcherV2(scope.Contracts[2], fx.client)
	if err != nil {
		failed("matcher.binding", err)
		return done()
	}
	opts := &bind.CallOpts{Context: ctx, BlockNumber: number}
	actorNames := map[common.Address]string{}
	orgNames := map[[32]byte]string{}
	cidNames := map[[32]byte]string{}
	for name, address := range scope.Actors {
		if name == "" || address == (common.Address{}) || actorNames[address] != "" {
			failed("scope.actors", fmt.Errorf("invalid or duplicate actor %q", name))
		}
		actorNames[address] = name
	}
	for name, hash := range scope.Organizations {
		if hash == ([32]byte{}) || name != hex.EncodeToString(hash[:]) || orgNames[hash] != "" {
			failed("scope.organizations", fmt.Errorf("organization key must be unique canonical public hash: %q", name))
		}
		orgNames[hash] = name
	}
	for name, hash := range scope.Series {
		if name == "" || hash == ([32]byte{}) || cidNames[hash] != "" {
			failed("scope.series", fmt.Errorf("invalid or duplicate CID %q", name))
		}
		cidNames[hash] = name
	}
	if len(scope.FactorTypes) == 0 {
		failed("scope.factor_types", fmt.Errorf("explicit configured type scope required"))
	}
	if len(s.Errors) > 0 {
		return done()
	}
	for _, category := range []string{"series", "versions", "actors", "organizations", "proposals", "records", "votes", "config", "lists", "other", "factor_types"} {
		s.Manifest[category] = []string{}
	}
	keys := func(v any) []string {
		x := reflect.ValueOf(v)
		names := []string{}
		for _, k := range x.MapKeys() {
			names = append(names, k.String())
		}
		sort.Strings(names)
		return names
	}
	// Flatten only raw ABI values. Zero sentinels match F1's explicit default
	// contract; immutable public binding bytes retain their full widths.
	var scalar func(string, reflect.Value) string
	scalar = func(path string, v reflect.Value) string {
		field := path[strings.LastIndex(path, ".")+1:]
		if v.Type() == reflect.TypeOf((*big.Int)(nil)) {
			if v.IsNil() {
				failed(path, fmt.Errorf("nil integer"))
				return ""
			}
			return new(big.Int).Set(v.Interface().(*big.Int)).String()
		}
		if v.Type() == reflect.TypeOf(common.Address{}) {
			address := v.Interface().(common.Address)
			if strings.HasPrefix(path, "config.") {
				return address.Hex()
			}
			if address == (common.Address{}) {
				return "0"
			}
			name := actorNames[address]
			if name == "" {
				failed(path, fmt.Errorf("undeclared actor %s", address.Hex()))
			}
			return name
		}
		if v.Type() == reflect.TypeOf([32]byte{}) {
			hash := v.Interface().([32]byte)
			if field == "factorType" || field == "voteAcc" {
				return hex.EncodeToString(hash[:])
			}
			if hash == ([32]byte{}) {
				return "0"
			}
			if field == "org" || field == "lastOrg" || field == "orgIdHash" || field == "ownerOrgIdHash" || field == "initiatorOrgIdHash" || field == "targetOrgIdHash" {
				name := orgNames[hash]
				if name == "" {
					failed(path, fmt.Errorf("undeclared organization %x", hash))
				}
				return name
			}
			return hex.EncodeToString(hash[:])
		}
		switch v.Kind() {
		case reflect.Bool:
			return fmt.Sprint(v.Bool())
		case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			return fmt.Sprint(v.Uint())
		}
		failed(path, fmt.Errorf("unsupported raw ABI value %s", v.Type()))
		return ""
	}
	put := func(path string) func(any, error) {
		return func(value any, e error) {
			if e != nil {
				failed(path, e)
				return
			}
			s.Raw[path] = scalar(path, reflect.ValueOf(value))
		}
	}
	tuple := func(prefix string) func(any, error) {
		return func(value any, e error) {
			if e != nil {
				failed(prefix, e)
				return
			}
			v := reflect.ValueOf(value)
			for i := 0; i < v.NumField(); i++ {
				name := v.Type().Field(i).Name
				name = strings.ToLower(name[:1]) + name[1:]
				s.Raw[prefix+name] = scalar(prefix+name, v.Field(i))
			}
		}
	}
	put("global.bootstrapFinished")(gov.BootstrapFinished(opts))
	put("global.currentMembershipEpoch")(gov.CurrentMembershipEpoch(opts))
	put("global.regulatorCount")(gov.RegulatorCount(opts))
	put("global.nextMemberProposalId")(gov.NextMemberProposalId(opts))
	put("config.registryGovernor")(reg.Gov(opts))
	put("config.matcherGovernor")(mat.Gov(opts))
	put("config.matcherRegistry")(mat.Reg(opts))
	put("config.votingWindow")(reg.VotingWindow(opts))
	put("config.activationDelay")(reg.ActivationDelay(opts))
	for path, want := range map[string]string{"config.registryGovernor": scope.Contracts[0].Hex(), "config.matcherGovernor": scope.Contracts[0].Hex(), "config.matcherRegistry": scope.Contracts[1].Hex()} {
		if s.Raw[path] != want {
			failed(path, fmt.Errorf("deployment reference mismatch: %s", s.Raw[path]))
		}
	}
	for _, typ := range scope.FactorTypes {
		name := hex.EncodeToString(typ[:])
		s.Manifest["factor_types"] = append(s.Manifest["factor_types"], name)
		put("config.registry.predefinedFactorTypes." + name + ".enabled")(reg.PredefinedFactorTypes(opts, typ))
		put("config.registry.supportedFactorTypes." + name + ".enabled")(reg.SupportedFactorTypes(opts, typ))
	}
	for _, name := range keys(scope.Actors) {
		address := scope.Actors[name]
		s.Manifest["actors"] = append(s.Manifest["actors"], name)
		s.Raw[name+".address"] = hex.EncodeToString(address[:])
		put(name + ".role")(gov.RoleOf(opts, address))
		put(name + ".org")(gov.OrgIdHashOf(opts, address))
		put(name + ".lastOrg")(gov.LastOrgIdHashOf(opts, address))
		put(name + ".securityDisabled")(gov.SecurityDisabled(opts, address))
		tuple(name + ".membership.")(gov.RegulatorMembershipOf(opts, address))
	}
	for _, name := range keys(scope.Organizations) {
		hash := scope.Organizations[name]
		s.Manifest["organizations"] = append(s.Manifest["organizations"], name)
		s.Raw["org."+name+".hash"] = hex.EncodeToString(hash[:])
		put("owner." + name)(gov.OrgOwnerOf(opts, hash))
	}
	for _, name := range keys(scope.Series) {
		cid := scope.Series[name]
		s.Scope = append(s.Scope, name)
		s.Manifest["series"] = append(s.Manifest["series"], name)
		s.Raw[name+".cidHash"] = hex.EncodeToString(cid[:])
		put(name + ".latestVer")(reg.LatestVer(opts, cid))
		put(name + ".pendingVersion")(reg.PendingVersion(opts, cid))
		put(name + ".latestEffectiveVer")(reg.LatestEffectiveVer(opts, cid))
		put(name + ".cidSecurityStatus")(reg.CidSecurityStatus(opts, cid))
		put(name + ".recoveryFloorVersion")(reg.RecoveryFloorVersion(opts, cid))
		tuple(name + ".A.")(reg.PendingCIDAction(opts, cid))
		latest, parseErr := new(big.Int).SetString(s.Raw[name+".latestVer"], 10)
		if !parseErr || latest.BitLen() > 32 {
			failed(name+".latestVer", fmt.Errorf("invalid latest version"))
			continue
		}
		if latest.Uint64() > uint64(len(scope.Versions[name])) {
			failed(name+".versions", fmt.Errorf("declared scope omits historical versions"))
			continue
		}
		versions := map[uint32]bool{}
		for _, v := range scope.Versions[name] {
			if v == 0 {
				failed(name+".versions", fmt.Errorf("zero scoped version"))
			}
			versions[v] = true
		}
		for v := uint64(1); v <= latest.Uint64(); v++ {
			if !versions[uint32(v)] {
				failed(name+".versions", fmt.Errorf("version %d absent from frozen scope", v))
			}
		}
		ordered := []int{}
		for v := range versions {
			ordered = append(ordered, int(v))
		}
		sort.Ints(ordered)
		for _, v := range ordered {
			version := uint32(v)
			num := fmt.Sprint(version)
			s.Manifest["versions"] = append(s.Manifest["versions"], name+"/"+num)
			tuple(name + ".F." + num + ".")(reg.Factors(opts, cid, version))
			tuple(name + ".B." + num + ".")(reg.VoteBox(opts, cid, version))
			tuple(name + ".P." + num + ".")(reg.EmergencyPause(opts, cid, version))
			put(name + ".pausedAt." + num)(reg.PausedAt(opts, cid, version))
			for _, a := range keys(scope.Actors) {
				path := name + ".B." + num + ".voted." + a
				s.Manifest["votes"] = append(s.Manifest["votes"], path)
				put(path)(reg.Voted(opts, cid, version, scope.Actors[a]))
			}
			for _, g := range keys(scope.Organizations) {
				path := name + ".B." + num + ".votedOrg." + g
				s.Manifest["votes"] = append(s.Manifest["votes"], path)
				put(path)(reg.VotedOrg(opts, cid, version, scope.Organizations[g]))
			}
		}
	}
	for _, name := range keys(scope.Proposals) {
		id := scope.Proposals[name]
		if id == nil || id.Sign() < 0 {
			failed(name, fmt.Errorf("invalid proposal ID"))
			continue
		}
		s.Manifest["proposals"] = append(s.Manifest["proposals"], name)
		tuple(name + ".")(gov.MemberProposals(opts, id))
		for _, g := range keys(scope.Organizations) {
			path := name + ".votedOrg." + g
			s.Manifest["votes"] = append(s.Manifest["votes"], path)
			put(path)(gov.MemberProposalVotedOrg(opts, id, scope.Organizations[g]))
		}
	}
	for _, name := range keys(scope.Records) {
		identity := scope.Records[name]
		org, ok := scope.Organizations[identity.Org]
		id, e := a04Bytes(identity.CalculationID, 32)
		if !ok || org == ([32]byte{}) || e != nil {
			failed(name, fmt.Errorf("record requires frozen nonzero org and raw ID"))
			continue
		}
		key, e := a04CalculationKey(hex.EncodeToString(org[:]), identity.CalculationID)
		if e != nil || key != identity.Key {
			failed(name, fmt.Errorf("record key mismatch"))
			continue
		}
		var calculationID, calculationKey [32]byte
		copy(calculationID[:], id)
		keyBytes, _ := hex.DecodeString(key)
		copy(calculationKey[:], keyBytes)
		s.Manifest["records"] = append(s.Manifest["records"], name)
		s.RecordKeys[name] = identity
		tuple(name + ".")(mat.GetCalculationRecordByOrg(opts, org, calculationID))
		put(name + ".processed")(mat.ProcessedCalculations(opts, calculationKey))
	}
	count, e := reg.CidCount(opts)
	if e != nil {
		failed("cidCount", e)
	} else if count == nil || !count.IsUint64() || count.Uint64() > uint64(len(scope.Series)) {
		failed("cidCount", fmt.Errorf("list exceeds declared CID scope"))
	} else {
		s.Raw["cidCount"] = count.String()
		list := []string{}
		for i := 0; i < len(scope.Series); i++ {
			path := fmt.Sprintf("cidAt.%d", i)
			s.Manifest["lists"] = append(s.Manifest["lists"], path)
			if uint64(i) >= count.Uint64() {
				s.Raw[path] = "0"
				continue
			}
			cid, e := reg.CidAt(opts, big.NewInt(int64(i)))
			if e != nil {
				failed(path, e)
				continue
			}
			name := cidNames[cid]
			if name == "" {
				failed(path, fmt.Errorf("undeclared listed CID %x", cid))
			}
			s.Raw[path] = name
			list = append(list, name)
		}
		s.Raw["list"] = strings.Join(list, ",")
	}
	for path := range s.Raw {
		if strings.HasPrefix(path, "config.") || strings.HasPrefix(path, "global.") {
			s.Manifest["config"] = append(s.Manifest["config"], path)
		}
	}
	sort.Strings(s.Manifest["config"])
	s.Manifest["lists"] = append(s.Manifest["lists"], "cidCount", "list")
	end, e := fx.client.HeaderByNumber(ctx, number)
	if e != nil {
		failed("header.final", e)
	} else if end == nil || end.Number == nil || end.Number.Cmp(number) != 0 {
		failed("header.final", fmt.Errorf("requested block mismatch"))
	} else {
		s.EndBlockHash = end.Hash().Hex()
		if s.EndBlockHash != s.BlockHash {
			failed("header.final", fmt.Errorf("block hash changed"))
		}
	}
	return done()
}

func a04RunStep(st a04Step, before a04Snapshot, execute func(a04Step) (a04Snapshot, a04OperationResult, error)) error {
	st = a04Clone(st)
	st.Before = a04Clone(before.Raw)
	after, result, err := execute(a04Clone(st))
	if err != nil {
		return fmt.Errorf("step %s operation: %w", st.ID, err)
	}
	violations := a04CheckDelta(st, before, after, result)
	if len(violations) > 0 {
		return fmt.Errorf("step %s: %+v", st.ID, violations)
	}
	return nil
}

// C01 is deliberately finite: every vote and rejected write has its own row.
func a04C01Steps(t0 uint64, typ string) []a04Step {
	if t0 > ^uint64(0)-5111 {
		return nil
	}
	a, b, c := t0+1110, t0+3110, t0+5110
	out := []a04Step{}
	add := func(kind, cid, version, actor string, from uint64) {
		s := a04Step{ID: fmt.Sprintf("s%02d", len(out)+1), Kind: kind, CID: cid, Version: version, Actor: actor, Outcome: "success", Window: 100, Inputs: map[string]string{"regionCode": "110000", "industryCode": "8", "factorType": typ, "validFrom": a04Dec(from), "value": "10000", "valueDelta": "0", "methHash": "", "ownerOrgIdHash": "0"}}
		if cid == "Cprime" {
			s.Inputs["regionCode"] = "120000"
		} else if version != "" {
			s.Inputs["value"] = a04Dec(4000 + 1000*a04Uint(version))
		}
		if kind == "D24" {
			s.Outcome = "reject"
			s.Inputs["expectedRevert"] = "REG:pending version exists"
		}
		if kind == "D25" {
			s.Outcome = "time"
			s.TimeMin = c + 1
		}
		out = append(out, s)
	}
	p := func(cid, v string, from uint64) { add("D01", cid, v, "P", from) }
	verify := func(cid, v string) { add("D02", cid, v, "Q", 0) }
	votes := func(cid, v, previous string) {
		add("D03", cid, v, "R0", 0)
		add("D03", cid, v, "R1", 0)
		add("D04", cid, v, "R2", 0)
		out[len(out)-1].Previous = previous
		out[len(out)-1].NoPrevious = previous == ""
	}
	p("C", "1", a)
	verify("C", "1")
	votes("C", "1", "")
	p("C", "2", b+200)
	add("D24", "C", "3", "P", b+400)
	p("Cprime", "1", a+100)
	add("D05", "C", "2", "Q", 0)
	p("C", "3", b+400)
	verify("C", "3")
	add("D06", "C", "3", "R0", 0)
	p("C", "4", b)
	verify("C", "4")
	verify("Cprime", "1")
	votes("Cprime", "1", "")
	votes("C", "4", "1")
	p("C", "5", c)
	verify("C", "5")
	votes("C", "5", "4")
	add("D25", "C", "", "", 0)
	for i, ts := range []uint64{a, b, c, a - 1} {
		kind := "D23"
		if i == 3 {
			kind = "D24"
		}
		add(kind, "C", "", "U", 0)
		s := &out[len(out)-1]
		s.Record = fmt.Sprintf("H%d", i)
		if kind == "D24" {
			s.Inputs["expectedRevert"] = "MATCH:no live factor covers (t,s)"
		}
		s.Query = a04Query{CID: "C", Caller: "U", Surface: "commit", ActivityTs: ts, ActivityData: big.NewInt(2)}
	}
	method := hashOf("a04-c01-method")
	for i := range out {
		out[i].Inputs["methHash"] = hex.EncodeToString(method[:])
	}
	return out
}

func a04DecodeLogs(fx *v2Fixture, scope a04Scope, receipt *types.Receipt, record string) ([]a04Event, error) {
	out := []a04Event{}
	regABI, e := frv2.FactorRegistryV2MetaData.GetAbi()
	if e != nil {
		return nil, e
	}
	govABI, _ := agv2.AuthorityGovernorV2MetaData.GetAbi()
	matABI, e := cmv2.CarbonMatcherV2MetaData.GetAbi()
	if e != nil {
		return nil, e
	}
	for _, log := range receipt.Logs {
		contractABI := regABI
		if log.Address == scope.Contracts[2] {
			contractABI = matABI
		} else if log.Address == scope.Contracts[0] {
			contractABI = govABI
		} else if log.Address != scope.Contracts[1] {
			return nil, fmt.Errorf("undeclared log emitter %s", log.Address)
		}
		if len(log.Topics) == 0 {
			return nil, fmt.Errorf("anonymous log")
		}
		event, e := contractABI.EventByID(log.Topics[0])
		if e != nil {
			return nil, e
		}
		values := map[string]interface{}{}
		if e = event.Inputs.NonIndexed().UnpackIntoMap(values, log.Data); e != nil {
			return nil, e
		}
		indexed := abi.Arguments{}
		for _, arg := range event.Inputs {
			if arg.Indexed {
				indexed = append(indexed, arg)
			}
		}
		if e = abi.ParseTopicsIntoMap(values, indexed, log.Topics[1:]); e != nil {
			return nil, e
		}
		fields := map[string]string{}
		cidName := ""
		version := ""
		for name, value := range values {
			if event.Name == "EmissionCalculatedV2" {
				switch name {
				case "enterprise":
					name = "enterpriseAddress"
				case "enterpriseOrgIdHash":
					name = "orgIdHash"
				case "matchedVersion":
					name = "factorVersion"
				}
			}
			if name == "cid" && event.Name != "EmissionCalculatedV2" {
				for alias, cid := range scope.Series {
					if cid == value {
						cidName = alias
					}
				}
				continue
			}
			if name == "version" {
				version = fmt.Sprint(value)
				continue
			}
			switch v := value.(type) {
			case common.Address:
				fields[name] = "0"
				if v != (common.Address{}) {
					fields[name] = ""
					for alias, address := range scope.Actors {
						if address == v {
							fields[name] = alias
						}
					}
					if fields[name] == "" {
						return nil, fmt.Errorf("unknown event actor")
					}
				}
			case [32]byte:
				fields[name] = hex.EncodeToString(v[:])
				if v == ([32]byte{}) && (name == "ownerOrgIdHash" || name == "orgIdHash") {
					fields[name] = "0"
				}
			default:
				fields[name] = fmt.Sprint(value)
			}
		}
		key := cidName + "/" + version
		if version == "" {
			key = cidName
		}
		if log.Address == scope.Contracts[0] {
			switch event.Name {
			case "MemberAddressChanged":
				key = fields["oldMember"] + "/" + fields["newMember"]
				delete(fields, "oldMember")
				delete(fields, "newMember")
			case "OrgBound", "MemberAdded", "MemberRevoked":
				key = fields["member"]
				delete(fields, "member")
			default:
				key = fields["proposalId"]
				delete(fields, "proposalId")
			}
		}
		if event.Name == "EmissionCalculatedV2" {
			key = record
		}
		out = append(out, a04Event{log.Address.Hex(), event.Name, key, fields})
	}
	return out, nil
}

func a04C01ExpectedEvents(st a04Step, b a04Snapshot) []a04Event {
	key := st.CID + "/" + st.Version
	event := func(kind, key string, fields map[string]string) a04Event {
		return a04Event{b.Contracts[1], kind, key, fields}
	}
	f := st.CID + ".F." + st.Version + "."
	box := st.CID + ".B." + st.Version + "."
	switch st.Kind {
	case "D01":
		return []a04Event{event("Proposed", key, map[string]string{"factorType": st.Inputs["factorType"], "regionCode": st.Inputs["regionCode"], "industryCode": st.Inputs["industryCode"], "proposer": st.Actor, "ownerOrgIdHash": "0", "validFrom": st.Inputs["validFrom"]})}
	case "D02":
		return []a04Event{event("Verified", key, map[string]string{"deadline": "$T+100", "nSnap": b.Raw["global.regulatorCount"], "tauSnap": "3", "membershipEpoch": b.Raw["global.currentMembershipEpoch"]})}
	case "D05":
		return []a04Event{event("Rejected", key, map[string]string{"reason": "expert rejected"})}
	case "D03", "D04", "D06":
		yes, no := a04Uint(b.Raw[box+"agreeVotes"]), a04Uint(b.Raw[box+"rejectVotes"])
		approve := st.Kind != "D06"
		if approve {
			yes++
		} else {
			no++
		}
		out := []a04Event{event("Voted", key, map[string]string{"voter": st.Actor, "voterOrgIdHash": st.Org, "approve": fmt.Sprint(approve), "agreeVotes": a04Dec(yes), "rejectVotes": a04Dec(no), "tauSnap": "3"})}
		if st.Kind == "D06" {
			return append(out, event("Rejected", key, map[string]string{"reason": "approval threshold unreachable"}))
		}
		if st.Kind == "D04" {
			if !st.NoPrevious {
				old := st.CID + "/" + st.Previous
				out = append(out, event("Archived", old, map[string]string{"validTo": b.Raw[f+"validFrom"], "reasonHash": a04Zero, "regulator": "0"}), event("NormalVersionArchived", old, map[string]string{"validTo": b.Raw[f+"validFrom"]}))
			}
			out = append(out, event("Approved", key, map[string]string{"validFrom": b.Raw[f+"validFrom"]}))
		}
		return out
	case "D23":
		want := a04Evaluate(b, st.History, st.Query)
		if want.ExpectedTuple == nil {
			return nil
		}
		cid, request, _ := a04Request(st.Inputs["regionCode"], st.Inputs["industryCode"], st.Inputs["factorType"], st.Query.ActivityTs, st.Query.ActivityData)
		fields := map[string]string{"factorVersion": a04Dec(want.ExpectedTuple.Version), "emissionX1e4": new(big.Int).Mul(st.Query.ActivityData, want.ExpectedTuple.Value).String(), "requestHash": request, "activityData": st.Query.ActivityData.String(), "orgIdHash": st.Org, "enterpriseAddress": st.Actor, "cid": cid, "calculatedAt": "$T", "calculationId": st.Query.CalculationID}
		return []a04Event{{b.Contracts[2], "EmissionCalculatedV2", st.Record, fields}}
	}
	return []a04Event{}
}

func a04C01Queries(t0 uint64) []struct {
	Method string
	Query  a04Query
} {
	if t0 > ^uint64(0)-5111 {
		return nil
	}
	times := []uint64{}
	for _, v := range []uint64{t0 + 1110, t0 + 1210, t0 + 3110, t0 + 3310, t0 + 3510, t0 + 5110} {
		times = append(times, v-1, v, v+1)
	}
	times = append(times, t0+2110, t0+4110, ^uint64(0)) // Last slot is labeled NOW and resolved at the observed header.
	out := []struct {
		Method string
		Query  a04Query
	}{}
	for _, cid := range []string{"C", "Cprime"} {
		for _, caller := range []string{"A", "P", "R0", "U", "V", "Z"} {
			for _, ts := range times {
				for _, method := range []string{"FindMatch", "CurrentEffectiveVersion", "EstimateEmission"} {
					surface := "registry"
					if method == "EstimateEmission" {
						surface = "estimate"
					}
					out = append(out, struct {
						Method string
						Query  a04Query
					}{method, a04Query{CID: cid, Caller: caller, Surface: surface, ActivityTs: ts, ActivityData: big.NewInt(2)}})
				}
			}
		}
	}
	return out
}
func a04C01Actual(fx *v2Fixture, scope a04Scope, s a04Snapshot, q a04Query, method string) (a04Actual, *string, error) {
	n, _ := new(big.Int).SetString(s.BlockNumber, 10)
	opts := &bind.CallOpts{Context: context.Background(), BlockNumber: n, From: scope.Actors[q.Caller]}
	actual := a04Actual{Surface: q.Surface, BlockHash: s.BlockHash}
	var err error
	var emission *string
	switch method {
	case "FindMatch":
		v, e := fx.reg.FindMatch(opts, scope.Series[q.CID], q.ActivityTs, scope.Actors[q.Caller])
		actual.Version = uint64(v.MatchedVersion)
		actual.Value = v.FactorValue
		err = e
	case "CurrentEffectiveVersion":
		v, e := fx.reg.CurrentEffectiveVersion(opts, scope.Series[q.CID], q.ActivityTs, scope.Actors[q.Caller])
		actual.Version = uint64(v.MatchedVersion)
		actual.Value = v.FactorValue
		err = e
	case "EstimateEmission":
		region := uint32(110000)
		if q.CID == "Cprime" {
			region = 120000
		}
		v, e := fx.mat.EstimateEmission(opts, region, 8, scope.FactorTypes[0], q.ActivityTs, q.ActivityData)
		actual.Version = uint64(v.MatchedVersion)
		actual.Value = v.FactorValue
		if e == nil && v.EmissionX1e4 != nil {
			x := v.EmissionX1e4.String()
			emission = &x
		}
		err = e
	default:
		return actual, nil, fmt.Errorf("unknown query method")
	}
	if err != nil {
		actual.Error = err.Error()
		if !strings.Contains(err.Error(), "execution reverted") {
			actual.ErrorSource = "rpc"
			return actual, emission, err
		}
	}
	return actual, emission, nil
}

func TestA04Trajectories(t *testing.T) {
	for _, c := range []string{"C01", "C02", "C03", "C04", "C05", "C06", "C07", "C08", "C09"} {
		c := c
		t.Run(c, func(t *testing.T) {
			for _, id := range a04TrajectoryIDs() {
				if id[0] != c {
					continue
				}
				if id[1] == "main" {
					a04RunTrajectory(t, c, "main", nil)
				} else {
					branch := id[1]
					t.Run(branch, func(t *testing.T) { a04RunTrajectory(t, c, branch, nil) })
				}
			}
		})
	}
}
func a04RunTrajectory(t *testing.T, caseID, branchID string, loaded *a04Replay) a04Replay {
	directory := os.Getenv("A04_OUT_DIR")
	runID := os.Getenv("A04_RUN_ID")
	stageID := os.Getenv("A04_STAGE_ID")
	if directory == "" || runID == "" || (stageID != "smoke" && stageID != "trajectories" && stageID != "replay") {
		t.Fatal("C01 requires explicit A04_OUT_DIR, A04_RUN_ID and smoke stage")
	}
	manifest, err := a04C01Identity(directory, runID, stageID)
	if err != nil {
		t.Fatal(err)
	}
	fx, scope, actors, before, closeFixture := a04TrajectoryFixture(t)
	defer closeFixture()
	ctx := context.Background()
	typ := scope.FactorTypes[0]
	t0 := before.Time
	text := func(v [32]byte) string { return hex.EncodeToString(v[:]) }
	steps := a04TrajectorySteps(caseID, branchID, t0, text(typ))
	if caseID != "C01" {
		if caseID == "C08" {
			scope.Proposals["M.1"] = big.NewInt(1)
		}
		for _, st := range steps {
			if st.Record != "" {
				if _, ok := scope.Records[st.Record]; !ok {
					org := orgHash("enterprise-a")
					if st.Actor == "V" {
						org = orgHash("enterprise-b")
					}
					id := hashOf("a04-" + caseID + "-" + branchID + "-" + st.Record)
					key, _ := a04CalculationKey(text(org), text(id))
					scope.Records[st.Record] = a04RecordIdentity{text(org), text(id), key}
				}
			}
		}
		before, err = a04Capture(t, fx, new(big.Int).SetUint64(a04Uint(before.BlockNumber)), scope)
		if err != nil {
			t.Fatal(err)
		}
	}
	anchors := map[string]uint64{"T0": t0}
	loadedQueries := map[string]a04Query{}
	if loaded != nil {
		for _, e := range loaded.Events {
			if (e.Kind == "query" || e.Kind == "query_not_run") && e.Query != nil {
				loadedQueries[e.QueryID] = a04Clone(*e.Query)
			}
		}
		var source []a04Step
		for _, e := range loaded.Events {
			if (e.Kind == "step_started" || e.Kind == "step_not_run") && e.Step != nil {
				source = append(source, a04Clone(*e.Step))
			}
		}
		if len(source) != len(steps) {
			t.Fatal("replay missing declared steps")
		}
		for i := range source {
			if caseID == "C01" {
				oldT0 := loaded.Events[0].Snapshot.Time
				shift := func(v uint64) uint64 {
					if v == 0 {
						return 0
					}
					return t0 + (v - oldT0)
				}
				source[i].Inputs["validFrom"] = a04Dec(shift(a04Uint(source[i].Inputs["validFrom"])))
				source[i].TimeMin = shift(source[i].TimeMin)
				source[i].Query.ActivityTs = shift(source[i].Query.ActivityTs)
			}
			source[i].Before = nil
			source[i].History = a04History{}
			source[i].Events = nil
			source[i].Votes = nil
			steps[i] = source[i]
		}
	}

	history := a04Hist(nil, nil)
	history.Complete = true
	replay := a04Replay{Schema: a04EvidenceSchema, SpecID: a04Spec, RunID: runID, StageID: stageID, SourceSHA256: manifest.SourceSHA256, CaseID: caseID, BranchID: branchID, StepQueries: map[string][]string{}}
	base := func(kind, stepID, queryID string) a04EvidenceEvent {
		e := a04EvidenceEvent{Schema: a04EvidenceSchema, RunID: runID, StageID: stageID, CaseID: caseID, BranchID: branchID, Kind: kind, StepID: stepID, QueryID: queryID, Complete: true}
		if loaded != nil {
			e.SourceRef = &a04SourceRef{loaded.RunID, loaded.StageID, loaded.CaseID, loaded.BranchID, stepID, queryID}
		}
		return e
	}
	for i, s := range steps {
		matrix := a04TrajectoryStepQueries(caseID, branchID, t0, i)
		replay.StepIDs = append(replay.StepIDs, s.ID)
		for j, q := range matrix {
			id := fmt.Sprintf("%s/q%04d/%s", s.ID, j+1, q.Method)
			replay.QueryIDs = append(replay.QueryIDs, id)
			replay.StepQueries[s.ID] = append(replay.StepQueries[s.ID], id)
		}
	}
	initial := base("initial", "", "")
	initial.Snapshot = &before
	initial.History = &history
	replay.Events = append(replay.Events, a04Clone(initial))
	leaf := filepath.Join(directory, "traces", caseID)
	if branchID != "main" {
		leaf = filepath.Join(leaf, branchID)
	}
	if err = os.MkdirAll(leaf, 0700); err != nil {
		t.Fatal(err)
	}
	journal, err := os.OpenFile(filepath.Join(leaf, "runtime.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	sink := a04Journal{journal}
	if err = sink.Append(initial); err != nil {
		t.Fatal(err)
	}
	appendEvent := func(event a04EvidenceEvent) {
		replay.Events = append(replay.Events, a04Clone(event))
		if e := sink.Append(event); e != nil {
			t.Fatal(e)
		}
	}
	failedStep, failedQuery, failure := "", "", ""
	votes := map[string][]a04Vote{}
	for stepIndex, declared := range steps {
		matrix := a04TrajectoryStepQueries(caseID, branchID, t0, stepIndex)
		if failure != "" {
			e := base("step_not_run", declared.ID, "")
			e.Step = &declared
			e.QueryIDs = replay.StepQueries[declared.ID]
			e.NotRun = &a04NotRun{failedStep, failedQuery, failure}
			appendEvent(e)
			for j, id := range e.QueryIDs {
				q := base("query_not_run", declared.ID, id)
				query := matrix[j].Query
				if loaded != nil {
					var ok bool
					query, ok = loadedQueries[id]
					if !ok {
						t.Fatal("source missing query declaration")
					}
					query.ActivityTs = matrix[j].Query.ActivityTs
				}
				q.Query = &query
				q.NotRun = e.NotRun
				appendEvent(q)
			}
			continue
		}
		st := a04Clone(declared)
		if caseID != "C01" {
			st, err = a04ResolveTrajectoryStep(st, before, anchors)
			if err != nil {
				t.Fatal(err)
			}
		}
		st.Before = a04Clone(before.Raw)
		st.History = a04Clone(history)
		st.Org = before.Raw[st.Actor+".org"]
		if caseID == "C08" && st.Actor == "R0" {
			st.Org = text(orgHash("regulator-a"))
		}
		if st.Kind == "D17" || st.Kind == "D18" || st.Kind == "D19" {
			st.Org = text(orgHash("enterprise-a"))
		}
		if st.Kind == "D22" {
			st.Org = text(orgHash("regulator-a"))
		}
		st.Inputs["actorAddress"] = before.Raw[st.Actor+".address"]
		st.Inputs["firstCID"] = fmt.Sprint(before.Raw[st.CID+".latestVer"] == "0")
		st.Votes = a04Clone(votes[st.CID+"/"+st.Version])
		if st.Kind == "D21" {
			st.Votes = a04Clone(votes["member/"+st.Proposal])
		}
		if st.Record != "" {
			identity := scope.Records[st.Record]
			st.Query.CalculationID = identity.CalculationID
			st.Inputs["calculationId"] = identity.CalculationID
			st.Inputs["calculationKey"] = identity.Key
			st.Inputs["orgBytes"] = identity.Org
		}
		st.Events = a04TrajectoryExpectedEvents(st, before)
		started := base("step_started", st.ID, "")
		started.Complete = false
		started.Step = &st
		started.Before = &before
		started.QueryIDs = replay.StepQueries[st.ID]
		appendEvent(started)
		nextHistory := a04Clone(history)
		if st.Kind == "D01" {
			nextHistory = a04FreezeHistory(nextHistory, []string{st.CID + "/" + st.Version}, nil)
		}
		if st.Kind == "D04" {
			nextHistory = a04FreezeHistory(nextHistory, nil, []string{st.CID + "/" + st.Version})
		}
		result := a04OperationResult{Origin: "simulated", Events: []a04Event{}}
		var tx *types.Transaction
		var receipt *types.Receipt
		var opErr error
		rawReason := ""
		public := &a04PublicOperation{}
		var after a04Snapshot
		stepErr := a04RunStep(st, before, func(frozen a04Step) (a04Snapshot, a04OperationResult, error) {
			if st.Kind == "D25" {
				opErr = fx.advanceClock(time.Duration(st.TimeMin-before.Time) * time.Second)
				result.ObservedOutcome = "time"
			} else {
				auth := fx.auth(actors[st.Actor])
				auth.GasLimit = 8000000
				version := uint32(a04Uint(st.Version))
				cid := scope.Series[st.CID]
				_ = version
				_ = cid
				tx, opErr = a04SendOperation(fx, scope, st, auth)

				if tx != nil {
					encoded, encodeErr := tx.MarshalBinary()
					if encodeErr != nil {
						opErr = encodeErr
					} else {
						public.Transaction = hex.EncodeToString(encoded)
						public.Hash = tx.Hash().Hex()
						public.Sender = actors[st.Actor].addr.Hex()
						public.Calldata = hex.EncodeToString(tx.Data())
					}
				}
				if opErr == nil {
					fx.backend.Commit()
					receipt, opErr = fx.client.TransactionReceipt(ctx, tx.Hash())
				}
				if opErr == nil {
					receiptBytes, encodeErr := json.Marshal(receipt)
					if encodeErr != nil {
						return before, result, encodeErr
					}
					public.Receipt = string(receiptBytes)
					hash := tx.Hash().Hex()
					result.Tx = &hash
					result.Receipt = &receipt.Status
					result.Mined = true
					result.ObservedOutcome = "success"
					if receipt.Status == 0 {
						result.ObservedOutcome = "reject"
						returned, reason := fx.client.CallContract(ctx, ethereum.CallMsg{From: actors[st.Actor].addr, To: tx.To(), Gas: tx.Gas(), Data: tx.Data()}, receipt.BlockNumber)
						public.RevertBasis = "auxiliary receipt-block eth_call; receipt proves rejection; call diagnoses same scoped business state"
						public.RevertBlock = receipt.BlockNumber.String()
						public.RevertFrom = actors[st.Actor].addr.Hex()
						public.RevertTo = tx.To().Hex()
						public.RevertInput = hex.EncodeToString(tx.Data())
						public.RevertGas = a04Dec(tx.Gas())
						public.RevertReturn = hex.EncodeToString(returned)
						public.RevertDecodeSource = "ethclient.RevertErrorData; ABI Error(string) / Panic(uint256)"
						if reason != nil {
							public.RevertError = reason.Error()
							if data, ok := ethclient.RevertErrorData(reason); ok {
								public.RevertData = hex.EncodeToString(data)
							}
							rawReason = public.RevertBasis + ": " + reason.Error()
						}
					}
					result.Events, opErr = a04DecodeLogs(fx, scope, receipt, st.Record)
					if opErr == nil {
						opErr = a04ObserveReceipt(fx, scope, receipt, &nextHistory)
					}
				}
			}
			header, e := fx.client.HeaderByNumber(ctx, nil)
			if e != nil || header == nil || header.Number == nil {
				after = a04Snapshot{Origin: "simulated", SpecID: a04Spec, Errors: []string{fmt.Sprintf("after header: %v", e)}}
				opErr = fmt.Errorf("after header observation: %v", e)
			} else {
				after, e = a04Capture(t, fx, header.Number, scope)
				if e != nil {
					opErr = fmt.Errorf("after capture: %w", e)
				}
			}
			result.Time = after.Time
			if st.Kind == "D22" {
				result.MemberBoundaries = []a04MemberBoundary{{st.Target, after.Raw[st.Target+".membership.orgIdHash"], a04Uint(after.Raw[st.Target+".membership.joinedEpoch"]), a04Uint(after.Raw[st.Target+".membership.leftEpoch"])}, {st.Replacement, after.Raw[st.Replacement+".membership.orgIdHash"], a04Uint(after.Raw[st.Replacement+".membership.joinedEpoch"]), a04Uint(after.Raw[st.Replacement+".membership.leftEpoch"])}}
			}
			return after, result, opErr
		})
		_ = stepErr // Structured violations are retained below.
		completed := base("step_completed", st.ID, "")
		completed.Step = &st
		completed.Before = &before
		completed.After = &after
		completed.History = &nextHistory
		completed.Result = &result
		if st.Kind != "D25" {
			completed.PublicOperation = public
		}
		completed.QueryIDs = replay.StepQueries[st.ID]
		completed.Header = &a04EvidenceHeader{after.BlockNumber, after.BlockHash, after.Time}
		completed.ReceiptCheck = "checked"
		if st.Kind == "D25" {
			completed.ReceiptCheck = "not_applicable"
		}
		completed.OriginalError = rawReason
		completed.FieldDiff = map[string][2]string{}
		for k, v := range before.Raw {
			if after.Raw[k] != v {
				completed.FieldDiff[k] = [2]string{v, after.Raw[k]}
			}
		}
		if opErr != nil {
			a04ObservationFailure(&completed, opErr)
		} else {
			completed.Violations = append(a04CheckDelta(st, before, after, result), a04CheckState(after, nextHistory)...)
			if st.Kind == "D24" {
				if reasonErr := a04CheckRevert(st, public); reasonErr != nil {
					completed.Violations = append(completed.Violations, a04V("I09", "revert_reason", st.Inputs["expectedRevert"], public.RevertError, reasonErr.Error()))
				}
			}
			if len(completed.Violations) > 0 {
				completed.FailureType = "state_delta_mismatch"
				if a04LateWindow(st, before, after.Time) {
					completed.FailureType = "harness_timing_failure"
				}
				completed.OriginalError = fmt.Sprint(completed.Violations)
			}
		}
		if !after.Complete {
			completed.Result = nil
			completed.Header = nil
			completed.ReceiptCheck = "observation_failed"
		}
		if completed.FailureType == "" {
			if recordErr := a04TrajectoryRecord(caseID, st, after); recordErr != nil {
				completed.FailureType = "state_delta_mismatch"
				completed.OriginalError = recordErr.Error()
			}
		}
		if completed.FailureType == "" {
			if provenanceErr := a04CheckPublicOperation(completed); provenanceErr != nil {
				a04ObservationFailure(&completed, provenanceErr)
			}
		}
		appendEvent(completed)
		if completed.FailureType != "" {
			failedStep = st.ID
			failure = completed.OriginalError
		}
		anchors[st.ID] = after.Time
		if st.Kind == "D08" {
			anchors["pause"] = after.Time
		}
		if st.Kind == "D12" || st.Kind == "D13" {
			anchors["action"] = after.Time + 100
		}
		if name := st.Inputs["anchor"]; name != "" {
			anchors[name] = a04Uint(st.Inputs["validFrom"])
		}
		history = nextHistory
		before = after
		if st.Kind == "D20" || st.Kind == "D21" {
			votes["member/"+st.Proposal] = append(votes["member/"+st.Proposal], a04Vote{st.Org, st.Inputs["actorAddress"], true})
		}
		if st.Kind == "D03" || st.Kind == "D04" || st.Kind == "D06" {
			votes[st.CID+"/"+st.Version] = append(votes[st.CID+"/"+st.Version], a04Vote{st.Org, st.Inputs["actorAddress"], st.Kind != "D06"})
		}
		for j, decl := range matrix {
			id := replay.StepQueries[st.ID][j]
			if failure != "" {
				q := base("query_not_run", st.ID, id)
				query := decl.Query
				if loaded != nil {
					var ok bool
					query, ok = loadedQueries[id]
					if !ok {
						t.Fatal("source missing query declaration")
					}
					query.ActivityTs = decl.Query.ActivityTs
				}
				q.Query = &query
				q.NotRun = &a04NotRun{failedStep, failedQuery, failure}
				appendEvent(q)
				continue
			}
			query := decl.Query
			if loaded != nil {
				var ok bool
				query, ok = loadedQueries[id]
				if !ok {
					t.Fatal("source missing query declaration")
				}
				query = a04Clone(query)
				query.ActivityTs = decl.Query.ActivityTs
			}
			if caseID != "C01" {
				var timeErr error
				query.ActivityTs, timeErr = a04TrajectoryQueryTimeFor(caseID, branchID, decl.Query.ActivityTs, after, anchors)
				if timeErr != nil {
					t.Fatal(timeErr)
				}
			}
			if query.ActivityTs == ^uint64(0) {
				query.ActivityTs = after.Time
			}
			want := a04Evaluate(after, history, query)
			actual, emission, e := a04C01Actual(fx, scope, after, query, decl.Method)
			q := base("query", st.ID, id)
			q.Query = &query
			q.Expected = &want
			q.Actual = &actual
			q.EmissionX1e4 = emission
			comparison := a04Compare(want, actual)
			if emissionErr := a04CheckEstimate(query, want, actual, emission); emissionErr != nil {
				e = emissionErr
			}
			if e != nil || comparison.Status != "match" || len(want.Violations) > 0 {
				q.FailureType = "match_mismatch"
				q.OriginalError = fmt.Sprintf("%v %+v %+v", e, comparison, want.Violations)
				failedStep = st.ID
				failedQuery = id
				failure = q.OriginalError
			}
			appendEvent(q)
		}
	}
	if err = journal.Close(); err != nil {
		t.Fatal(err)
	}
	a04WriteC01(t, directory, leaf, replay)
	if failure != "" && loaded == nil {
		t.Fatalf("%s/%s %s %s: %s", caseID, branchID, failedStep, failedQuery, failure)
	}
	return replay
}

func a04C01Identity(directory, runID, stageID string) (a04StageManifest, error) {
	var m a04StageManifest
	if !filepath.IsAbs(directory) || runID == "" || (stageID != "smoke" && stageID != "trajectories" && stageID != "replay") {
		return m, fmt.Errorf("explicit absolute smoke identity required")
	}
	p, err := os.ReadFile(filepath.Join(directory, "manifest.json"))
	if err != nil {
		return m, err
	}
	if err = a04StrictJSON(p, &m); err != nil {
		return m, err
	}
	if m.RunID != runID || m.StageID != stageID || m.OutputPath != "stages/"+stageID || filepath.Base(directory) != stageID || filepath.Base(filepath.Dir(directory)) != "stages" || !filepath.IsAbs(m.SourceRoot) || m.SpecSHA256 != m.SourceSHA256[a04EvidenceSpecPath] || len(m.SpecSHA256) != 64 {
		return m, fmt.Errorf("stage identity mismatch")
	}
	if err = a04VerifySource(m.SourceRoot, m.SourceSHA256); err != nil {
		return m, err
	}
	return m, nil
}

func a04CheckEstimate(q a04Query, w a04Expected, g a04Actual, emission *string) error {
	if q.Surface != "estimate" {
		if emission != nil {
			return fmt.Errorf("unexpected estimate result")
		}
		return nil
	}
	if w.Entry != "allowed" || g.Error != "" {
		if emission != nil {
			return fmt.Errorf("rejected estimate carries emission")
		}
		return nil
	}
	if w.ExpectedTuple == nil || w.ExpectedTuple.Value == nil || q.ActivityData == nil || emission == nil {
		return fmt.Errorf("missing estimate product")
	}
	expected := new(big.Int).Mul(new(big.Int).Set(q.ActivityData), w.ExpectedTuple.Value)
	if expected.BitLen() > 256 || *emission != expected.String() {
		return fmt.Errorf("estimate emission mismatch: expected %s got %v", expected, emission)
	}
	return nil
}
func a04CheckRevert(st a04Step, p *a04PublicOperation) error {
	if st.Kind != "D24" {
		return nil
	}
	if p == nil || st.Inputs["expectedRevert"] == "" || p.RevertError == "" || p.RevertBlock == "" || !strings.HasPrefix(p.RevertBasis, "auxiliary receipt-block eth_call;") {
		return fmt.Errorf("missing qualified rejection evidence")
	}
	data, err := hex.DecodeString(p.RevertData)
	if err != nil {
		return err
	}
	reason, err := abi.UnpackRevert(data)
	if err != nil || reason != st.Inputs["expectedRevert"] {
		return fmt.Errorf("rejection reason mismatch: %q (%v)", reason, err)
	}
	return nil
}

func a04TrajectoryFixture(t *testing.T) (*v2Fixture, a04Scope, map[string]v2Account, a04Snapshot, func()) {
	fx := newFinalizedV2Fixture(t)
	closeFixture := sync.OnceFunc(func() { fx.backend.Close() })
	t.Cleanup(closeFixture)
	ctx := context.Background()
	text := func(v [32]byte) string { return hex.EncodeToString(v[:]) }
	typ := hashOf("electricity")
	block, err := fx.client.BlockByNumber(ctx, big.NewInt(3))
	if err != nil {
		t.Fatal(err)
	}
	deployment, err := fx.client.TransactionReceipt(ctx, block.Transactions()[0].Hash())
	if err != nil {
		t.Fatal(err)
	}
	fx.mine(fx.reg.ConfigureFactorType(fx.auth(fx.admin), typ, true))
	scope := a04Scope{Series: map[string][32]byte{}, Versions: map[string][]uint32{"C": {1, 2, 3, 4, 5}, "Cprime": {1}}, Actors: map[string]common.Address{}, Organizations: map[string][32]byte{}, Proposals: map[string]*big.Int{}, Records: map[string]a04RecordIdentity{}, FactorTypes: [][32]byte{typ}, Contracts: [3]common.Address{fx.govAddr, fx.regAddr, deployment.ContractAddress}}
	actors := map[string]v2Account{"A": fx.admin, "P": fx.expert, "Q": fx.reviewer, "R0": fx.regulators[0], "R1": fx.regulators[1], "R2": fx.regulators[2], "U": fx.enterprise, "V": fx.enterprise2, "X": fx.replacement, "Z": fx.extra}
	for name, actor := range actors {
		scope.Actors[name] = actor.addr
	}
	for _, name := range []string{"expert-a", "expert-b", "regulator-a", "regulator-b", "regulator-c", "enterprise-a", "enterprise-b"} {
		org := orgHash(name)
		scope.Organizations[text(org)] = org
	}
	for name, region := range map[string]string{"C": "110000", "Cprime": "120000"} {
		cid, _, e := a04Request(region, "8", text(typ), 0, big.NewInt(0))
		if e != nil {
			t.Fatal(e)
		}
		scope.Series[name] = common.HexToHash(cid)
	}
	for i := 0; i < 4; i++ {
		id := hashOf(fmt.Sprintf("a04-C01-H%d", i))
		org := text(orgHash("enterprise-a"))
		key, _ := a04CalculationKey(org, text(id))
		scope.Records[fmt.Sprintf("H%d", i)] = a04RecordIdentity{org, text(id), key}
	}
	head, err := fx.client.HeaderByNumber(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	before, err := a04Capture(t, fx, head.Number, scope)
	if err != nil {
		t.Fatal(err)
	}
	t0 := head.Time
	if t0 > ^uint64(0)-5111 {
		t.Fatal("C01 time expressions overflow uint64")
	}

	return fx, scope, actors, before, closeFixture
}

func a04CheckPublicOperation(e a04EvidenceEvent) error {
	if e.Step == nil {
		return fmt.Errorf("missing operation declaration")
	}
	st := *e.Step
	if st.Kind == "D25" {
		if e.PublicOperation != nil {
			return fmt.Errorf("time operation has transaction")
		}
		return nil
	}
	p := e.PublicOperation
	if p == nil || e.Before == nil || e.After == nil || e.Result == nil || e.Header == nil {
		return fmt.Errorf("missing public operation provenance")
	}
	r := e.Result
	if !r.Mined || r.Tx == nil || r.Receipt == nil {
		return fmt.Errorf("missing mined receipt")
	}
	data, err := hex.DecodeString(p.Transaction)
	if err != nil {
		return err
	}
	tx := new(types.Transaction)
	if err = tx.UnmarshalBinary(data); err != nil {
		return err
	}
	sender, err := types.Sender(types.LatestSignerForChainID(tx.ChainId()), tx)
	if err != nil {
		return err
	}
	if tx.Hash().Hex() != p.Hash || p.Hash != *r.Tx || sender.Hex() != p.Sender || hex.EncodeToString(sender[:]) != e.Before.Raw[st.Actor+".address"] || hex.EncodeToString(tx.Data()) != p.Calldata || tx.Gas() == 0 || tx.ChainId().String() != e.Before.ChainID {
		return fmt.Errorf("transaction provenance mismatch")
	}
	registryABI, _ := frv2.FactorRegistryV2MetaData.GetAbi()
	matcherABI, _ := cmv2.CarbonMatcherV2MetaData.GetAbi()
	cid := common.HexToHash(e.Before.Raw[st.CID+".cidHash"])
	version := uint32(a04Uint(st.Version))
	target := common.HexToAddress(e.Before.Contracts[1])
	var expected []byte
	govABI, _ := agv2.AuthorityGovernorV2MetaData.GetAbi()
	kind := st.Kind
	if kind == "D24" && st.Inputs["operation"] != "" {
		kind = st.Inputs["operation"]
	}
	reason := common.HexToHash(st.Inputs["evidenceHash"])
	address := func(name string) common.Address { return common.HexToAddress(e.Before.Raw[name+".address"]) }
	switch kind {
	case "D07":
		expected, err = registryABI.Pack("expire", cid, version)
	case "D08":
		expected, err = registryABI.Pack("startEmergencyPause", cid, version, reason)
	case "D09", "D10":
		expected, err = registryABI.Pack("resolveEmergencyPause", cid, version, kind == "D10", reason)
	case "D11":
		expected, err = registryABI.Pack("expireEmergencyPause", cid, version)
	case "D12":
		expected, err = registryABI.Pack("proposeCIDDisable", cid, reason)
	case "D13":
		expected, err = registryABI.Pack("proposeCIDRecover", cid, uint32(a04Uint(st.Inputs["recoveryVersion"])), reason)
	case "D14":
		expected, err = registryABI.Pack("confirmCIDDisable", cid)
	case "D15":
		expected, err = registryABI.Pack("confirmCIDRecover", cid)
	case "D16":
		expected, err = registryABI.Pack("expireCIDAction", cid)
	case "D17":
		target = common.HexToAddress(e.Before.Contracts[0])
		expected, err = govABI.Pack("addMember", address(st.Target), uint8(4), common.HexToHash(st.Org))
	case "D18":
		target = common.HexToAddress(e.Before.Contracts[0])
		expected, err = govABI.Pack("revokeMember", address(st.Target), reason)
	case "D19":
		target = common.HexToAddress(e.Before.Contracts[0])
		expected, err = govABI.Pack("replaceMemberAddress", address(st.Target), address(st.Replacement))
	case "D20":
		target = common.HexToAddress(e.Before.Contracts[0])
		expected, err = govABI.Pack("proposeReplaceRegulator", address(st.Target), address(st.Replacement))
	case "D21":
		target = common.HexToAddress(e.Before.Contracts[0])
		expected, err = govABI.Pack("voteMemberProposal", new(big.Int).SetUint64(a04Uint(st.Proposal)), true)
	case "D22":
		target = common.HexToAddress(e.Before.Contracts[0])
		expected, err = govABI.Pack("finalizeMemberProposal", new(big.Int).SetUint64(a04Uint(st.Proposal)))
	case "D01":
		expected, err = registryABI.Pack("propose", uint32(a04Uint(st.Inputs["regionCode"])), uint16(a04Uint(st.Inputs["industryCode"])), common.HexToHash(st.Inputs["factorType"]), new(big.Int).SetUint64(a04Uint(st.Inputs["value"])), a04Uint(st.Inputs["valueDelta"]), common.HexToHash(st.Inputs["methHash"]), a04Uint(st.Inputs["validFrom"]), common.HexToHash(st.Inputs["ownerOrgIdHash"]))
	case "D02":
		expected, err = registryABI.Pack("verify", cid, version)
	case "D03", "D04", "D06":
		expected, err = registryABI.Pack("vote", cid, version, st.Kind != "D06")
	case "D05":
		expected, err = registryABI.Pack("reject", cid, version, "expert rejected")
	case "D23", "D24":
		if st.Record != "" {
			target = common.HexToAddress(e.Before.Contracts[2])
			expected, err = matcherABI.Pack("matchAndCalculate", common.HexToHash(st.Query.CalculationID), uint32(a04Uint(st.Inputs["regionCode"])), uint16(a04Uint(st.Inputs["industryCode"])), common.HexToHash(st.Inputs["factorType"]), st.Query.ActivityTs, st.Query.ActivityData)
		} else {
			expected, err = registryABI.Pack("propose", uint32(a04Uint(st.Inputs["regionCode"])), uint16(a04Uint(st.Inputs["industryCode"])), common.HexToHash(st.Inputs["factorType"]), new(big.Int).SetUint64(a04Uint(st.Inputs["value"])), a04Uint(st.Inputs["valueDelta"]), common.HexToHash(st.Inputs["methHash"]), a04Uint(st.Inputs["validFrom"]), common.HexToHash(st.Inputs["ownerOrgIdHash"]))
		}
	default:
		return fmt.Errorf("undeclared C01 operation")
	}
	if err != nil {
		return err
	}
	if tx.To() == nil || *tx.To() != target || !bytes.Equal(tx.Data(), expected) {
		return fmt.Errorf("transaction calldata differs from frozen declaration")
	}
	receipt := new(types.Receipt)
	if err = json.Unmarshal([]byte(p.Receipt), receipt); err != nil {
		return err
	}
	if receipt.BlockNumber == nil || receipt.TxHash != tx.Hash() || receipt.Status != *r.Receipt || receipt.BlockNumber.String() != e.Header.Number || receipt.BlockHash.Hex() != e.Header.Hash || e.Header.Hash != e.After.BlockHash {
		return fmt.Errorf("receipt provenance mismatch")
	}
	for i, log := range receipt.Logs {
		if log == nil || log.Removed || log.TxHash != tx.Hash() || log.BlockHash != receipt.BlockHash || log.BlockNumber != receipt.BlockNumber.Uint64() || receipt.TransactionIndex != 0 || log.TxIndex != receipt.TransactionIndex || log.Index != uint(i) {
			return fmt.Errorf("log provenance mismatch")
		}
	}
	scope := a04Scope{Series: map[string][32]byte{}, Actors: map[string]common.Address{}, Contracts: [3]common.Address{common.HexToAddress(e.Before.Contracts[0]), common.HexToAddress(e.Before.Contracts[1]), common.HexToAddress(e.Before.Contracts[2])}}
	for _, name := range e.Before.Manifest["series"] {
		scope.Series[name] = common.HexToHash(e.Before.Raw[name+".cidHash"])
	}
	for _, name := range e.Before.Manifest["actors"] {
		scope.Actors[name] = common.HexToAddress(e.Before.Raw[name+".address"])
	}
	decoded, err := a04DecodeLogs(nil, scope, receipt, st.Record)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(decoded, r.Events) {
		return fmt.Errorf("raw logs differ from decoded observations")
	}
	if st.Kind == "D24" {
		if p.RevertFrom != sender.Hex() || p.RevertTo != target.Hex() || p.RevertInput != p.Calldata || p.RevertGas != a04Dec(tx.Gas()) || p.RevertDecodeSource != "ethclient.RevertErrorData; ABI Error(string) / Panic(uint256)" {
			return fmt.Errorf("auxiliary call input provenance mismatch")
		}
		if p.RevertBlock != receipt.BlockNumber.String() {
			return fmt.Errorf("auxiliary revert block mismatch")
		}
		if err = a04CheckRevert(st, p); err != nil {
			return err
		}
	}
	return nil
}
func a04C01Record(st a04Step, s a04Snapshot) error {
	if st.Kind != "D23" {
		return nil
	}
	expected, ok := map[string][3]string{"H0": {"1", "5000", "10000"}, "H1": {"4", "8000", "16000"}, "H2": {"5", "9000", "18000"}}[st.Record]
	if !ok {
		return fmt.Errorf("unexpected C01 historical record")
	}
	if s.Raw[st.Record+".factorVersion"] != expected[0] || s.Raw[st.Record+".activityData"] != "2" || s.Raw[st.Record+".emissionX1e4"] != expected[2] || s.Raw["C.F."+expected[0]+".value"] != expected[1] {
		return fmt.Errorf("C01 historical record differs from literal endpoint contract")
	}
	return nil
}
func a04TrajectoryIDs() [][2]string {
	return [][2]string{{"C01", "main"}, {"C02", "main"}, {"C03", "main"}, {"C04", "open"}, {"C04", "closed"}, {"C05", "main"}, {"C06", "main"}, {"C07", "main"}, {"C08", "main"}, {"C09", "verify_late"}, {"C09", "vote_expired"}, {"C09", "disable_expired"}}
}

// Expressions name explicitly observed earlier receipts; scripts are fully expanded before any write.
func a04TrajectorySteps(c, branch string, t0 uint64, typ string) []a04Step {
	if c == "C01" {
		return a04C01Steps(t0, typ)
	}
	out := []a04Step{}
	add := func(k, v, actor string) *a04Step {
		s := a04Step{ID: fmt.Sprintf("s%02d", len(out)+1), Kind: k, CID: "C", Version: v, Actor: actor, Outcome: "success", Window: 100, Inputs: map[string]string{"regionCode": "110000", "industryCode": "8", "factorType": typ, "value": a04Dec(4000 + 1000*a04Uint(v)), "valueDelta": "0", "methHash": hex.EncodeToString(hashOfBytes("a04-c01-method")), "ownerOrgIdHash": "0", "evidenceHash": hex.EncodeToString(hashOfBytes("a04-reason"))}}
		out = append(out, s)
		return &out[len(out)-1]
	}
	step := func(k, v, actor string) { add(k, v, actor) }
	reject := func(op, v, actor, reason string) {
		s := add("D24", v, actor)
		s.Outcome = "reject"
		s.Inputs["operation"] = op
		s.Inputs["expectedRevert"] = reason
	}
	advance := func(expr string) { s := add("D25", "", ""); s.Outcome = "time"; s.Inputs["timeExpr"] = expr }
	prop := func(v, expr string) {
		s := add("D01", v, "P")
		s.Inputs["fromExpr"] = expr
		s.Inputs["anchor"] = "f" + v
		if c == "C07" || c == "C08" {
			s.Inputs["ownerOrgIdHash"] = hex.EncodeToString(hashOfBytes("org:enterprise-a"))
		}
	}
	votes := func(v, prev string) {
		step("D03", v, "R0")
		step("D03", v, "R1")
		s := add("D04", v, "R2")
		s.Previous = prev
		s.NoPrevious = prev == ""
	}
	approve := func(v, expr, prev string) { prop(v, expr); step("D02", v, "Q"); votes(v, prev) }
	calc := func(actor, record, expr, reason string) {
		k := "D23"
		if reason != "" {
			k = "D24"
		}
		s := add(k, "", actor)
		s.Record = record
		s.Inputs["queryExpr"] = expr
		s.Query = a04Query{CID: "C", Caller: actor, Surface: "commit", ActivityData: big.NewInt(2)}
		if reason != "" {
			s.Outcome = "reject"
			s.Inputs["expectedRevert"] = reason
		}
	}
	recover := func(v string) { s := add("D13", "", "R0"); s.Inputs["recoveryVersion"] = v; step("D15", "", "R1") }
	disable := func() { step("D12", "", "R0"); step("D14", "", "R1") }
	if c == "C09" && branch == "verify_late" {
		prop("1", "T0+1110")
		advance("f1-50")
		reject("D02", "1", "Q", "REG:insufficient activation window")
		step("D05", "1", "Q")
		return out
	}
	if c == "C09" && branch == "vote_expired" {
		prop("1", "T0+1110")
		step("D02", "1", "Q")
		advance("s02+101")
		reject("D03", "1", "R0", "REG:voting closed, call expire")
		step("D07", "1", "U")
		return out
	}
	approve("1", "T0+1110", "")
	if c == "C09" {
		step("D12", "", "R0")
		reject("D16", "", "U", "REG:not expired")
		advance("s06+101")
		reject("D14", "", "R1", "REG:cid action expired")
		step("D16", "", "U")
		return out
	}
	advance("f1+10")
	switch c {
	case "C02":
		calc("U", "H0", "f1", "")
		step("D08", "1", "R0")
		step("D10", "1", "R1")
		approve("2", "NOW+1110", "")
		advance("f2+1")
		for i, expr := range []string{"f1", "s08-1", "s08+0", "s08+1", "f2-1", "f2", "f2+1"} {
			reason := "MATCH:no live factor covers (t,s)"
			if i >= 5 {
				reason = ""
			}
			calc("U", fmt.Sprintf("endpoint%d", i), expr, reason)
		}
	case "C03":
		prop("2", "NOW+2010")
		step("D02", "2", "Q")
		step("D03", "2", "R0")
		step("D03", "2", "R1")
		step("D08", "1", "R0")
		reject("D04", "2", "R2", "REG:predecessor not approvable")
		reject("D10", "1", "R0", "REG:same regulator org")
		step("D10", "1", "R1")
		s := add("D04", "2", "R2")
		s.NoPrevious = true
		advance("f2+1")
		calc("U", "H1", "f2", "")
		calc("U", "H0", "f2-1", "MATCH:no live factor covers (t,s)")
		calc("U", "H2", "f2+1", "")
	case "C04":
		if branch == "closed" {
			approve("2", "NOW+2010", "1")
		}
		step("D08", "1", "R0")
		reject("D08", "1", "R0", "REG:pause active")
		reject("D09", "1", "R0", "REG:same regulator org")
		step("D09", "1", "R1")
		step("D08", "1", "R0")
		anchor := out[len(out)-1].ID
		reject("D11", "1", "U", "REG:not expired")
		advance(anchor + "+101")
		reject("D09", "1", "R1", "REG:pause expired")
		step("D11", "1", "U")
		if branch == "closed" {
			advance("f2+1")
			reject("D08", "1", "R0", "REG:not currently effective")
		}
	case "C05":
		calc("U", "H0", "f1", "")
		approve("2", "NOW+2010", "1")
		step("D08", "1", "R0")
		approve("3", "f2+2000", "2")
		step("D10", "1", "R1")
		advance("f3+1")
		calc("U", "H1", "f2-1", "MATCH:no live factor covers (t,s)")
		calc("U", "H2", "f2", "")
		calc("U", "H3", "f3", "")
	case "C06":
		approve("2", "NOW+2010", "1")
		advance("f2+10")
		calc("U", "H0", "f2", "")
		step("D12", "", "R0")
		reject("D14", "", "R0", "REG:same regulator org")
		step("D14", "", "R1")
		recover("2")
		disable()
		reject("D13", "", "R0", "REG:recovery floor decrease")
		out[len(out)-1].Inputs["recoveryVersion"] = "1"
		s := add("D13", "", "R0")
		s.Inputs["recoveryVersion"] = "2"
		anchor := s.ID
		reject("D13", "", "R0", "REG:cid action active")
		out[len(out)-1].Inputs["recoveryVersion"] = "2"
		approve("3", "NOW+1110", "2")
		reject("D15", "", "R1", "REG:bad recovery version")
		advance(anchor + "+101")
		reject("D15", "", "R1", "REG:cid action expired")
		step("D16", "", "U")
		recover("3")
		advance("f3+1")
		calc("U", "H1", "f3-1", "MATCH:no live factor covers (t,s)")
		calc("U", "H2", "f3", "")
	case "C07":
		// Public comparison series has the same value but a distinct CID.
		start := len(out)
		approve("1", "NOW+1110", "")
		for i := start; i < len(out); i++ {
			out[i].CID = "Cprime"
			out[i].Inputs["regionCode"] = "120000"
			out[i].Inputs["ownerOrgIdHash"] = "0"
			if out[i].Kind == "D01" {
				out[i].Inputs["anchor"] = "pub"
			}
		}
		advance("pub+1")
		calc("U", "H0", "f1", "")
		for _, a := range []string{"U", "V", "A", "R0", "P", "Z"} {
			reason := "MATCH:not enterprise"
			if a == "U" {
				reason = ""
			}
			if a == "V" {
				reason = "MATCH:no live factor covers (t,s)"
			}
			calc(a, "matrix"+a, "f1", reason)
		}
		s := add("D19", "", "A")
		s.Target = "U"
		s.Replacement = "X"
		calc("U", "oldU", "f1", "MATCH:not enterprise")
		calc("X", "H0", "f1", "MATCH:duplicate calculation")
		calc("X", "freshX", "f1", "")
		s = add("D18", "", "A")
		s.Target = "X"
		s = add("D17", "", "A")
		s.Target = "U"
		calc("U", "freshU", "f1", "")
	case "C08":
		prop("2", "NOW+1110")
		step("D02", "2", "Q")
		s := add("D20", "", "R1")
		s.Target = "R0"
		s.Replacement = "X"
		s.Proposal = "1"
		s = add("D21", "", "R2")
		s.Proposal = "1"
		s = add("D21", "", "R0")
		s.Proposal = "1"
		s = add("D22", "", "U")
		s.Target = "R0"
		s.Replacement = "X"
		s.Proposal = "1"
		reject("D03", "2", "X", "REG:not snapshot regulator")
		votes("2", "1")
	}
	return out
}
func hashOfBytes(s string) []byte { h := hashOf(s); return h[:] }
func a04ResolveTrajectoryStep(st a04Step, b a04Snapshot, anchors map[string]uint64) (a04Step, error) {
	st = a04Clone(st)
	resolve := func(expr string) (uint64, error) {
		name := expr
		offset := int64(0)
		for i := 1; i < len(expr); i++ {
			if expr[i] == '+' || expr[i] == '-' {
				name = expr[:i]
				var err error
				offset, err = strconv.ParseInt(expr[i:], 10, 64)
				if err != nil {
					return 0, err
				}
				break
			}
		}
		v, ok := anchors[name]
		if name == "NOW" {
			v = b.Time
			ok = true
		}
		if !ok {
			return 0, fmt.Errorf("unresolved anchor %s", name)
		}
		if offset < 0 {
			if v < uint64(-offset) {
				return 0, fmt.Errorf("time underflow")
			}
			return v - uint64(-offset), nil
		}
		if uint64(offset) > ^uint64(0)-v {
			return 0, fmt.Errorf("time overflow")
		}
		return v + uint64(offset), nil
	}
	for _, pair := range [][2]string{{"fromExpr", "validFrom"}, {"timeExpr", ""}, {"queryExpr", ""}} {
		if expr := st.Inputs[pair[0]]; expr != "" {
			v, err := resolve(expr)
			if err != nil {
				return st, err
			}
			switch pair[0] {
			case "fromExpr":
				st.Inputs["validFrom"] = a04Dec(v)
			case "timeExpr":
				st.TimeMin = v
			case "queryExpr":
				st.Query.ActivityTs = v
			}
		}
	}
	return st, nil
}
func a04SendOperation(fx *v2Fixture, scope a04Scope, st a04Step, auth *bind.TransactOpts) (*types.Transaction, error) {
	k := st.Kind
	if k == "D24" {
		k = st.Inputs["operation"]
		if st.Record != "" {
			k = "D23"
		}
		if k == "" {
			k = "D01"
		}
	}
	cid := scope.Series[st.CID]
	v := uint32(a04Uint(st.Version))
	reason := common.HexToHash(st.Inputs["evidenceHash"])
	switch k {
	case "D01":
		return fx.reg.Propose(auth, uint32(a04Uint(st.Inputs["regionCode"])), uint16(a04Uint(st.Inputs["industryCode"])), common.HexToHash(st.Inputs["factorType"]), new(big.Int).SetUint64(a04Uint(st.Inputs["value"])), a04Uint(st.Inputs["valueDelta"]), common.HexToHash(st.Inputs["methHash"]), a04Uint(st.Inputs["validFrom"]), common.HexToHash(st.Inputs["ownerOrgIdHash"]))
	case "D02":
		return fx.reg.Verify(auth, cid, v)
	case "D03", "D04", "D06":
		return fx.reg.Vote(auth, cid, v, k != "D06")
	case "D05":
		return fx.reg.Reject(auth, cid, v, "expert rejected")
	case "D07":
		return fx.reg.Expire(auth, cid, v)
	case "D08":
		return fx.reg.StartEmergencyPause(auth, cid, v, reason)
	case "D09", "D10":
		return fx.reg.ResolveEmergencyPause(auth, cid, v, k == "D10", reason)
	case "D11":
		return fx.reg.ExpireEmergencyPause(auth, cid, v)
	case "D12":
		return fx.reg.ProposeCIDDisable(auth, cid, reason)
	case "D13":
		return fx.reg.ProposeCIDRecover(auth, cid, uint32(a04Uint(st.Inputs["recoveryVersion"])), reason)
	case "D14":
		return fx.reg.ConfirmCIDDisable(auth, cid)
	case "D15":
		return fx.reg.ConfirmCIDRecover(auth, cid)
	case "D16":
		return fx.reg.ExpireCIDAction(auth, cid)
	case "D17":
		return fx.gov.AddMember(auth, scope.Actors[st.Target], 4, orgHash("enterprise-a"))
	case "D18":
		return fx.gov.RevokeMember(auth, scope.Actors[st.Target], reason)
	case "D19":
		return fx.gov.ReplaceMemberAddress(auth, scope.Actors[st.Target], scope.Actors[st.Replacement])
	case "D20":
		return fx.gov.ProposeReplaceRegulator(auth, scope.Actors[st.Target], scope.Actors[st.Replacement])
	case "D21":
		return fx.gov.VoteMemberProposal(auth, scope.Proposals["M."+st.Proposal], true)
	case "D22":
		return fx.gov.FinalizeMemberProposal(auth, scope.Proposals["M."+st.Proposal])
	case "D23":
		return fx.mat.MatchAndCalculate(auth, common.HexToHash(st.Query.CalculationID), uint32(a04Uint(st.Inputs["regionCode"])), uint16(a04Uint(st.Inputs["industryCode"])), common.HexToHash(st.Inputs["factorType"]), st.Query.ActivityTs, st.Query.ActivityData)
	}
	return nil, fmt.Errorf("undeclared operation %s", k)
}
func a04TrajectoryRecord(c string, st a04Step, s a04Snapshot) error {
	if c == "C01" {
		return a04C01Record(st, s)
	}
	return nil
}

// Marker slots declare future boundaries even before their anchor exists.
type a04TimePoint struct {
	Expr      string
	Available int
}

func a04TrajectoryTimePoints(c, branch string) []a04TimePoint {
	out := []a04TimePoint{{"NOW", 0}}
	for i, st := range a04TrajectorySteps(c, branch, 1000, a04Zero) {
		anchor := ""
		if st.Kind == "D01" {
			anchor = st.Inputs["anchor"]
		}
		if st.Kind == "D08" {
			anchor = st.ID
		}
		if anchor != "" {
			for _, offset := range []string{"-1", "+0", "+1", "+10"} {
				out = append(out, a04TimePoint{anchor + offset, i})
			}
		}
	}
	return out
}
func a04TrajectoryStepQueries(c, branch string, t0 uint64, index int) []struct {
	Method string
	Query  a04Query
} {
	if c == "C01" {
		return a04C01Queries(t0)
	}
	callers, cids := []string{"A", "R0", "U"}, []string{"C"}
	if c == "C07" {
		callers = []string{"A", "P", "R0", "U", "V", "Z", "X"}
		cids = []string{"C", "Cprime"}
	}
	if c == "C08" {
		callers = []string{"R0", "X", "U"}
	}
	out := []struct {
		Method string
		Query  a04Query
	}{}
	for _, cid := range cids {
		for _, actor := range callers {
			for i, point := range a04TrajectoryTimePoints(c, branch) {
				if point.Available > index {
					continue
				}
				for _, method := range []string{"FindMatch", "CurrentEffectiveVersion", "EstimateEmission"} {
					surface := "registry"
					if method == "EstimateEmission" {
						surface = "estimate"
					}
					out = append(out, struct {
						Method string
						Query  a04Query
					}{method, a04Query{CID: cid, Caller: actor, Surface: surface, ActivityTs: ^uint64(0) - uint64(i), ActivityData: big.NewInt(2)}})
				}
			}
		}
	}
	return out
}
func a04TrajectoryQueryTimeFor(c, branch string, marker uint64, s a04Snapshot, anchors map[string]uint64) (uint64, error) {
	points := a04TrajectoryTimePoints(c, branch)
	i := ^uint64(0) - marker
	if i >= uint64(len(points)) {
		return 0, fmt.Errorf("undeclared query marker")
	}
	st, err := a04ResolveTrajectoryStep(a04Step{Inputs: map[string]string{"queryExpr": points[i].Expr}}, s, anchors)
	return st.Query.ActivityTs, err
}

// Legacy helper retained only for callers migrating to the case-specific API.
func a04TrajectoryExpectedEvents(st a04Step, b a04Snapshot) []a04Event {
	e := func(kind, key string, f map[string]string) a04Event { return a04Event{b.Contracts[1], kind, key, f} }
	g := func(kind, key string, f map[string]string) a04Event { return a04Event{b.Contracts[0], kind, key, f} }
	key := st.CID + "/" + st.Version
	reason := st.Inputs["evidenceHash"]
	epoch := b.Raw["global.currentMembershipEpoch"]
	switch st.Kind {
	case "D07":
		return []a04Event{e("Rejected", key, map[string]string{"reason": "voting window expired"})}
	case "D08":
		return []a04Event{e("EmergencyPauseStarted", key, map[string]string{"regulator": st.Actor, "initiatorOrgIdHash": st.Org, "deadline": "$T+100", "reasonHash": reason})}
	case "D09", "D10":
		out := []a04Event{}
		if st.Kind == "D10" {
			for _, name := range []string{"Archived", "SecurityVersionArchived"} {
				out = append(out, e(name, key, map[string]string{"validTo": b.Raw[st.CID+".pausedAt."+st.Version], "reasonHash": reason, "regulator": st.Actor}))
			}
		}
		return append(out, e("EmergencyPauseResolved", key, map[string]string{"regulator": st.Actor, "resolverOrgIdHash": st.Org, "archived": fmt.Sprint(st.Kind == "D10"), "reasonHash": reason}))
	case "D11":
		return []a04Event{e("EmergencyPauseExpired", key, map[string]string{})}
	case "D12", "D13":
		name := "CIDDisableProposed"
		f := map[string]string{"regulator": st.Actor, "initiatorOrgIdHash": st.Org, "deadline": "$T+100"}
		if st.Kind == "D12" {
			f["reasonHash"] = reason
		} else {
			name = "CIDRecoverProposed"
			f["repairEvidenceHash"] = reason
			f["recoveryVersion"] = st.Inputs["recoveryVersion"]
		}
		return []a04Event{e(name, st.CID, f)}
	case "D14", "D15":
		name := "CIDDisableConfirmed"
		f := map[string]string{"regulator": st.Actor, "resolverOrgIdHash": st.Org}
		if st.Kind == "D14" {
			f["reasonHash"] = b.Raw[st.CID+".A.evidenceHash"]
		} else {
			name = "CIDRecoverConfirmed"
			f["repairEvidenceHash"] = b.Raw[st.CID+".A.evidenceHash"]
			f["recoveryVersion"] = b.Raw[st.CID+".A.recoveryVersion"]
		}
		return []a04Event{e(name, st.CID, f)}
	case "D16":
		name := "CIDDisableExpired"
		f := map[string]string{}
		if b.Raw[st.CID+".A.action"] == "2" {
			name = "CIDRecoverExpired"
			f["recoveryVersion"] = b.Raw[st.CID+".A.recoveryVersion"]
		}
		return []a04Event{e(name, st.CID, f)}
	case "D17":
		return []a04Event{g("OrgBound", st.Target, map[string]string{"orgIdHash": st.Org}), g("MemberAdded", st.Target, map[string]string{"role": "4", "orgIdHash": st.Org, "membershipEpoch": epoch})}
	case "D18":
		return []a04Event{g("MemberRevoked", st.Target, map[string]string{"previousRole": "4", "orgIdHash": st.Org, "evidenceHash": reason, "membershipEpoch": epoch})}
	case "D19", "D22":
		role := "4"
		if st.Kind == "D22" {
			role = "3"
			epoch = a04Dec(a04Uint(epoch) + 1)
		}
		out := []a04Event{g("MemberAddressChanged", st.Target+"/"+st.Replacement, map[string]string{"role": role, "orgIdHash": st.Org, "membershipEpoch": epoch}), g("OrgBound", st.Replacement, map[string]string{"orgIdHash": st.Org})}
		if st.Kind == "D22" {
			out = append(out, g("MemberProposalFinalized", st.Proposal, map[string]string{"executed": "true"}))
		}
		return out
	case "D20", "D21":
		n := len(st.Votes) + 1
		if st.Kind == "D20" {
			n = 1
		}
		out := []a04Event{}
		if st.Kind == "D20" {
			out = append(out, g("MemberProposalCreated", st.Proposal, map[string]string{"action": "2", "target": st.Target, "replacement": st.Replacement, "orgIdHash": "0", "deadline": "$T+86400", "nSnap": "3", "tauSnap": "3"}))
		}
		return append(out, g("MemberProposalVoted", st.Proposal, map[string]string{"voter": st.Actor, "voterOrgIdHash": st.Org, "approve": "true", "agreeVotes": fmt.Sprint(n), "rejectVotes": "0", "tauSnap": "3"}))
	}
	out := a04C01ExpectedEvents(st, b)
	if st.Kind == "D01" {
		out[0].Fields["ownerOrgIdHash"] = st.Inputs["ownerOrgIdHash"]
	}
	return out
}
func a04LateWindow(st a04Step, b a04Snapshot, ts uint64) bool {
	if st.Outcome != "success" {
		return false
	}
	path := ""
	switch st.Kind {
	case "D03", "D04", "D06":
		path = st.CID + ".B." + st.Version + ".deadline"
	case "D09", "D10":
		path = st.CID + ".P." + st.Version + ".deadline"
	case "D14", "D15":
		path = st.CID + ".A.deadline"
	}
	return path != "" && ts > a04Uint(b.Raw[path])
}
