// Package a06cost measures the two previously validated local indexes using
// the same operation projection, publication cutoffs and detached requests.
package a06cost

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/bits"
	"os"
	"path/filepath"

	vc "carbon-chain-lab/paper-experiments/v2-besu/a05snapshot"
	dmt "carbon-chain-lab/paper-experiments/v2-besu/a06dmt"
)

type measurementClock struct {
	source string
	hz     int64
	read   func() int64
}

func ticksToNS(delta, hz int64) int64 {
	if delta < 0 || hz <= 0 {
		panic("invalid measurement clock interval or frequency")
	}
	// Multiply in 128 bits so a multi-second or long-running interval cannot
	// overflow before division. Reject values outside the raw int64 ns schema.
	hi, lo := bits.Mul64(uint64(delta), 1_000_000_000)
	if hi >= uint64(hz) {
		panic("measurement interval exceeds nanosecond range")
	}
	ns, _ := bits.Div64(hi, lo, uint64(hz))
	if ns > math.MaxInt64 {
		panic("measurement interval exceeds nanosecond range")
	}
	return int64(ns)
}

func (c measurementClock) since(start int64) int64 { return ticksToNS(c.read()-start, c.hz) }

type Request struct {
	Position int64
	CID      string
	Version  uint32   // zero requests Q2; a positive version requests Q1 and Q3
	Want     []vc.Row // independent oracle, accessed only after the measured verification
}

type SideResult struct {
	Writer           map[string]any `json:"writer"`
	ClockSource      string         `json:"clock_source"`
	ClockFrequencyHz int64          `json:"clock_frequency_hz"`
	Adapter          string         `json:"adapter"`
	DBFile           string         `json:"db_file"`
	InitialSpace     CompactSize    `json:"initial_space"`
	FinalSpace       CompactSize    `json:"final_space"`
	Steps            []Step         `json:"steps"`
	Queries          []Query        `json:"queries"`
}

type Step struct {
	Position        int64  `json:"position"`
	CIDHex          string `json:"cid_hex"`
	Version         uint32 `json:"version"`
	Kind            string `json:"kind"`
	Root            string `json:"root"`
	Seed            bool   `json:"seed"`
	PublishNS       int64  `json:"publish_ns"`
	NewObjects      int64  `json:"new_objects"`
	NewPayloadBytes int64  `json:"new_payload_bytes"`
}

type Query struct {
	WitnessSHA256   string `json:"witness_sha256"`
	Position        int64  `json:"position"`
	CIDHex          string `json:"cid_hex"`
	Version         uint32 `json:"version"`
	Task            string `json:"task"`
	Root            string `json:"root"`
	ProveNS         int64  `json:"prove_ns"`
	ResponseBuildNS int64  `json:"response_build_ns"`
	VerifyNS        int64  `json:"verify_ns"`
	WireVerifyNS    int64  `json:"wire_verify_ns"`
	TotalBytes      int64  `json:"total_bytes"`
	OutputBytes     int64  `json:"output_bytes"`
	OutputSHA256    string `json:"output_sha256"`
	AdditionalBytes int64  `json:"additional_bytes"`
	WitnessBytes    int64  `json:"witness_bytes"`
}

type sideStore[P any] interface {
	Close() error
	Head() (vc.Snapshot, error)
	Publish(vc.Operation) (vc.Snapshot, error)
	Read(int64) (vc.Snapshot, vc.Series, error)
	ProveVersion(int64, []byte, uint32) (*P, error)
	ProveHistory(int64, []byte) (*P, error)
}

type witnessCodec[P any] struct {
	encode  func(*P) ([]byte, error)
	decode  func([]byte) (*P, error)
	version func(string, []byte, uint32, *P) (vc.Row, bool)
	history func(string, []byte, *P) ([]vc.Row, bool)
}

// RunSide requires a fresh database. seedOps is an explicit prefix length,
// including zero. Each native Publish receives an already assembled operation
// and its exact expected base. Instrumentation does not provide a new root or
// any precomputed successor digest. Partial successful records survive errors.
func RunSide(dir, adapter string, ops []vc.Operation, requests []Request, seedOps int) (SideResult, error) {
	if adapter != "vc" && adapter != "dmt" {
		return SideResult{}, fmt.Errorf("unsupported adapter %q", adapter)
	}
	if seedOps < 0 || seedOps > len(ops) {
		return SideResult{}, errors.New("seed length outside operation sequence")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return SideResult{}, err
	}
	path := filepath.Join(dir, adapter+".sqlite")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return SideResult{}, err
	}
	if err = file.Close(); err != nil {
		return SideResult{}, err
	}
	result := SideResult{Adapter: adapter, DBFile: path}
	if adapter == "vc" {
		s, err := vc.Open(path)
		if err != nil {
			return result, err
		}
		codec := witnessCodec[vc.Proof]{EncodeVC, DecodeVC, vc.VerifyVersion, vc.VerifyHistory}
		return run(s, codec, result, ops, requests, seedOps)
	}
	s, err := dmt.Open(path)
	if err != nil {
		return result, err
	}
	codec := witnessCodec[dmt.Proof]{EncodeDMT, DecodeDMT, dmt.VerifyVersion, dmt.VerifyHistory}
	return run(s, codec, result, ops, requests, seedOps)
}

