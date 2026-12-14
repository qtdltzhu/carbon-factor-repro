package contracts_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const a04EvidenceSchema = "a04-e1-evidence/1.1"
const a04EvidenceSpecPath = "protocol-notes.md"

type a04StageManifest struct {
	RunID         string            `json:"run_id"`
	StageID       string            `json:"stage_id"`
	SourceRoot    string            `json:"source_root"`
	OutputPath    string            `json:"output_path"`
	SpecSHA256    string            `json:"spec_sha256"`
	SourceSHA256  map[string]string `json:"source_sha256"`
	ExpectedTests []string          `json:"expected_tests"`
	ScenarioSeed  *int              `json:"scenario_seed"`
	SeedReason    string            `json:"seed_reason"`
}

type a04EvidenceEvent struct {
	Schema          string               `json:"schema_version"`
	RunID           string               `json:"run_id"`
	StageID         string               `json:"stage_id"`
	CaseID          string               `json:"case_id"`
	BranchID        string               `json:"branch_id"`
	StepID          string               `json:"step_id"`
	QueryID         string               `json:"query_id"`
	Kind            string               `json:"kind"`
	Complete        bool                 `json:"complete"`
	Snapshot        *a04Snapshot         `json:"snapshot"`
	History         *a04History          `json:"history"`
	Step            *a04Step             `json:"step"`
	Before          *a04Snapshot         `json:"before"`
	After           *a04Snapshot         `json:"after"`
	Result          *a04OperationResult  `json:"result"`
	Query           *a04Query            `json:"query"`
	Expected        *a04Expected         `json:"expected"`
	Actual          *a04Actual           `json:"actual"`
	Violations      []a04Violation       `json:"violations"`
	SourceRef       *a04SourceRef        `json:"source_ref"`
	Header          *a04EvidenceHeader   `json:"header"`
	ReceiptCheck    string               `json:"receipt_check"`
	FieldDiff       map[string][2]string `json:"field_diff"`
	QueryIDs        []string             `json:"query_ids"`
	FailureType     string               `json:"failure_type"`
	OriginalError   string               `json:"original_error"`
	PublicOperation *a04PublicOperation  `json:"public_operation"`
	EmissionX1e4    *string              `json:"emission_x1e4"`
	NotRun          *a04NotRun           `json:"not_run"`
}
type a04PublicOperation struct {
	Transaction        string `json:"transaction_rlp"`
	Hash               string `json:"transaction_hash"`
	Sender             string `json:"sender"`
	Calldata           string `json:"calldata"`
	Receipt            string `json:"receipt_json"`
	RevertData         string `json:"revert_data"`
	RevertError        string `json:"revert_error"`
	RevertBlock        string `json:"revert_block"`
	RevertBasis        string `json:"revert_basis"`
	RevertFrom         string `json:"revert_from"`
	RevertTo           string `json:"revert_to"`
	RevertInput        string `json:"revert_input"`
	RevertGas          string `json:"revert_gas"`
	RevertReturn       string `json:"revert_return"`
	RevertDecodeSource string `json:"revert_decode_source"`
}

type a04NotRun struct {
	FailedStepID  string `json:"failed_step_id"`
	FailedQueryID string `json:"failed_query_id"`
	Reason        string `json:"reason"`
}
type a04EvidenceHeader struct {
	Number string `json:"number"`
	Hash   string `json:"hash"`
	Time   uint64 `json:"time,string"`
}
type a04SourceRef struct {
	RunID    string `json:"run_id"`
	StageID  string `json:"stage_id"`
	CaseID   string `json:"case_id"`
	BranchID string `json:"branch_id"`
	StepID   string `json:"step_id"`
	QueryID  string `json:"query_id"`
}
type a04Replay struct {
	Schema       string              `json:"schema_version"`
	SpecID       string              `json:"spec_id"`
	RunID        string              `json:"run_id"`
	StageID      string              `json:"stage_id"`
	SourceSHA256 map[string]string   `json:"source_sha256"`
	CaseID       string              `json:"case_id"`
	BranchID     string              `json:"branch_id"`
	StepIDs      []string            `json:"step_ids"`
	QueryIDs     []string            `json:"query_ids"`
	StepQueries  map[string][]string `json:"step_queries"`
	Events       []a04EvidenceEvent  `json:"events"`
}
type a04JournalFile interface {
	Write([]byte) (int, error)
	Sync() error
	Close() error
}
type a04Journal struct{ file a04JournalFile }
type a04TraceRef struct {
	CaseID       string `json:"case_id"`
	BranchID     string `json:"branch_id"`
	Path         string `json:"path"`
	ReplaySHA256 string `json:"replay_sha256"`
}
type a04ReplayIndex struct {
	Schema  string        `json:"schema_version"`
	RunID   string        `json:"run_id"`
	StageID string        `json:"stage_id"`
	Traces  []a04TraceRef `json:"traces"`
}

