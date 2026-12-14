package contracts_test

// A04 is a specification oracle over observations, not a contract client.
// Raw contains the complete scoped business projection. Values are lossless
// decimal integers or public hex bytes; absence is distinct from a default slot.
import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/ethereum/go-ethereum/crypto"
	"math/big"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

const a04Spec = "a04-e1-spec/1.1-draft"

type a04Snapshot struct {
	Origin       string                       `json:"origin"`
	Complete     bool                         `json:"complete"`
	SpecID       string                       `json:"spec_id"`
	BlockNumber  string                       `json:"block_number"`
	BlockHash    string                       `json:"block_hash"`
	EndBlockHash string                       `json:"end_block_hash"`
	ChainID      string                       `json:"chain_id"`
	Time         uint64                       `json:"time,string"`
	Contracts    [3]string                    `json:"contracts"`
	Scope        []string                     `json:"scope"`
	Raw          map[string]string            `json:"raw"`
	Errors       []string                     `json:"errors"`
	Manifest     map[string][]string          `json:"manifest"`
	RecordKeys   map[string]a04RecordIdentity `json:"record_keys"`
}
type a04RecordIdentity struct {
	Org           string `json:"org"`
	CalculationID string `json:"calculation_id"`
	Key           string `json:"key"`
}
type a04HistoryFact struct {
	Key       string `json:"key"`
	Kind      string `json:"kind"`
	Emitter   string `json:"emitter"`
	Mined     bool   `json:"mined"`
	Status    uint64 `json:"status"`
	Time      uint64 `json:"time,string"`
	BlockHash string `json:"block_hash"`
	Complete  bool   `json:"complete"`
}
type a04MemberBoundary struct {
	Address string `json:"address"`
	Org     string `json:"org"`
	Joined  uint64 `json:"joined"`
	Left    uint64 `json:"left"`
}
type a04History struct {
	Complete         bool             `json:"complete"`
	ExpectedProposed []string         `json:"expected_proposed"`
	ObservedProposed []string         `json:"observed_proposed"`
	ExpectedApproved []string         `json:"expected_approved"`
	ObservedApproved []string         `json:"observed_approved"`
	Facts            []a04HistoryFact `json:"facts"`
}
type a04Query struct {
	CID           string   `json:"cid"`
	Caller        string   `json:"caller"`
	Surface       string   `json:"surface"`
	CalculationID string   `json:"calculation_id"`
	ActivityTs    uint64   `json:"activity_ts,string"`
	ActivityData  *big.Int `json:"activity_data"`
}
type a04Violation struct {
	ID       string `json:"id"`
	Object   string `json:"object"`
	Field    string `json:"field"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
	Reason   string `json:"reason"`
}
type a04Tuple struct {
	Version uint64   `json:"version"`
	Value   *big.Int `json:"value"`
}
type a04Exclusion struct {
	Version uint64   `json:"version"`
	Reasons []string `json:"reasons"`
}
type a04Expected struct {
	InputStatus      string         `json:"input_status"`
	StateStatus      string         `json:"state_status"`
	Entry            string         `json:"entry"`
	Violations       []a04Violation `json:"violations"`
	EligibleVersions []uint64       `json:"eligible_versions"`
	Exclusions       []a04Exclusion `json:"exclusions"`
	ExpectedTuple    *a04Tuple      `json:"expected_tuple"`
	Surface          string         `json:"surface"`
	BlockHash        string         `json:"block_hash"`
}
type a04Actual struct {
	Surface     string   `json:"surface"`
	Error       string   `json:"error"`
	ErrorSource string   `json:"error_source"`
	BlockHash   string   `json:"block_hash"`
	Version     uint64   `json:"version"`
	Value       *big.Int `json:"value"`
}
type a04Comparison struct {
	Status string   `json:"status"`
	Fields []string `json:"fields"`
}

// Inputs are operation arguments; Before binds all context used by formulas.
type a04Step struct {
	ID          string            `json:"id"`
	Kind        string            `json:"kind"`
	CID         string            `json:"cid"`
	Version     string            `json:"version"`
	Actor       string            `json:"actor"`
	Org         string            `json:"org"`
	Target      string            `json:"target"`
	Replacement string            `json:"replacement"`
	Proposal    string            `json:"proposal"`
	Record      string            `json:"record"`
	Outcome     string            `json:"outcome"`
	Inputs      map[string]string `json:"inputs"`
	Before      map[string]string `json:"before"`
	History     a04History        `json:"history"`
	Query       a04Query          `json:"query"`
	Votes       []a04Vote         `json:"votes"`
	Previous    string            `json:"previous"`
	NoPrevious  bool              `json:"no_previous"`
	Window      uint64            `json:"window,string"`
	TimeMin     uint64            `json:"time_min,string"`
	Events      []a04Event        `json:"events"`
}
type a04Vote struct {
	Org     string `json:"org"`
	Address string `json:"address"`
	Approve bool   `json:"approve"`
}
type a04Event struct {
	Contract string            `json:"contract"`
	Kind     string            `json:"kind"`
	Key      string            `json:"key"`
	Fields   map[string]string `json:"fields"`
}
type a04OperationResult struct {
	Origin           string              `json:"origin"`
	ObservedOutcome  string              `json:"observed_outcome"`
	ErrorSource      string              `json:"error_source"`
	Time             uint64              `json:"time,string"`
	Mined            bool                `json:"mined"`
	Receipt          *uint64             `json:"receipt"`
	Tx               *string             `json:"tx"`
	Events           []a04Event          `json:"events"`
	MemberBoundaries []a04MemberBoundary `json:"member_boundaries"`
}

func a04V(id, field, want, got, why string) a04Violation {
	return a04Violation{id, field, field, want, got, why}
}
func a04Sorted(vs []a04Violation) []a04Violation {
	sort.Slice(vs, func(i, j int) bool { return vs[i].ID+vs[i].Field+vs[i].Actual < vs[j].ID+vs[j].Field+vs[j].Actual })
	return vs
}
func a04Uint(s string) uint64 { v, _ := strconv.ParseUint(s, 10, 64); return v }
func a04Dec(v uint64) string  { return strconv.FormatUint(v, 10) }
func a04Set(xs []string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[x] = true
	}
	return m
}

var a04FactorFields = []string{"validFrom", "validTo", "state", "prevVer", "value", "valueDelta", "regionCode", "industryCode", "factorType", "methHash", "proposer", "ownerOrgIdHash", "securityArchived", "approvedAt", "voteRecHash"}
var a04BoxFields = []string{"agreeVotes", "rejectVotes", "deadline", "nSnap", "tauSnap", "membershipEpoch", "voteAcc"}
var a04PauseFields = []string{"initiatorOrgIdHash", "deadline", "previousState", "active"}
var a04ActionFields = []string{"initiatorOrgIdHash", "evidenceHash", "deadline", "recoveryVersion", "action", "active"}
var a04RecordFields = []string{"exists", "orgIdHash", "enterpriseAddress", "cid", "factorVersion", "requestHash", "activityData", "emissionX1e4", "calculatedAt", "processed"}
var a04ProposalFields = []string{"action", "target", "replacement", "orgIdHash", "evidenceHash", "targetOrgIdHash", "membershipEpoch", "targetMembershipEpoch", "deadline", "nSnap", "tauSnap", "targetRole", "status", "agreeVotes", "rejectVotes", "voteAcc"}

func a04Observation(s a04Snapshot) []a04Violation {
	vs := []a04Violation{}
	bad := func(path, want, got string) {
		vs = append(vs, a04V("observation_error", path, want, got, "inconclusive"))
	}
	if !s.Complete || s.SpecID != a04Spec || s.Origin == "" || len(s.Errors) > 0 {
		bad("snapshot", "complete known source", s.SpecID)
	}
	if s.BlockHash == "" || s.BlockHash != s.EndBlockHash {
		bad("block_hash", "consistent nonempty header", s.BlockHash)
	}
	for k, v := range map[string]string{"block_number": s.BlockNumber, "chain_id": s.ChainID} {
		if _, e := strconv.ParseUint(v, 10, 64); e != nil {
			bad(k, "canonical uint64", v)
		}
	}
	for i, v := range s.Contracts {
		if v == "" {
			bad(fmt.Sprintf("contracts.%d", i), "observed contract identity", v)
		}
	}
	paths := map[string]bool{}
	for _, path := range []string{"global.currentMembershipEpoch", "global.regulatorCount", "global.nextMemberProposalId", "global.bootstrapFinished", "config.registryGovernor", "config.matcherGovernor", "config.matcherRegistry", "config.votingWindow", "config.activationDelay", "cidCount", "list"} {
		paths[path] = true
	}
	add := func(prefix string, fields []string) {
		for _, f := range fields {
			paths[prefix+f] = true
		}
	}
	for _, category := range []string{"series", "versions", "actors", "organizations", "proposals", "records", "votes", "config", "lists", "other"} {
		if _, ok := s.Manifest[category]; !ok {
			bad("manifest."+category, "explicit category including empty", "absent")
		}
	}
	if !reflect.DeepEqual(s.Manifest["series"], s.Scope) {
		bad("manifest.series", "same declared CID scope", "different")
	}
	for _, c := range s.Manifest["series"] {
		add(c+".", []string{"latestVer", "pendingVersion", "cidSecurityStatus", "recoveryFloorVersion", "latestEffectiveVer", "cidHash"})
		add(c+".A.", a04ActionFields)
	}
	for _, key := range s.Manifest["versions"] {
		x := strings.Split(key, "/")
		if len(x) != 2 {
			bad("manifest.versions", "CID/version", key)
			continue
		}
		add(x[0]+".F."+x[1]+".", a04FactorFields)
		add(x[0]+".B."+x[1]+".", a04BoxFields)
		add(x[0]+".P."+x[1]+".", a04PauseFields)
		paths[x[0]+".pausedAt."+x[1]] = true
	}
	for _, a := range s.Manifest["actors"] {
		add(a+".", []string{"role", "org", "lastOrg", "securityDisabled", "address", "membership.joinedEpoch", "membership.leftEpoch", "membership.orgIdHash"})
	}
	for _, g := range s.Manifest["organizations"] {
		paths["owner."+g] = true
		paths["org."+g+".hash"] = true
	}
	for _, p := range s.Manifest["proposals"] {
		add(p+".", a04ProposalFields)
	}
	for _, p := range s.Manifest["records"] {
		add(p+".", a04RecordFields)
		if _, ok := s.RecordKeys[p]; !ok {
			bad("record_keys."+p, "frozen organization/id/key mapping", "absent")
		}
		if identity, ok := s.RecordKeys[p]; ok {
			org, hasOrg := s.Raw["org."+identity.Org+".hash"]
			key, e := a04CalculationKey(org, identity.CalculationID)
			if !hasOrg || e != nil || key != identity.Key {
				bad("record_keys."+p, "canonical organization/ID/key mapping", identity.Key)
			}
		}
	}
	for prefix := range s.RecordKeys {
		if !a04Set(s.Manifest["records"])[prefix] {
			bad("record_keys."+prefix, "declared record scope", "surplus mapping")
		}
	}
	if len(s.Manifest["factor_types"]) == 0 {
		bad("manifest.factor_types", "explicit configured type scope", "absent")
	}
	for _, typ := range s.Manifest["factor_types"] {
		paths["config.registry.predefinedFactorTypes."+typ+".enabled"] = true
		paths["config.registry.supportedFactorTypes."+typ+".enabled"] = true
	}
	count, e := strconv.ParseUint(s.Raw["cidCount"], 10, 64)
	if e == nil && count <= uint64(len(s.Raw)) {
		for i := uint64(0); i < count; i++ {
			paths["cidAt."+a04Dec(i)] = true
		}
	} else {
		bad("cidCount", "observed bounded list count", s.Raw["cidCount"])
	}
	for _, category := range []string{"votes", "config", "lists", "other"} {
		for _, p := range s.Manifest[category] {
			paths[p] = true
		}
	}
	for p := range paths {
		if _, ok := s.Raw[p]; !ok {
			bad(p, "observed scoped field", "absent")
		}
	}
	numeric := a04Set([]string{"validFrom", "validTo", "prevVer", "value", "valueDelta", "regionCode", "industryCode", "approvedAt", "agreeVotes", "rejectVotes", "deadline", "nSnap", "tauSnap", "membershipEpoch", "previousState", "recoveryVersion", "action", "latestVer", "pendingVersion", "cidSecurityStatus", "recoveryFloorVersion", "latestEffectiveVer", "role", "joinedEpoch", "leftEpoch", "targetMembershipEpoch", "targetRole", "status", "factorVersion", "activityData", "emissionX1e4", "calculatedAt", "currentMembershipEpoch", "regulatorCount", "nextMemberProposalId", "votingWindow", "activationDelay", "cidCount"})
	boolean := a04Set([]string{"exists", "processed", "active", "securityArchived", "securityDisabled", "bootstrapFinished", "enabled"})
	for p, v := range s.Raw {
		parts := strings.Split(p, ".")
		field := parts[len(parts)-1]
		isBool := boolean[field] || strings.Contains(p, ".voted.") || strings.Contains(p, ".votedOrg.")
		if isBool && v != "true" && v != "false" {
			bad(p, "canonical boolean", v)
		}
		if numeric[field] {
			n, ok := new(big.Int).SetString(v, 10)
			if !ok || n.String() != v || n.Sign() < 0 || n.BitLen() > 256 {
				bad(p, "canonical unsigned integer", v)
			} else {
				enums := map[string]map[string]bool{"state": a04Set([]string{"0", "2", "3", "4", "5", "6", "7"}), "cidSecurityStatus": a04Set([]string{"0", "1"}), "role": a04Set([]string{"0", "1", "2", "3", "4"}), "targetRole": a04Set([]string{"0", "1", "2", "3", "4"}), "previousState": a04Set([]string{"0", "4", "6"}), "action": a04Set([]string{"0", "1", "2", "3", "4"}), "status": a04Set([]string{"0", "1", "2", "3", "4"})}
				if allowed, ok := enums[field]; ok && !allowed[v] {
					bad(p, "known enum", v)
				}
				if field != "value" && field != "valueDelta" && field != "activityData" && field != "emissionX1e4" && field != "nextMemberProposalId" && n.BitLen() > 64 {
					bad(p, "uint64", v)
				}
				if a04Set([]string{"latestVer", "pendingVersion", "prevVer", "recoveryFloorVersion", "latestEffectiveVer", "factorVersion", "nSnap", "tauSnap", "agreeVotes", "rejectVotes", "regulatorCount", "regionCode"})[field] && n.BitLen() > 32 {
					bad(p, "uint32", v)
				}
				if field == "industryCode" && n.BitLen() > 16 {
					bad(p, "uint16", v)
				}
			}
		}
		if field == "state" && !a04Set([]string{"0", "2", "3", "4", "5", "6", "7"})[v] {
			bad(p, "known state", v)
		}
	}
	return a04Sorted(vs)
}
func a04CheckState(s a04Snapshot, h a04History) []a04Violation {
	vs := a04Observation(s)
	if !s.Complete || s.SpecID != a04Spec || s.BlockHash == "" || s.BlockHash != s.EndBlockHash || len(s.Errors) > 0 || !h.Complete {
		vs = append(vs, a04V("observation_error", "snapshot", "complete source-bound observations", s.SpecID, "inconclusive"))
	}
	require := func(path string) {
		if _, ok := s.Raw[path]; !ok {
			vs = append(vs, a04V("observation_error", path, "observed", "absent", "missing raw field"))
		}
	}
	for _, pair := range [][2][]string{{h.ExpectedProposed, h.ObservedProposed}, {h.ExpectedApproved, h.ObservedApproved}} {
		x, y := append([]string(nil), pair[0]...), append([]string(nil), pair[1]...)
		sort.Strings(x)
		sort.Strings(y)
		if !reflect.DeepEqual(x, y) {
			vs = append(vs, a04V("I01", "history", fmt.Sprint(x), fmt.Sprint(y), "independent ledgers disagree"))
		}
		for _, list := range [][]string{x, y} {
			for i := 1; i < len(list); i++ {
				if list[i] == list[i-1] {
					vs = append(vs, a04V("I01", list[i], "one event", "duplicate", "duplicate history"))
				}
			}
		}
	}
	proposed, approved := a04Set(h.ExpectedProposed), a04Set(h.ExpectedApproved)
	for key := range proposed {
		parts := strings.Split(key, "/")
		if len(parts) != 2 || !a04Set(s.Scope)[parts[0]] || a04Uint(parts[1]) == 0 || a04Uint(parts[1]) > a04Uint(s.Raw[parts[0]+".latestVer"]) {
			vs = append(vs, a04V("I01", "history."+key, "captured proposed version", "orphan", "history universe mismatch"))
		}
	}
	for key := range approved {
		if !proposed[key] {
			vs = append(vs, a04V("I01", "history."+key, "proposed before approval", "absent", "approval universe mismatch"))
		}
	}
	for _, row := range []struct {
		kind string
		keys []string
	}{{"Proposed", h.ExpectedProposed}, {"Approved", h.ExpectedApproved}} {
		for _, key := range row.keys {
			count := 0
			for _, fact := range h.Facts {
				if fact.Key != key || fact.Kind != row.kind {
					continue
				}
				count++
				if !fact.Complete || fact.BlockHash == "" {
					vs = append(vs, a04V("observation_error", "history."+key, "complete receipt provenance", "absent", "inconclusive"))
					continue
				}
				if !fact.Mined || fact.Status != 1 || fact.Emitter != s.Contracts[1] {
					vs = append(vs, a04V("I01", "history."+key, "successful registry event", fact.Emitter, "invalid receipt source"))
				}
				if row.kind == "Approved" {
					x := strings.Split(key, "/")
					if len(x) == 2 {
						path := x[0] + ".F." + x[1] + ".approvedAt"
						if s.Raw[path] != a04Dec(fact.Time) {
							vs = append(vs, a04V("I01", path, a04Dec(fact.Time), s.Raw[path], "approval event timestamp mismatch"))
						}
					}
				}
			}
			if count == 0 {
				vs = append(vs, a04V("observation_error", "history."+key, "observed provenance", "missing", "inconclusive"))
			}
			if count > 1 {
				vs = append(vs, a04V("I01", "history."+key, "one receipt event", strconv.Itoa(count), "duplicate event"))
			}
		}
	}
	for _, fact := range h.Facts {
		if fact.Kind == "Proposed" && !proposed[fact.Key] {
			vs = append(vs, a04V("I01", "history."+fact.Key, "declared proposed version", "surplus event", "unexpected proposal event"))
		}
		if fact.Kind == "Approved" && !approved[fact.Key] {
			vs = append(vs, a04V("I01", "history."+fact.Key, "declared approval", "unexpected event", "unexpected approval"))
		}
		if fact.Kind != "Approved" && fact.Kind != "Proposed" {
			vs = append(vs, a04V("I01", "history."+fact.Key, "Proposed/Approved", fact.Kind, "wrong event identity"))
		}
	}
	for _, c := range s.Scope {
		// Scope contains series keys; other raw keys remain protected by delta AllOther.
		if _, ok := s.Raw[c+".latestVer"]; !ok {
			vs = append(vs, a04V("observation_error", c+".latestVer", "scoped series", "absent", "inconclusive"))
			continue
		}
		for _, k := range []string{"latestVer", "pendingVersion", "cidSecurityStatus", "recoveryFloorVersion", "latestEffectiveVer"} {
			require(c + "." + k)
		}
		latest := a04Uint(s.Raw[c+".latestVer"])
		// A malformed/missing count cannot silently become an empty series.
		if _, err := strconv.ParseUint(s.Raw[c+".latestVer"], 10, 64); err != nil {
			vs = append(vs, a04V("observation_error", c+".latestVer", "uint64", s.Raw[c+".latestVer"], "invalid integer"))
			continue
		}
		if latest > uint64(len(s.Raw)) {
			vs = append(vs, a04V("observation_error", c+".latestVer", "enumerable observed versions", a04Dec(latest), "missing version observations"))
			continue
		}
		type interval struct{ v, from, to uint64 }
		g := []interval{}
		open := 0
		for v := uint64(1); v <= latest; v++ {
			p := c + ".F." + a04Dec(v) + "."
			key := c + "/" + a04Dec(v)
			for _, k := range []string{"validFrom", "validTo", "state", "prevVer", "value", "valueDelta", "regionCode", "industryCode", "factorType", "methHash", "proposer", "ownerOrgIdHash", "securityArchived", "approvedAt", "voteRecHash"} {
				require(p + k)
			}
			for _, k := range []string{"agreeVotes", "rejectVotes", "deadline", "nSnap", "tauSnap", "membershipEpoch", "voteAcc"} {
				require(c + ".B." + a04Dec(v) + "." + k)
			}
			for _, k := range []string{"initiatorOrgIdHash", "deadline", "previousState", "active"} {
				require(c + ".P." + a04Dec(v) + "." + k)
			}
			require(c + ".pausedAt." + a04Dec(v))
			for _, k := range []string{"validFrom", "validTo", "prevVer", "approvedAt"} {
				if _, err := strconv.ParseUint(s.Raw[p+k], 10, 64); err != nil {
					vs = append(vs, a04V("observation_error", p+k, "uint64", s.Raw[p+k], "malformed integer"))
				}
			}
			n, ok := new(big.Int).SetString(s.Raw[p+"value"], 10)
			if !ok || n.Sign() < 0 || n.BitLen() > 256 {
				vs = append(vs, a04V("observation_error", p+"value", "uint256", s.Raw[p+"value"], "invalid value"))
			}
			if !proposed[key] {
				vs = append(vs, a04V("I01", key, "proposed ledger", "missing", "untracked proposal"))
			}
			if s.Raw[p+"prevVer"] != a04Dec(v-1) {
				vs = append(vs, a04V("I02", p+"prevVer", a04Dec(v-1), s.Raw[p+"prevVer"], "broken predecessor"))
			}
			state := s.Raw[p+"state"]
			if state == "4" || state == "6" || state == "7" {
				if !approved[key] {
					vs = append(vs, a04V("I01", key, "expected approval", "absent", "unexpected approved-state version"))
				}
			}
			if approved[key] {
				if state != "4" && state != "6" && state != "7" {
					vs = append(vs, a04V("I05", p+"state", "Approved/Archived/Paused", state, "previously approved illegally downgraded"))
				}
				from, to := a04Uint(s.Raw[p+"validFrom"]), a04Uint(s.Raw[p+"validTo"])
				if to != 0 && to < from {
					vs = append(vs, a04V("I03", "interval", "end >= start", key, "inverted interval"))
				}
				if to == 0 {
					open++
				}
				g = append(g, interval{v, from, to})
			}
			if s.Raw[p+"securityArchived"] == "true" && state != "6" {
				vs = append(vs, a04V("I05", p+"securityArchived", "Archived", state, "security flag/state"))
			}
			active := s.Raw[c+".P."+a04Dec(v)+".active"]
			if state == "7" && active != "true" {
				vs = append(vs, a04V("I05", c+".P."+a04Dec(v)+".active", "true", active, "Paused requires active pause"))
			}
			if active == "true" {
				prev := s.Raw[c+".P."+a04Dec(v)+".previousState"]
				if state != "7" || (prev != "4" && prev != "6") {
					vs = append(vs, a04V("I05", c+".P."+a04Dec(v)+".previousState", "Approved/Archived", prev, "active pause mismatch"))
				}
			}
		}
		if open > 1 {
			vs = append(vs, a04V("I03", "interval", "at most one open", strconv.Itoa(open), "multiple open approved intervals"))
		}
		for i, x := range g {
			for _, y := range g[i+1:] {
				if (x.to == 0 || x.from < x.to) && (y.to == 0 || y.from < y.to) && (y.to == 0 || x.from < y.to) && (x.to == 0 || y.from < x.to) {
					vs = append(vs, a04V("I03", "interval", "disjoint", fmt.Sprintf("%s/%d,%s/%d", c, x.v, c, y.v), "approved interval overlap before filters"))
				}
			}
		}
		pending := a04Uint(s.Raw[c+".pendingVersion"])
		for v := uint64(1); v <= latest; v++ {
			state := s.Raw[c+".F."+a04Dec(v)+".state"]
			if (state == "2" || state == "3") && v != pending {
				vs = append(vs, a04V("I06", c+".pendingVersion", a04Dec(v), a04Dec(pending), "pending version missing"))
			}
		}
		if pending != 0 {
			state := s.Raw[c+".F."+a04Dec(pending)+".state"]
			if pending > latest || (state != "2" && state != "3") {
				vs = append(vs, a04V("I06", c+".pendingVersion", "Submitted/Verified", a04Dec(pending), "bad pending pointer"))
			}
		}
	}
	return a04Sorted(vs)
}
func a04Evaluate(s a04Snapshot, h a04History, q a04Query) a04Expected {
	w := a04Expected{InputStatus: "complete", StateStatus: "valid", Entry: "allowed", EligibleVersions: []uint64{}, Exclusions: []a04Exclusion{}, Violations: a04CheckState(s, h)}
	w.Surface = q.Surface
	w.BlockHash = s.BlockHash
	if !a04Set(s.Scope)[q.CID] {
		w.Violations = append(w.Violations, a04V("observation_error", "query.cid", "scoped observed CID", q.CID, "inconclusive"))
	}
	if !a04Set(s.Manifest["actors"])[q.Caller] {
		w.Violations = append(w.Violations, a04V("observation_error", "query.caller", "scoped observed caller", q.Caller, "inconclusive"))
	}
	if !a04Set([]string{"registry", "estimate", "commit"})[q.Surface] {
		w.Violations = append(w.Violations, a04V("observation_error", "query.surface", "declared surface", q.Surface, "inconclusive"))
	}
	for _, v := range w.Violations {
		if v.ID == "observation_error" {
			w.StateStatus = "inconclusive"
			w.InputStatus = "incomplete"
			break
		}
		w.StateStatus = "invalid_state"
	}
	g := a04Set(h.ExpectedApproved)
	latest := a04Uint(s.Raw[q.CID+".latestVer"])
	if latest > uint64(len(s.Raw)) {
		latest = 0
	}
	for v := uint64(1); v <= latest; v++ {
		p := q.CID + ".F." + a04Dec(v) + "."
		reasons := []string{}
		if !g[q.CID+"/"+a04Dec(v)] {
			reasons = append(reasons, "never_approved")
		}
		if s.Raw[q.CID+".cidSecurityStatus"] == "1" {
			reasons = append(reasons, "cid_disabled")
		}
		start, end := a04Uint(s.Raw[p+"validFrom"]), a04Uint(s.Raw[p+"validTo"])
		if q.ActivityTs < start || (end != 0 && q.ActivityTs >= end) {
			reasons = append(reasons, "outside_interval")
		}
		if s.Raw[p+"state"] != "4" && (s.Raw[p+"state"] != "6" || s.Raw[p+"securityArchived"] == "true") {
			reasons = append(reasons, "restricted_state")
		}
		if v < a04Uint(s.Raw[q.CID+".recoveryFloorVersion"]) {
			reasons = append(reasons, "below_floor")
		}
		owner, org, role := s.Raw[p+"ownerOrgIdHash"], s.Raw[q.Caller+".org"], s.Raw[q.Caller+".role"]
		if owner != "0" && owner != a04Zero && owner != org && role != "1" && role != "3" {
			reasons = append(reasons, "not_visible")
		}
		if len(reasons) == 0 {
			w.EligibleVersions = append(w.EligibleVersions, v)
		} else {
			w.Exclusions = append(w.Exclusions, a04Exclusion{v, reasons})
		}
	}
	if q.Surface == "estimate" || q.Surface == "commit" {
		if q.ActivityTs > s.Time {
			w.Entry = "future_activity"
		} else if len(w.EligibleVersions) == 0 {
			w.Entry = "no_match"
		}
	}
	if q.Surface == "commit" {
		if s.Raw[q.Caller+".role"] != "4" || s.Raw[q.Caller+".org"] == "0" || s.Raw[q.Caller+".org"] == a04Zero {
			w.Entry = "enterprise_required"
		} else if q.CalculationID == "" || q.CalculationID == "0" || q.CalculationID == a04Zero {
			w.Entry = "calculation_id_required"
		} else {
			found := false
			for _, prefix := range s.Manifest["records"] {
				key := s.RecordKeys[prefix]
				if key.Org == s.Raw[q.Caller+".org"] && key.CalculationID == q.CalculationID {
					found = true
					if s.Raw[prefix+".processed"] == "true" {
						w.Entry = "already_processed"
					}
				}
			}
			if !found {
				w.StateStatus = "inconclusive"
				w.InputStatus = "incomplete"
				w.Violations = append(w.Violations, a04V("observation_error", "query.calculation_id", "scoped record key", q.CalculationID, "inconclusive"))
			}
		}
	}
	if w.StateStatus == "valid" {
		switch len(w.EligibleVersions) {
		case 0:
			w.ExpectedTuple = &a04Tuple{0, new(big.Int)}
		case 1:
			v := w.EligibleVersions[0]
			value, _ := new(big.Int).SetString(s.Raw[q.CID+".F."+a04Dec(v)+".value"], 10)
			w.ExpectedTuple = &a04Tuple{v, value}
		default:
			w.StateStatus = "invalid_state"
			w.Violations = append(w.Violations, a04V("I08", "eligible_versions", "at most one", fmt.Sprint(w.EligibleVersions), "no winner for multiple candidates"))
		}
	}
	return w
}
func a04Compare(w a04Expected, g a04Actual) a04Comparison {
	c := a04Comparison{Status: "not_applicable", Fields: []string{}}
	if w.StateStatus != "valid" || w.ExpectedTuple == nil {
		return c
	}
	c.Status = "match"
	if g.Surface == "" || g.Surface != w.Surface || g.BlockHash == "" || g.BlockHash != w.BlockHash {
		c.Status = "not_applicable"
		c.Fields = append(c.Fields, "observation_identity")
		return c
	}
	if g.ErrorSource != "" {
		c.Status = "not_applicable"
		c.Fields = append(c.Fields, "observation_error")
		return c
	}
	if w.Entry != "allowed" {
		if g.Error == "" {
			c.Status = "mismatch"
			c.Fields = append(c.Fields, "entry_rejection")
		}
		return c
	}
	if g.Error != "" {
		c.Fields = append(c.Fields, "unexpected_revert")
	}
	if g.Version != w.ExpectedTuple.Version {
		c.Fields = append(c.Fields, "version")
	}
	if g.Value == nil || g.Value.Cmp(w.ExpectedTuple.Value) != 0 {
		c.Fields = append(c.Fields, "value")
	}
	if len(c.Fields) > 0 {
		c.Status = "mismatch"
	}
	return c
}

// Byte widths are explicit: packed vote is 32+32+20+1, CID 4+2+32;
// request integers occupy ABI words, never packed decimal text.
func a04Bytes(s string, n int) ([]byte, error) {
	b, err := hex.DecodeString(strings.TrimPrefix(s, "0x"))
	if err != nil || len(b) != n {
		return nil, fmt.Errorf("expected %d public bytes", n)
	}
	return b, nil
}
func a04Hash(parts ...[]byte) string { return hex.EncodeToString(crypto.Keccak256(parts...)) }
func a04CalculationKey(org, id string) (string, error) {
	g, e := a04Bytes(org, 32)
	if e != nil {
		return "", e
	}
	v, e := a04Bytes(id, 32)
	if e != nil {
		return "", e
	}
	return a04Hash(g, v), nil
}
func a04VoteHash(votes []a04Vote) (string, error) {
	acc := make([]byte, 32)
	for _, v := range votes {
		g, e := a04Bytes(v.Org, 32)
		if e != nil {
			return "", e
		}
		a, e := a04Bytes(v.Address, 20)
		if e != nil {
			return "", e
		}
		yes := byte(0)
		if v.Approve {
			yes = 1
		}
		acc = crypto.Keccak256(acc, g, a, []byte{yes})
	}
	return hex.EncodeToString(acc), nil
}
func a04Request(region, industry, typ string, ts uint64, activity *big.Int) (string, string, error) {
	r, e := strconv.ParseUint(region, 10, 32)
	if e != nil {
		return "", "", e
	}
	i, e := strconv.ParseUint(industry, 10, 16)
	if e != nil {
		return "", "", e
	}
	f, e := a04Bytes(typ, 32)
	if e != nil || activity == nil || activity.Sign() < 0 || activity.BitLen() > 256 {
		return "", "", fmt.Errorf("invalid request")
	}
	packed := make([]byte, 6)
	binary.BigEndian.PutUint32(packed, uint32(r))
	binary.BigEndian.PutUint16(packed[4:], uint16(i))
	words := make([]byte, 160)
	binary.BigEndian.PutUint32(words[28:32], uint32(r))
	binary.BigEndian.PutUint16(words[62:64], uint16(i))
	copy(words[64:96], f)
	binary.BigEndian.PutUint64(words[120:128], ts)
	activity.FillBytes(words[128:])
	return a04Hash(packed, f), a04Hash(words), nil
}
func a04CheckDelta(st a04Step, b, a a04Snapshot, r a04OperationResult) []a04Violation {
	vs := append(a04Observation(b), a04Observation(a)...)
	// Resolve only explicitly declared receipt-time event formulas on a detached copy.
	st.Events = a04Clone(st.Events)
	for i, ev := range st.Events {
		for field, value := range ev.Fields {
			if !strings.HasPrefix(value, "$") {
				continue
			}
			allowed := (field == "deadline" && ((st.Kind == "D02" && ev.Kind == "Verified") ||
				(st.Kind == "D08" && ev.Kind == "EmergencyPauseStarted") ||
				(st.Kind == "D12" && ev.Kind == "CIDDisableProposed") ||
				(st.Kind == "D13" && ev.Kind == "CIDRecoverProposed") ||
				(st.Kind == "D20" && ev.Kind == "MemberProposalCreated"))) ||
				(st.Kind == "D23" && ev.Kind == "EmissionCalculatedV2" && field == "calculatedAt")
			offset := uint64(0)
			var err error
			if value != "$T" {
				if strings.HasPrefix(value, "$T+") {
					offset, err = strconv.ParseUint(strings.TrimPrefix(value, "$T+"), 10, 64)
				} else {
					err = fmt.Errorf("unknown expression")
				}
			}
			if !allowed || err != nil || offset > ^uint64(0)-r.Time {
				vs = append(vs, a04V("observation_error", "events."+field, "valid declared receipt-time formula", value, "invalid/overflow expression"))
				continue
			}
			st.Events[i].Fields[field] = a04Dec(r.Time + offset)
		}
	}
	req := map[string]string{}
	fail := func(path, want, got, why string) { vs = append(vs, a04V("I09", path, want, got, why)) }
	need := func(path string) string {
		v, ok := b.Raw[path]
		if !ok {
			vs = append(vs, a04V("observation_error", path, "observed before", "absent", "missing frozen context"))
		}
		return v
	}
	put := func(path, value string) { req[path] = value }
	if !b.Complete || !a.Complete || b.SpecID != a04Spec || a.SpecID != a04Spec || b.BlockHash != b.EndBlockHash || a.BlockHash != a.EndBlockHash {
		vs = append(vs, a04V("observation_error", "snapshot", "complete fixed block", "incomplete", "inconclusive"))
	}
	if len(st.Before) == 0 && st.Kind != "D25" {
		vs = append(vs, a04V("observation_error", "delta_expectation", "frozen before", "absent", "inconclusive"))
	}
	if st.Kind != "D25" && !reflect.DeepEqual(st.Before, b.Raw) {
		vs = append(vs, a04V("observation_error", "delta_expectation", "complete frozen before", "different key scope", "inconclusive"))
	}
	for k, v := range st.Before {
		if b.Raw[k] != v {
			fail(k, v, b.Raw[k], "frozen before differs")
		}
	}
	if r.ErrorSource != "" {
		vs = append(vs, a04V("observation_error", "operation", "observation", r.ErrorSource, "operation failure"))
	}
	wantOutcome := "success"
	if st.Kind == "D24" {
		wantOutcome = "reject"
	}
	if st.Kind == "D25" {
		wantOutcome = "time"
	}
	if st.Outcome != wantOutcome {
		fail("step.outcome", wantOutcome, st.Outcome, "declared outcome contradicts operation contract")
	}
	if r.ObservedOutcome != wantOutcome {
		fail("observed_outcome", wantOutcome, r.ObservedOutcome, "observed classification contradicts declared operation")
	}
	if st.Kind == "D25" {
		if r.Tx != nil || r.Receipt != nil || r.Mined || len(r.Events) > 0 {
			fail("receipt", "not_applicable", "present", "time step has no transaction")
		}
		if a.Time != r.Time || a.Time < st.TimeMin || a.Time <= b.Time || a.BlockHash == "" {
			fail("header.time", "declared advancing header", a04Dec(a.Time), "time relation")
		}
	}
	if st.Kind != "D25" {
		want := uint64(1)
		if st.Kind == "D24" {
			want = 0
		}
		if !r.Mined || r.Receipt == nil || r.Tx == nil {
			vs = append(vs, a04V("observation_error", "receipt", "mined transaction observation", "absent", "unmined/observation failure"))
		} else if *r.Receipt != want {
			reason := "unexpected_revert"
			if want == 0 {
				reason = "unexpected_accept"
			}
			fail("receipt", a04Dec(want), a04Dec(*r.Receipt), reason)
		}
		if r.Time != a.Time {
			fail("header.time", a04Dec(r.Time), a04Dec(a.Time), "receipt header mismatch")
		}
	}
	f := st.CID + ".F." + st.Version + "."
	box := st.CID + ".B." + st.Version + "."
	pause := st.CID + ".P." + st.Version + "."
	action := st.CID + ".A."
	m := "M." + st.Proposal + "."
	c := st.CID + "."
	T := a04Dec(r.Time)
	input := func(k string) string {
		v, ok := st.Inputs[k]
		if !ok {
			vs = append(vs, a04V("observation_error", "inputs."+k, "frozen argument", "absent", "inconclusive"))
		}
		return v
	}
	add := func(path string, n uint64) string {
		x := new(big.Int)
		_, ok := x.SetString(need(path), 10)
		if !ok {
			vs = append(vs, a04V("observation_error", path, "integer", b.Raw[path], "inconclusive"))
			return ""
		}
		return x.Add(x, new(big.Int).SetUint64(n)).String()
	}
	vote := func(prefix string, approve bool, member bool) {
		old, e := a04VoteHash(st.Votes)
		if e != nil {
			fail(prefix+"voteAcc", "valid history", e.Error(), "bad public vote input")
		}
		if need(prefix+"voteAcc") != old {
			fail(prefix+"voteAcc", old, b.Raw[prefix+"voteAcc"], "before vote history mismatch")
		}
		yes, no := 0, 0
		for _, v := range st.Votes {
			if v.Approve {
				yes++
			} else {
				no++
			}
		}
		if need(prefix+"agreeVotes") != strconv.Itoa(yes) {
			fail(prefix+"agreeVotes", strconv.Itoa(yes), b.Raw[prefix+"agreeVotes"], "before vote sequence count")
		}
		if need(prefix+"rejectVotes") != strconv.Itoa(no) {
			fail(prefix+"rejectVotes", strconv.Itoa(no), b.Raw[prefix+"rejectVotes"], "before vote sequence count")
		}
		address := st.Inputs["actorAddress"]
		if address != need(st.Actor+".address") {
			fail("actorAddress", b.Raw[st.Actor+".address"], address, "vote actor public address binding")
		}
		if address == "" {
			vs = append(vs, a04V("observation_error", "actorAddress", "frozen public address", "absent", "inconclusive"))
		}
		votes := append(append([]a04Vote(nil), st.Votes...), a04Vote{st.Org, address, approve})
		next, e := a04VoteHash(votes)
		if e != nil {
			fail(prefix+"voteAcc", "valid packed vote", e.Error(), "bad vote")
		}
		put(prefix+"voteAcc", next)
		count := "agreeVotes"
		if !approve {
			count = "rejectVotes"
		}
		put(prefix+count, add(prefix+count, 1))
		put(prefix+"votedOrg."+st.Org, "true")
		if !member {
			put(prefix+"voted."+st.Actor, "true")
		}
	}
	switch st.Kind {
	case "D01":
		for k, v := range map[string]string{"validTo": "0", "securityArchived": "false", "voteRecHash": "0", "approvedAt": "0"} {
			if need(f+k) != v || a.Raw[f+k] != v {
				fail(f+k, v, a.Raw[f+k], "required fresh factor default")
			}
		}
		for _, prefix := range []struct {
			p      string
			fields []string
		}{{box, a04BoxFields}, {pause, a04PauseFields}} {
			for _, k := range prefix.fields {
				want := "0"
				if k == "active" {
					want = "false"
				}
				if k == "voteAcc" {
					want = a04Zero
				}
				if need(prefix.p+k) != want || a.Raw[prefix.p+k] != want {
					fail(prefix.p+k, want, a.Raw[prefix.p+k], "required fresh default")
				}
			}
		}
		if need(c+"pausedAt."+st.Version) != "0" || a.Raw[c+"pausedAt."+st.Version] != "0" {
			fail(c+"pausedAt."+st.Version, "0", a.Raw[c+"pausedAt."+st.Version], "required fresh pause timestamp")
		}
		for _, path := range b.Manifest["votes"] {
			if strings.HasPrefix(path, box) && (b.Raw[path] != "false" || a.Raw[path] != "false") {
				fail(path, "false", a.Raw[path], "fresh vote marker")
			}
		}
		v := add(c+"latestVer", 1)
		put(c+"latestVer", v)
		put(c+"pendingVersion", v)
		if v != st.Version {
			fail(c+"latestVer", v, st.Version, "wrong new version")
		}
		for _, k := range []string{"validFrom", "regionCode", "industryCode", "factorType", "value", "valueDelta", "methHash", "ownerOrgIdHash"} {
			put(f+k, input(k))
		}
		put(f+"proposer", st.Actor)
		put(f+"state", "2")
		put(f+"prevVer", need(c+"latestVer"))
		if st.Inputs["firstCID"] == "true" {
			list := need("list")
			if list != "" {
				list += ","
			}
			put("list", list+st.CID)
			put("cidCount", add("cidCount", 1))
			put("cidAt."+need("cidCount"), st.CID)
		}
	case "D02":
		for _, k := range []string{"agreeVotes", "rejectVotes", "voteAcc"} {
			want := "0"
			if k == "voteAcc" {
				want = a04Zero
			}
			if need(box+k) != want || a.Raw[box+k] != want {
				fail(box+k, want, a.Raw[box+k], "initial Verify empty vote box")
			}
		}
		put(f+"state", "3")
		put(box+"deadline", new(big.Int).Add(new(big.Int).SetUint64(r.Time), new(big.Int).SetUint64(st.Window)).String())
		put(box+"nSnap", need("global.regulatorCount"))
		put(box+"tauSnap", "3")
		put(box+"membershipEpoch", need("global.currentMembershipEpoch"))
	case "D03", "D04", "D06":
		vote(box, st.Kind != "D06", false)
		if st.Kind == "D04" {
			put(f+"state", "4")
			put(f+"approvedAt", T)
			put(f+"voteRecHash", req[box+"voteAcc"])
			put(c+"pendingVersion", "0")
			if !st.NoPrevious {
				if st.Previous == "" {
					vs = append(vs, a04V("observation_error", "previous", "frozen predecessor", "absent", "inconclusive"))
				} else {
					p := c + "F." + st.Previous + "."
					put(p+"state", "6")
					put(p+"validTo", need(f+"validFrom"))
					put(p+"securityArchived", "false")
				}
			}
		}
		if st.Kind == "D06" {
			put(f+"state", "5")
			put(c+"pendingVersion", "0")
		}
	case "D05", "D07":
		put(f+"state", "5")
		put(c+"pendingVersion", "0")
		if st.Kind == "D07" && r.Time <= a04Uint(need(box+"deadline")) {
			fail(box+"deadline", "T > deadline", T, "expiry relation")
		}
	case "D08":
		put(f+"state", "7")
		put(c+"pausedAt."+st.Version, T)
		put(pause+"initiatorOrgIdHash", st.Org)
		put(pause+"deadline", a04Dec(r.Time+st.Window))
		put(pause+"previousState", need(f+"state"))
		put(pause+"active", "true")
	case "D09", "D11":
		put(f+"state", need(pause+"previousState"))
		put(c+"pausedAt."+st.Version, "0")
		put(pause+"active", "false")
		if st.Kind == "D11" && r.Time <= a04Uint(need(pause+"deadline")) {
			fail(pause+"deadline", "T > deadline", T, "expiry relation")
		}
	case "D10":
		put(f+"state", "6")
		put(f+"securityArchived", "true")
		p := need(c + "pausedAt." + st.Version)
		put(f+"validTo", p)
		put(pause+"active", "false")
		end := a04Uint(need(f + "validTo"))
		if end != 0 && a04Uint(p) > end {
			fail(f+"validTo", "pause <= old end", p, "no endpoint increase")
		}
	case "D12", "D13":
		put(action+"initiatorOrgIdHash", st.Org)
		put(action+"evidenceHash", input("evidenceHash"))
		put(action+"deadline", a04Dec(r.Time+st.Window))
		put(action+"active", "true")
		if st.Kind == "D12" {
			put(action+"action", "1")
			put(action+"recoveryVersion", "0")
		} else {
			put(action+"action", "2")
			put(action+"recoveryVersion", input("recoveryVersion"))
		}
	case "D14":
		put(action+"active", "false")
		put(c+"cidSecurityStatus", "1")
	case "D15":
		put(action+"active", "false")
		put(c+"cidSecurityStatus", "0")
		put(c+"recoveryFloorVersion", need(action+"recoveryVersion"))
	case "D16":
		put(action+"active", "false")
		if r.Time <= a04Uint(need(action+"deadline")) {
			fail(action+"deadline", "T > deadline", T, "expiry relation")
		}
	case "D17":
		put(st.Target+".role", "4")
		put(st.Target+".org", st.Org)
		put(st.Target+".lastOrg", st.Org)
		put("owner."+st.Org, st.Target)
	case "D18":
		put(st.Target+".role", "0")
		put(st.Target+".org", "0")
		put("owner."+st.Org, "0")
	case "D19", "D22":
		put(st.Target+".role", "0")
		put(st.Target+".org", "0")
		role := "4"
		if st.Kind == "D22" {
			role = "3"
			epoch := add("global.currentMembershipEpoch", 1)
			put("global.currentMembershipEpoch", epoch)
			put(m+"status", "2")
			put(st.Target+".membership.leftEpoch", epoch)
			put(st.Replacement+".membership.joinedEpoch", epoch)
			put(st.Replacement+".membership.leftEpoch", "0")
			put(st.Replacement+".membership.orgIdHash", st.Org)
			wantBoundaries := []a04MemberBoundary{{st.Target, need(st.Target + ".membership.orgIdHash"), a04Uint(need(st.Target + ".membership.joinedEpoch")), a04Uint(epoch)}, {st.Replacement, st.Org, a04Uint(epoch), 0}}
			if !reflect.DeepEqual(r.MemberBoundaries, wantBoundaries) {
				fail("member_history", fmt.Sprint(wantBoundaries), fmt.Sprint(r.MemberBoundaries), "independent member history boundaries")
			}
		}
		put(st.Replacement+".role", role)
		put(st.Replacement+".org", st.Org)
		put(st.Replacement+".lastOrg", st.Org)
		put("owner."+st.Org, st.Replacement)
	case "D20":
		if st.Proposal != need("global.nextMemberProposalId") {
			fail("proposal_id", b.Raw["global.nextMemberProposalId"], st.Proposal, "new proposal ID must equal frozen next")
		}
		for _, k := range a04ProposalFields {
			zero := "0"
			if k == "voteAcc" {
				zero = a04Zero
			}
			if need(m+k) != zero {
				fail(m+k, zero, b.Raw[m+k], "new member proposal default slot")
			}
		}
		for _, path := range b.Manifest["votes"] {
			if strings.HasPrefix(path, m) && b.Raw[path] != "false" {
				fail(path, "false", b.Raw[path], "new member vote default")
			}
		}
		put("global.nextMemberProposalId", add("global.nextMemberProposalId", 1))
		for k, v := range map[string]string{"action": "2", "target": st.Target, "replacement": st.Replacement, "orgIdHash": "0", "evidenceHash": "0", "targetOrgIdHash": need(st.Target + ".org"), "membershipEpoch": need("global.currentMembershipEpoch"), "targetMembershipEpoch": need(st.Target + ".membership.joinedEpoch"), "deadline": a04Dec(r.Time + 86400), "nSnap": need("global.regulatorCount"), "tauSnap": "3", "targetRole": "3", "status": "1", "agreeVotes": "1", "rejectVotes": "0"} {
			put(m+k, v)
		}
		address := input("actorAddress")
		acc, e := a04VoteHash([]a04Vote{{st.Org, address, true}})
		if e != nil {
			fail(m+"voteAcc", "valid vote", e.Error(), "packed hash")
		}
		put(m+"voteAcc", acc)
		put(m+"votedOrg."+st.Org, "true")
	case "D21":
		vote(m, true, true)
	case "D23":
		if st.Query.Surface != "commit" {
			fail("calculation.surface", "commit", st.Query.Surface, "formal accounting requires commit surface")
		}
		if st.Query.Caller != st.Actor || st.Query.CID != st.CID {
			fail("calculation.identity", st.Actor+"/"+st.CID, st.Query.Caller+"/"+st.Query.CID, "query and operation context differ")
		}
		identity, exists := b.RecordKeys[st.Record]
		if !exists || identity.Org != need(st.Actor+".org") || identity.Org != st.Org || identity.CalculationID != st.Query.CalculationID || identity.CalculationID != st.Inputs["calculationId"] || identity.Key != st.Inputs["calculationKey"] || st.Inputs["orgBytes"] != need("org."+identity.Org+".hash") {
			fail("calculation.identity", "canonical actor/org/ID/record mapping", st.Record, "request identity mismatch")
		}
		w := a04Evaluate(b, st.History, st.Query)
		if w.StateStatus != "valid" || w.ExpectedTuple == nil || w.ExpectedTuple.Version == 0 {
			vs = append(vs, a04V("observation_error", "calculation.expected_tuple", "valid unique match", w.StateStatus, "frozen context invalid"))
			break
		}
		if w.Entry != "allowed" {
			fail("calculation.entry", "allowed", w.Entry, "frozen commit entry rejected")
			break
		}
		if st.Query.ActivityData == nil || st.Query.ActivityData.Sign() < 0 || st.Query.ActivityData.BitLen() > 256 {
			vs = append(vs, a04V("observation_error", "query.activity_data", "uint256", "invalid", "inconclusive"))
			break
		}

		selected := c + "F." + a04Dec(w.ExpectedTuple.Version) + "."
		for _, k := range []string{"regionCode", "industryCode", "factorType"} {
			if input(k) != need(selected+k) {
				fail("inputs."+k, b.Raw[selected+k], st.Inputs[k], "request dimensions differ from queried CID")
			}
		}
		cid, request, e := a04Request(input("regionCode"), input("industryCode"), input("factorType"), st.Query.ActivityTs, st.Query.ActivityData)
		if e != nil {
			fail(st.Record+".requestHash", "valid request", e.Error(), "encoding")
			break
		}
		if st.Query.CalculationID == "" || st.Query.CalculationID == "0" || st.Query.CalculationID == a04Zero || b.Raw[st.Actor+".role"] != "4" || b.Raw[st.Actor+".org"] == "0" {
			fail(st.Record+".processed", "eligible enterprise fresh nonzero request", "invalid input", "frozen calculation prerequisites")
		}
		if cid != need(c+"cidHash") {
			fail("calculation.cid", b.Raw[c+"cidHash"], cid, "request dimensions do not hash to declared CID")
		}
		key, e := a04CalculationKey(input("orgBytes"), input("calculationId"))
		if e != nil || key != input("calculationKey") {
			fail(st.Record+".processed", key, st.Inputs["calculationKey"], "frozen calculation key encoding")
		}
		emission := new(big.Int).Mul(new(big.Int).Set(st.Query.ActivityData), w.ExpectedTuple.Value)
		if emission.BitLen() > 256 {
			fail(st.Record+".emissionX1e4", "uint256", emission.String(), "overflow")
		}
		for k, v := range map[string]string{"exists": "true", "orgIdHash": need(st.Actor + ".org"), "enterpriseAddress": st.Actor, "cid": cid, "factorVersion": a04Dec(w.ExpectedTuple.Version), "requestHash": request, "activityData": st.Query.ActivityData.String(), "emissionX1e4": emission.String(), "calculatedAt": T, "processed": "true"} {
			put(st.Record+"."+k, v)
		}
		for k, v := range b.Raw {
			if strings.HasPrefix(k, st.Record+".") && v != "0" && v != "false" {
				fail(k, "default fresh record", v, "not fresh")
			}
		}
		for _, ev := range r.Events {
			if ev.Fields["calculationId"] != st.Query.CalculationID {
				fail("events.EmissionCalculatedV2.calculationId", st.Query.CalculationID, ev.Fields["calculationId"], "event request identity")
			}
			for _, k := range []string{"factorVersion", "emissionX1e4", "requestHash", "activityData", "orgIdHash", "enterpriseAddress", "cid", "calculatedAt"} {
				v, present := ev.Fields[k]
				if want, ok := req[st.Record+"."+k]; ok && (!present || v != want) {
					fail(st.Record+"."+k, want, v, "event differs from independent expected")
				}
			}
		}
	case "D24", "D25":
	default:
		vs = append(vs, a04V("spec_unresolved", "kind", "D01-D25", st.Kind, "unknown operation"))
	}
	// Build only the declared expected projection for cache checking. This is not
	// a guard machine: no success/failure decision is inferred from observations.
	if a04Set([]string{"D04", "D08", "D09", "D10", "D11", "D14", "D15"})[st.Kind] {
		expected := a04Clone(b)
		a04Patch(expected.Raw, req)
		h := a04Clone(st.History)
		if st.Kind == "D04" {
			key := st.CID + "/" + st.Version
			h.ExpectedApproved = append(h.ExpectedApproved, key)
			h.ObservedApproved = append(h.ObservedApproved, key)
			h.Facts = append(h.Facts, a04HistoryFact{key, "Approved", b.Contracts[1], true, 1, r.Time, a.BlockHash, true})
		}
		for _, v := range a04CheckState(expected, h) {
			vs = append(vs, v)
		}
		candidates := []uint64{}
		for _, key := range h.ExpectedApproved {
			parts := strings.Split(key, "/")
			if len(parts) != 2 || parts[0] != st.CID {
				continue
			}
			p := c + "F." + parts[1] + "."
			from, to := a04Uint(expected.Raw[p+"validFrom"]), a04Uint(expected.Raw[p+"validTo"])
			state := expected.Raw[p+"state"]
			if expected.Raw[c+"cidSecurityStatus"] == "0" && from <= r.Time && (to == 0 || r.Time < to) && (state == "4" || (state == "6" && expected.Raw[p+"securityArchived"] == "false")) && a04Uint(parts[1]) >= a04Uint(expected.Raw[c+"recoveryFloorVersion"]) {
				candidates = append(candidates, a04Uint(parts[1]))
			}
		}
		cache := "0"
		if len(candidates) == 1 {
			cache = a04Dec(candidates[0])
		}
		if len(candidates) > 1 {
			fail(c+"latestEffectiveVer", "unique cache candidate", fmt.Sprint(candidates), "invalid expected cache state")
		}
		put(c+"latestEffectiveVer", cache)
	}
	keys := map[string]bool{}
	for k := range b.Raw {
		keys[k] = true
	}
	for k := range a.Raw {
		keys[k] = true
	}
	for k := range req {
		keys[k] = true
	}
	for k := range keys {
		want, allowed := req[k]
		if !allowed {
			want = b.Raw[k]
		}
		got, present := a.Raw[k]
		_, observed := b.Raw[k]
		if !present || !observed {
			vs = append(vs, a04V("observation_error", k, "same complete key scope", "absent", "inconclusive"))
		}
		if got != want {
			fail(k, want, got, "state_delta_mismatch")
		}
	}
	for _, c := range b.Scope {
		floor := c + ".recoveryFloorVersion"
		if a04Uint(a.Raw[floor]) < a04Uint(b.Raw[floor]) {
			vs = append(vs, a04V("I07", floor, b.Raw[floor], a.Raw[floor], "floor decreased"))
		}
	}
	if st.Kind == "D24" {
		if len(r.Events) > 0 {
			fail("events", "no successful event", fmt.Sprint(r.Events), "failed write emitted success")
		}
	} else if st.Kind != "D25" && !reflect.DeepEqual(st.Events, r.Events) {
		fail("events", fmt.Sprint(st.Events), fmt.Sprint(r.Events), "declared event contract mismatch")
	}
	if st.Kind != "D24" && st.Kind != "D25" {
		for _, events := range [][]a04Event{st.Events, r.Events} {
			kinds := map[string][]string{"D01": {"Proposed"}, "D02": {"Verified"}, "D03": {"Voted"}, "D04": {"Voted", "Approved"}, "D05": {"Rejected"}, "D06": {"Voted", "Rejected"}, "D07": {"Rejected"}, "D08": {"EmergencyPauseStarted"}, "D09": {"EmergencyPauseResolved"}, "D10": {"Archived", "SecurityVersionArchived", "EmergencyPauseResolved"}, "D11": {"EmergencyPauseExpired"}, "D12": {"CIDDisableProposed"}, "D13": {"CIDRecoverProposed"}, "D14": {"CIDDisableConfirmed"}, "D15": {"CIDRecoverConfirmed"}, "D16": {"CIDRecoverExpired"}, "D17": {"OrgBound", "MemberAdded"}, "D18": {"MemberRevoked"}, "D19": {"MemberAddressChanged", "OrgBound"}, "D20": {"MemberProposalCreated", "MemberProposalVoted"}, "D21": {"MemberProposalVoted"}, "D22": {"MemberAddressChanged", "OrgBound", "MemberProposalFinalized"}, "D23": {"EmissionCalculatedV2"}}[st.Kind]
			if st.Kind == "D04" && !st.NoPrevious {
				kinds = []string{"Voted", "Archived", "NormalVersionArchived", "Approved"}
			}
			if st.Kind == "D16" && b.Raw[action+"action"] == "1" {
				kinds = []string{"CIDDisableExpired"}
			}
			actualKinds := []string{}
			for _, ev := range events {
				actualKinds = append(actualKinds, ev.Kind)
			}
			if !reflect.DeepEqual(kinds, actualKinds) {
				fail("events.kind", fmt.Sprint(kinds), fmt.Sprint(actualKinds), "required operation event sequence")
			}
			for _, ev := range events {
				schema := map[string][]string{
					"Proposed": {"factorType", "regionCode", "industryCode", "proposer", "ownerOrgIdHash", "validFrom"}, "Verified": {"deadline", "nSnap", "tauSnap", "membershipEpoch"}, "Voted": {"voter", "voterOrgIdHash", "approve", "agreeVotes", "rejectVotes", "tauSnap"}, "Approved": {"validFrom"}, "Rejected": {"reason"}, "Archived": {"validTo", "reasonHash", "regulator"}, "NormalVersionArchived": {"validTo"}, "SecurityVersionArchived": {"validTo", "reasonHash", "regulator"}, "EmergencyPauseStarted": {"regulator", "initiatorOrgIdHash", "deadline", "reasonHash"}, "EmergencyPauseResolved": {"regulator", "resolverOrgIdHash", "archived", "reasonHash"}, "EmergencyPauseExpired": {}, "CIDDisableProposed": {"regulator", "initiatorOrgIdHash", "deadline", "reasonHash"}, "CIDDisableConfirmed": {"regulator", "resolverOrgIdHash", "reasonHash"}, "CIDDisableExpired": {}, "CIDRecoverProposed": {"recoveryVersion", "regulator", "initiatorOrgIdHash", "deadline", "repairEvidenceHash"}, "CIDRecoverConfirmed": {"recoveryVersion", "regulator", "resolverOrgIdHash", "repairEvidenceHash"}, "CIDRecoverExpired": {"recoveryVersion"}, "OrgBound": {"orgIdHash"}, "MemberAdded": {"role", "orgIdHash", "membershipEpoch"}, "MemberRevoked": {"previousRole", "orgIdHash", "evidenceHash", "membershipEpoch"}, "MemberAddressChanged": {"role", "orgIdHash", "membershipEpoch"}, "MemberProposalCreated": {"action", "target", "replacement", "orgIdHash", "deadline", "nSnap", "tauSnap"}, "MemberProposalVoted": {"voter", "voterOrgIdHash", "approve", "agreeVotes", "rejectVotes", "tauSnap"}, "MemberProposalFinalized": {"executed"}, "EmissionCalculatedV2": {"factorVersion", "emissionX1e4", "requestHash", "activityData", "orgIdHash", "enterpriseAddress", "cid", "calculatedAt", "calculationId"},
				}
				fields, known := schema[ev.Kind]
				if !known {
					fail("events.kind", "declared operation event", ev.Kind, "unknown event schema")
				}
				for _, field := range fields {
					if _, ok := ev.Fields[field]; !ok {
						fail("events."+ev.Kind+"."+field, "required public field", "absent", "event schema")
					}
				}
				contract := b.Contracts[1]
				if st.Kind >= "D17" && st.Kind <= "D22" {
					contract = b.Contracts[0]
				}
				if st.Kind == "D23" {
					contract = b.Contracts[2]
				}
				if ev.Contract != contract || ev.Key == "" {
					fail("events.identity", contract, ev.Contract, "event emitter/key mismatch")
				}
				key := st.CID + "/" + st.Version
				if st.Kind == "D04" && (ev.Kind == "Archived" || ev.Kind == "NormalVersionArchived") {
					key = st.CID + "/" + st.Previous
				}
				if st.Kind >= "D12" && st.Kind <= "D16" {
					key = st.CID
				}
				if st.Kind >= "D20" && st.Kind <= "D22" {
					key = st.Proposal
				}
				switch ev.Kind {
				case "OrgBound":
					key = st.Replacement
					if st.Kind == "D17" {
						key = st.Target
					}
				case "MemberAdded", "MemberRevoked":
					key = st.Target
				case "MemberAddressChanged":
					key = st.Target + "/" + st.Replacement
				case "EmissionCalculatedV2":
					key = st.Record
				}
				if ev.Key != key {
					fail("events.key", key, ev.Key, "event primary key")
				}
			}
		}
	}
	if !reflect.DeepEqual(b.Scope, a.Scope) || !reflect.DeepEqual(b.Manifest, a.Manifest) || !reflect.DeepEqual(b.RecordKeys, a.RecordKeys) || b.ChainID != a.ChainID || b.Contracts != a.Contracts {
		fail("scope", "same scope/chain/contracts", "changed", "observation identity changed")
	}
	return a04Sorted(vs)
}

// Fixtures below are hand-written observations. No fixture uses a checker or a
// transition builder to obtain expected output. Clone only protects input ownership.
func a04Clone[T any](v T) T { p, _ := json.Marshal(v); var c T; _ = json.Unmarshal(p, &c); return c }
func a04Hist(proposed, approved []string) a04History {
	h := a04History{Complete: true, ExpectedProposed: proposed, ObservedProposed: append([]string(nil), proposed...), ExpectedApproved: approved, ObservedApproved: append([]string(nil), approved...)}
	for _, key := range proposed {
		h.Facts = append(h.Facts, a04HistoryFact{key, "Proposed", "reg", true, 1, 0, "history-header", true})
	}
	for _, key := range approved {
		h.Facts = append(h.Facts, a04HistoryFact{key, "Approved", "reg", true, 1, 1, "history-header", true})
	}
	return h
}

const a04Zero = "0000000000000000000000000000000000000000000000000000000000000000"

func a04Patch(m map[string]string, p map[string]string) {
	for k, v := range p {
		m[k] = v
	}
}