func run[P any](s sideStore[P], codec witnessCodec[P], result SideResult, ops []vc.Operation, requests []Request, seedOps int) (out SideResult, err error) {
	defer func() { err = errors.Join(err, s.Close()) }()
	clock, err := newMeasurementClock()
	if err != nil {
		return result, err
	}
	result.ClockSource, result.ClockFrequencyHz = clock.source, clock.hz
	if writer, ok := any(s).(interface {
		WriterSettings() (map[string]any, error)
	}); ok {
		result.Writer, err = writer.WriterSettings()
		if err != nil {
			return result, err
		}
	}
	observer, err := InitStorageObserver(result.DBFile, result.Adapter)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, observer.Close()) }()
	base, err := s.Head()
	if err != nil {
		return result, err
	}
	if base.Position != 0 {
		return result, errors.New("initial store is not at genesis")
	}
	previous, err := observer.Capture()
	if err != nil {
		return result, err
	}
	roots := []string{base.Root}
	initialPath := filepath.Join(filepath.Dir(result.DBFile), result.Adapter+"-initial.sqlite")
	if seedOps == 0 {
		result.InitialSpace, err = CompactSnapshot(result.DBFile, initialPath)
		if err != nil {
			return result, err
		}
	}
	for i, op := range ops {
		op.Base, op.Position, op.ExpectedRoot = base.Position, base.Position+1, base.Root
		start := clock.read()
		next, err := s.Publish(op)
		elapsed := clock.since(start)
		if err != nil {
			return result, fmt.Errorf("publish position %d: %w", op.Position, err)
		}
		if next.Position != op.Position || next.Root == "" {
			return result, fmt.Errorf("invalid publication at %d", op.Position)
		}
		current, err := observer.Capture()
		if err != nil {
			return result, err
		}
		growth, err := current.Delta(previous)
		if err != nil {
			return result, err
		}
		result.Steps = append(result.Steps, Step{Position: next.Position, CIDHex: hex.EncodeToString([]byte(op.CID)), Version: op.Version, Kind: op.Kind, Seed: i < seedOps, Root: next.Root, PublishNS: elapsed, NewObjects: growth.Objects, NewPayloadBytes: growth.PayloadBytes})
		base, previous = next, current
		roots = append(roots, next.Root)
		if i+1 == seedOps {
			result.InitialSpace, err = CompactSnapshot(result.DBFile, initialPath)
			if err != nil {
				return result, err
			}
		}
	}
	finalPath := filepath.Join(filepath.Dir(result.DBFile), result.Adapter+"-final.sqlite")
	result.FinalSpace, err = CompactSnapshot(result.DBFile, finalPath)
	if err != nil {
		return result, err
	}
	for _, req := range requests {
		if req.Position < 0 || req.Position >= int64(len(roots)) || len(req.CID) != 32 {
			return result, fmt.Errorf("invalid request at position %d", req.Position)
		}
		q, err := measureQuery(s, codec, roots[req.Position], req, clock)
		if err != nil {
			return result, fmt.Errorf("query position %d version %d: %w", req.Position, req.Version, err)
		}
		result.Queries = append(result.Queries, q)
	}
	return result, nil
}

func measureQuery[P any](s sideStore[P], codec witnessCodec[P], root string, req Request, clock measurementClock) (Query, error) {
	cid := []byte(req.CID)
	q := Query{Position: req.Position, CIDHex: hex.EncodeToString(cid), Version: req.Version, Root: root, Task: "Q1+Q3"}
	if req.Version == 0 {
		q.Task = "Q2"
	}
	start := clock.read()
	var p *P
	var err error
	if req.Version == 0 {
		p, err = s.ProveHistory(req.Position, cid)
	} else {
		p, err = s.ProveVersion(req.Position, cid, req.Version)
	}
	q.ProveNS = clock.since(start)
	if err != nil {
		return q, err
	}
	// Produce the explicit answer from this server's own historical store.
	// The complete response time includes this second read and both encoders.
	snap, series, err := s.Read(req.Position)
	if err != nil {
		return q, err
	}
	rows := series[req.CID]
	if snap.Root != root || len(rows) == 0 || uint64(req.Version) > uint64(len(rows)) {
		return q, errors.New("response fields unavailable at requested coordinate")
	}
	if req.Version > 0 {
		rows = rows[req.Version-1 : req.Version]
	}
	data, err := OutputBytes(rows)
	if err != nil {
		return q, err
	}
	witness, err := codec.encode(p)
	if err != nil {
		return q, err
	}
	frame, err := WrapResponse(data, witness)
	if err != nil {
		return q, err
	}
	q.ResponseBuildNS = clock.since(start)
	q.TotalBytes, q.WitnessBytes, q.OutputBytes = int64(len(frame)), int64(len(witness)), int64(len(data))
	q.AdditionalBytes = q.TotalBytes - q.OutputBytes

	start = clock.read()
	advertised, proofData, err := SplitResponse(frame)
	if err != nil {
		return q, err
	}
	p, err = codec.decode(proofData)
	if err != nil {
		return q, err
	}
	nativeStart := clock.read()
	var verified []vc.Row
	var ok bool
	if req.Version == 0 {
		verified, ok = codec.history(root, cid, p)
	} else {
		var row vc.Row
		row, ok = codec.version(root, cid, req.Version, p)
		verified = []vc.Row{row}
	}
	q.VerifyNS = clock.since(nativeStart)
	if !ok {
		return q, errors.New("detached verification failed")
	}
	actual, err := OutputBytes(verified)
	if err != nil {
		return q, err
	}
	if !bytes.Equal(advertised, actual) {
		return q, errors.New("transmitted output differs from authenticated fields")
	}
	q.WireVerifyNS = clock.since(start)
	witnessHash := sha256.Sum256(witness)
	q.WitnessSHA256 = hex.EncodeToString(witnessHash[:])
	digest := sha256.Sum256(actual)
	q.OutputSHA256 = hex.EncodeToString(digest[:])

	want, err := OutputBytes(req.Want)
	if err != nil {
		return q, err
	}
	if !bytes.Equal(actual, want) {
		return q, errors.New("authenticated fields differ from independent expected output")
	}
	return q, nil
}