func a04RelativePath(name string) bool {
	return name != "" && !filepath.IsAbs(name) && filepath.ToSlash(filepath.Clean(name)) == name && name != ".." && !strings.HasPrefix(name, "../") && !strings.Contains(name, ":")
}
func a04VerifySource(root string, source map[string]string) error {
	if !filepath.IsAbs(root) || len(source) == 0 {
		return fmt.Errorf("absolute source root and nonempty manifest required")
	}
	for name, want := range source {
		if !a04RelativePath(name) {
			return fmt.Errorf("unsafe source path")
		}
		p, e := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if e != nil || fmt.Sprintf("%x", sha256.Sum256(p)) != want {
			return fmt.Errorf("current source drift: %s", name)
		}
	}
	return nil
}
func a04StrictJSON(p []byte, out interface{}) error {
	dec := json.NewDecoder(bytes.NewReader(p))
	dec.UseNumber()
	var walk func() error
	walk = func() error {
		tok, e := dec.Token()
		if e != nil {
			return e
		}
		d, ok := tok.(json.Delim)
		if !ok {
			return nil
		}
		switch d {
		case '{':
			seen := map[string]bool{}
			for dec.More() {
				k, e := dec.Token()
				if e != nil {
					return e
				}
				key, ok := k.(string)
				if !ok || seen[key] {
					return fmt.Errorf("duplicate JSON key")
				}
				seen[key] = true
				if e = walk(); e != nil {
					return e
				}
			}
		case '[':
			for dec.More() {
				if e = walk(); e != nil {
					return e
				}
			}
		default:
			return fmt.Errorf("unexpected delimiter")
		}
		_, e = dec.Token()
		return e
	}
	if e := walk(); e != nil {
		return e
	}
	if _, e := dec.Token(); e != io.EOF {
		return fmt.Errorf("trailing JSON")
	}
	var raw interface{}
	dec = json.NewDecoder(bytes.NewReader(p))
	dec.UseNumber()
	if e := dec.Decode(&raw); e != nil {
		return e
	}
	var shape func(interface{}, reflect.Type) error
	shape = func(v interface{}, typ reflect.Type) error {
		if v == nil {
			if typ.Kind() == reflect.Ptr || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Map {
				return nil
			}
			return fmt.Errorf("null required %s", typ)
		}
		for typ.Kind() == reflect.Ptr {
			typ = typ.Elem()
		}
		switch typ.Kind() {
		case reflect.Struct:
			if typ == reflect.TypeOf(big.Int{}) {
				return nil
			}
			obj, ok := v.(map[string]interface{})
			if !ok {
				return fmt.Errorf("expected object")
			}
			fields := map[string]reflect.Type{}
			for i := 0; i < typ.NumField(); i++ {
				f := typ.Field(i)
				tag := strings.Split(f.Tag.Get("json"), ",")[0]
				if tag != "" && tag != "-" {
					fields[tag] = f.Type
				}
			}
			if len(obj) != len(fields) {
				return fmt.Errorf("missing or unknown field in %s", typ.Name())
			}
			for k, value := range obj {
				ft, ok := fields[k]
				if !ok {
					return fmt.Errorf("unknown field %s", k)
				}
				if e := shape(value, ft); e != nil {
					return e
				}
			}
		case reflect.Slice, reflect.Array:
			arr, ok := v.([]interface{})
			if !ok {
				return fmt.Errorf("expected array")
			}
			if typ.Kind() == reflect.Array && len(arr) != typ.Len() {
				return fmt.Errorf("wrong fixed array length")
			}
			for _, value := range arr {
				if e := shape(value, typ.Elem()); e != nil {
					return e
				}
			}
		case reflect.Map:
			obj, ok := v.(map[string]interface{})
			if !ok {
				return fmt.Errorf("expected map")
			}
			for _, value := range obj {
				if e := shape(value, typ.Elem()); e != nil {
					return e
				}
			}
		}
		return nil
	}
	if e := shape(raw, reflect.TypeOf(out)); e != nil {
		return e
	}
	return json.Unmarshal(p, out)
}
func a04ValidateEvents(events []a04EvidenceEvent, steps, queries []string, plan map[string][]string) error {
	if len(events) == 0 || events[0].Kind != "initial" || len(steps) == 0 || len(plan) != len(steps) {
		return fmt.Errorf("missing frozen plan/initial")
	}
	seenPlan := map[string]bool{}
	flat := []string{}
	seenQueryPlan := map[string]bool{}
	for _, id := range steps {
		ids, ok := plan[id]
		if id == "" || seenPlan[id] || !ok {
			return fmt.Errorf("invalid step plan")
		}
		seenPlan[id] = true
		for _, q := range ids {
			if q == "" || seenQueryPlan[q] {
				return fmt.Errorf("invalid query plan")
			}
			seenQueryPlan[q] = true
			flat = append(flat, q)
		}
	}
	if len(flat) != len(queries) {
		return fmt.Errorf("query plan mismatch")
	}
	for i := range flat {
		if flat[i] != queries[i] {
			return fmt.Errorf("query plan order mismatch")
		}
	}
	base := events[0]
	if base.RunID == "" || base.CaseID == "" || base.BranchID == "" || !a04Set([]string{"smoke", "trajectories", "replay"})[base.StageID] {
		return fmt.Errorf("invalid identity")
	}
	si, qi := 0, 0
	pending, activeStep := "", ""
	var frozen a04EvidenceEvent
	var previous *a04Snapshot
	declared := []string{}
	di := 0
	failed := false
	failedStep, failedQuery := "", ""
	failureKinds := a04Set([]string{"invariant_failure", "match_mismatch", "unexpected_accept", "unexpected_revert", "state_delta_mismatch", "record_changed_on_reject", "observation_error", "harness_timing_failure", "spec_unresolved", "evidence_io_error", "source_drift", "timeout", "no_tests_selected"})
	snapshot := func(value *a04Snapshot, observationFailure bool) error {
		if value == nil {
			return fmt.Errorf("missing snapshot")
		}
		if !value.Complete || len(value.Errors) > 0 {
			if !observationFailure || len(value.Errors) == 0 {
				return fmt.Errorf("unexplained observation failure")
			}
			return nil
		}
		if value.SpecID != a04Spec || value.BlockNumber == "" || value.BlockHash == "" || value.EndBlockHash != value.BlockHash || value.ChainID == "" {
			return fmt.Errorf("invalid snapshot coordinates")
		}
		for _, address := range value.Contracts {
			if address == "" {
				return fmt.Errorf("missing contract identity")
			}
		}
		return nil
	}
	for i, v := range events {
		if v.Schema != a04EvidenceSchema || v.RunID != base.RunID || v.StageID != base.StageID || v.CaseID != base.CaseID || v.BranchID != base.BranchID {
			return fmt.Errorf("event identity mismatch")
		}
		isTail := v.Kind == "step_not_run" || v.Kind == "query_not_run"
		if failed && !isTail {
			return fmt.Errorf("execution resumed after terminal failure")
		}
		if v.FailureType != "" {
			if !failureKinds[v.FailureType] || v.OriginalError == "" || isTail {
				return fmt.Errorf("invalid failure classification")
			}
		} else if len(v.Violations) > 0 {
			return fmt.Errorf("unclassified counterexample")
		}
		if !isTail && v.NotRun != nil {
			return fmt.Errorf("unexpected not_run metadata")
		}
		switch v.Kind {
		case "initial":
			if i != 0 || !v.Complete || v.History == nil || v.StepID != "" || v.QueryID != "" {
				return fmt.Errorf("invalid initial")
			}
			if e := snapshot(v.Snapshot, v.FailureType == "observation_error"); e != nil {
				return e
			}
			previous = v.Snapshot
		case "step_started":
			if pending != "" || si >= len(steps) || v.StepID != steps[si] || v.Complete || v.Step == nil || v.Before == nil || v.QueryID != "" || di != len(declared) {
				return fmt.Errorf("invalid started step")
			}
			if !reflect.DeepEqual(previous, v.Before) || !reflect.DeepEqual(v.QueryIDs, plan[v.StepID]) {
				return fmt.Errorf("snapshot/query continuity mismatch")
			}
			if e := snapshot(v.Before, false); e != nil {
				return e
			}
			if e := a04EvidenceOperation(*v.Step); e != nil {
				return e
			}
			if v.Step.ID != v.StepID || v.FailureType != "" {
				return fmt.Errorf("invalid frozen step")
			}
			pending = v.StepID
			frozen = v
			declared = plan[v.StepID]
			di = 0
		case "step_completed":
			observationFailure := v.FailureType == "observation_error"
			if pending == "" || v.StepID != pending || !v.Complete || v.Step == nil || v.Before == nil || v.After == nil || v.QueryID != "" {
				return fmt.Errorf("invalid completed step")
			}
			if !reflect.DeepEqual(v.Step, frozen.Step) || !reflect.DeepEqual(v.Before, frozen.Before) || !reflect.DeepEqual(v.QueryIDs, frozen.QueryIDs) {
				return fmt.Errorf("frozen expectation/before changed")
			}
			if e := snapshot(v.After, observationFailure); e != nil {
				return e
			}
			if observationFailure && v.Result == nil {
				if v.ReceiptCheck != "observation_failed" || v.Header != nil {
					return fmt.Errorf("invalid failed observation receipt")
				}
			} else {
				if v.Result == nil || v.Header == nil || v.Header.Number != v.After.BlockNumber || v.Header.Hash != v.After.BlockHash || v.Header.Time != v.After.Time || v.Result.Time != v.Header.Time {
					return fmt.Errorf("operation header mismatch")
				}
				if !a04Set([]string{"success", "reject", "time", "observation_error"})[v.Result.ObservedOutcome] {
					return fmt.Errorf("unknown observed outcome")
				}
				if v.Step.Kind == "D25" {
					if v.Result.Tx != nil || v.Result.Receipt != nil || v.Result.Mined || len(v.Result.Events) > 0 || v.Result.ObservedOutcome != "time" || v.ReceiptCheck != "not_applicable" {
						return fmt.Errorf("time step has transaction receipt")
					}
				} else if v.Result.Mined {
					if v.Result.Tx == nil || v.Result.Receipt == nil || *v.Result.Receipt > 1 || v.ReceiptCheck != "checked" {
						return fmt.Errorf("invalid mined receipt")
					}
					if (*v.Result.Receipt == 1 && v.Result.ObservedOutcome != "success") || (*v.Result.Receipt == 0 && v.Result.ObservedOutcome != "reject") {
						return fmt.Errorf("receipt/outcome contradiction")
					}
				} else if v.Result.Receipt != nil || v.ReceiptCheck != "not_mined" || !observationFailure || v.Result.ObservedOutcome != "observation_error" {
					return fmt.Errorf("invalid unmined observation")
				}
				if v.Result.ObservedOutcome != v.Step.Outcome && v.FailureType == "" {
					return fmt.Errorf("unclassified operation mismatch")
				}
			}
			activeStep = pending
			previous = v.After
			pending = ""
			si++
		case "query":
			if pending != "" || v.StepID != activeStep || qi >= len(queries) || v.QueryID != queries[qi] || di >= len(declared) || declared[di] != v.QueryID || !v.Complete || v.Query == nil || v.Expected == nil || v.Actual == nil {
				return fmt.Errorf("invalid query association")
			}
			if !a04Set([]string{"registry", "estimate", "commit"})[v.Query.Surface] || v.Expected.Surface != v.Query.Surface || v.Actual.Surface != v.Query.Surface || v.Expected.BlockHash != previous.BlockHash || v.Actual.BlockHash != previous.BlockHash {
				return fmt.Errorf("query block/surface mismatch")
			}
			di++
			qi++
		case "step_not_run", "query_not_run":
			if !failed || pending != "" || v.NotRun == nil || v.NotRun.FailedStepID != failedStep || v.NotRun.FailedQueryID != failedQuery || strings.TrimSpace(v.NotRun.Reason) == "" {
				return fmt.Errorf("unexplained not_run")
			}
			expected := a04EvidenceEvent{Schema: v.Schema, RunID: v.RunID, StageID: v.StageID, CaseID: v.CaseID, BranchID: v.BranchID, StepID: v.StepID, QueryID: v.QueryID, Kind: v.Kind, Complete: true, SourceRef: v.SourceRef, NotRun: v.NotRun}
			if v.Kind == "step_not_run" {
				if si >= len(steps) || v.StepID != steps[si] || v.QueryID != "" || di != len(declared) {
					return fmt.Errorf("invalid not_run step order")
				}
				expected.QueryIDs = plan[v.StepID]
				expected.Step = v.Step
				if v.Step != nil && v.Step.ID != v.StepID {
					return fmt.Errorf("wrong frozen tail step identity")
				}
				activeStep = v.StepID
				declared = plan[v.StepID]
				di = 0
				si++
			} else {
				expected.Query = v.Query
				if v.StepID != activeStep || qi >= len(queries) || v.QueryID != queries[qi] || di >= len(declared) || declared[di] != v.QueryID {
					return fmt.Errorf("invalid not_run query order")
				}
				qi++
				di++
			}
			if !reflect.DeepEqual(v, expected) {
				return fmt.Errorf("fabricated not_run observation")
			}
		default:
			return fmt.Errorf("unknown event kind")
		}
		if v.FailureType != "" {
			failed = true
			failedStep = v.StepID
			failedQuery = v.QueryID
		}
	}
	if pending != "" || si != len(steps) || qi != len(queries) || di != len(declared) {
		return fmt.Errorf("incomplete evidence")
	}
	return nil
}

func a04EvidenceOperation(step a04Step) error {
	valid := false
	for i := 1; i <= 25; i++ {
		if step.Kind == fmt.Sprintf("D%02d", i) {
			valid = true
		}
	}
	if !valid {
		return fmt.Errorf("unknown operation kind")
	}
	want := "success"
	if step.Kind == "D24" {
		want = "reject"
	}
	if step.Kind == "D25" {
		want = "time"
	}
	if step.Outcome != want {
		return fmt.Errorf("invalid declared outcome")
	}
	return nil
}
func a04WriteEvents(path string, events []a04EvidenceEvent) (err error) {
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	return a04WriteJournal(f, events)
}
func a04WriteJournal(f a04JournalFile, events []a04EvidenceEvent) (err error) {
	j := a04Journal{file: f}
	defer func() {
		if e := f.Close(); err == nil {
			err = e
		}
	}()
	for _, event := range events {
		if e := j.Append(event); e != nil {
			return e
		}
	}
	return nil
}
func (j *a04Journal) Append(event a04EvidenceEvent) error {
	if event.Schema != a04EvidenceSchema || event.RunID == "" || event.StageID == "" || event.CaseID == "" || event.BranchID == "" {
		return fmt.Errorf("invalid journal identity")
	}
	p, e := json.Marshal(event)
	if e != nil {
		return e
	}
	p = append(p, '\n')
	n, e := j.file.Write(p)
	if e != nil {
		return e
	}
	if n != len(p) {
		return io.ErrShortWrite
	}
	return j.file.Sync()
}

type a04FaultJournal struct {
	*os.File
	failure string
	err     error
}

func (f *a04FaultJournal) Write(p []byte) (int, error) {
	if f.failure == "write" {
		return 0, f.err
	}
	if f.failure == "short_write" {
		return 0, nil
	}
	return f.File.Write(p)
}
func (f *a04FaultJournal) Sync() error {
	if e := f.File.Sync(); e != nil {
		return e
	}
	if f.failure == "sync" {
		return f.err
	}
	return nil
}
func (f *a04FaultJournal) Close() error {
	if e := f.File.Close(); e != nil {
		return e
	}
	if f.failure == "close" {
		return f.err
	}
	return nil
}

func a04TestSeal(t *testing.T, root string) {
	t.Helper()
	hashes := map[string]string{}
	entries, e := os.ReadDir(root)
	if e != nil {
		t.Fatal(e)
	}
	for _, entry := range entries {
		if entry.Name() == "SHA256SUMS" {
			continue
		}
		p, e := os.ReadFile(filepath.Join(root, entry.Name()))
		if e != nil {
			t.Fatal(e)
		}
		hashes[entry.Name()] = fmt.Sprintf("%x", sha256.Sum256(p))
	}
	p, e := json.Marshal(hashes)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(root, "SHA256SUMS"), p, 0600); e != nil {
		t.Fatal(e)
	}
}
func a04EvidenceRows(events []a04EvidenceEvent, queries bool) []a04EvidenceEvent {
	rows := []a04EvidenceEvent{}
	for _, e := range events {
		if (queries && (e.Kind == "query" || e.Kind == "query_not_run")) || (!queries && (e.Kind == "step_started" || e.Kind == "step_completed" || e.Kind == "step_not_run")) {
			rows = append(rows, e)
		}
	}
	return rows
}

func a04WriteC01(t *testing.T, directory, leaf string, r a04Replay) {
	t.Helper()
	write := func(path string, value interface{}) []byte {
		p, e := json.Marshal(value)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, p, 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	p := write(filepath.Join(leaf, "replay.json"), r)
	write(filepath.Join(leaf, "initial.json"), r.Events[0])
	for _, queries := range []bool{false, true} {
		name := "steps.jsonl"
		if queries {
			name = "queries.jsonl"
		}
		if e := a04WriteEvents(filepath.Join(leaf, name), a04EvidenceRows(r.Events, queries)); e != nil {
			t.Fatal(e)
		}
	}
	correctness := "passed"
	for _, e := range r.Events {
		if e.FailureType != "" {
			correctness = "failed"
		}
	}
	summary := map[string]interface{}{"run_id": r.RunID, "stage_id": r.StageID, "case_id": r.CaseID, "branch_id": r.BranchID, "execution_plan_id": "a04-trajectories/1", "step_count": len(r.StepIDs), "query_count": len(r.QueryIDs), "correctness_status": correctness, "callers": []string{"A", "P", "R0", "U", "V", "Z"}}
	if r.CaseID == "C01" {
		summary["execution_plan_id"] = "a04-c01/1"
	}
	write(filepath.Join(leaf, "summary.json"), summary)
	a04TestSeal(t, leaf)
	index := a04ReplayIndex{Schema: a04EvidenceSchema, RunID: r.RunID, StageID: r.StageID}
	if old, err := os.ReadFile(filepath.Join(directory, "replay.json")); err == nil {
		if err = a04StrictJSON(old, &index); err != nil {
			t.Fatal(err)
		}
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	path := "traces/" + r.CaseID
	if r.BranchID != "main" {
		path += "/" + r.BranchID
	}
	for _, ref := range index.Traces {
		if ref.Path == path {
			t.Fatal("duplicate trace write")
		}
	}
	index.Traces = append(index.Traces, a04TraceRef{r.CaseID, r.BranchID, path, fmt.Sprintf("%x", sha256.Sum256(p))})
	write(filepath.Join(directory, "replay.json"), index)
	write(filepath.Join(directory, "summary.json"), summary)
	if e := a04ValidateEvents(r.Events, r.StepIDs, r.QueryIDs, r.StepQueries); e != nil {
		t.Fatal(e)
	}
}

// Canonical marker requires the actual C01 inputs and complete independent rechecks.
func a04ObservationFailure(e *a04EvidenceEvent, err error) {
	e.FailureType = "observation_error"
	e.OriginalError = err.Error()
	if e.Result != nil {
		e.Result.ErrorSource = "operation"
		if !e.Result.Mined && e.Step.Kind != "D25" {
			e.Result.ObservedOutcome = "observation_error"
			e.ReceiptCheck = "not_mined"
		}
	}
	if e.After == nil || !e.After.Complete {
		e.Result = nil
		e.Header = nil
		e.ReceiptCheck = "observation_failed"
	}
}
