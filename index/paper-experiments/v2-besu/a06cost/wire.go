// Package a06cost measures the two offline adapters using common wire rules.
package a06cost

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	vc "carbon-chain-lab/paper-experiments/v2-besu/a05snapshot"
	dmt "carbon-chain-lab/paper-experiments/v2-besu/a06dmt"
	"github.com/ugorji/go/codec"
)

// The schema is fixed by the S5W1 version, the adapter and the request.
// Structs are positional arrays in Go declaration order. Strings (including
// payload/provenance strings) carry raw bytes. Every message stands alone.
var wireFormat = func() *codec.MsgpackHandle {
	h := &codec.MsgpackHandle{WriteExt: true}
	h.StructToArray = true
	h.StringToRaw = true
	h.ErrorIfNoArrayExpand = true
	h.ErrorIfNoField = true
	return h
}()

func encode(value any) ([]byte, error) {
	var data []byte
	if err := codec.NewEncoderBytes(&data, wireFormat).Encode(value); err != nil {
		return nil, err
	}
	return data, nil
}

func decodeProof[T any](data []byte) (*T, error) {
	decoder := codec.NewDecoderBytes(data, wireFormat)
	var proof *T
	if err := decoder.Decode(&proof); err != nil {
		return nil, err
	}
	if proof == nil {
		return nil, errors.New("nil S5 proof")
	}
	if decoder.NumBytesRead() != len(data) {
		return nil, errors.New("trailing S5 proof bytes")
	}
	return proof, nil
}

func EncodeVC(p *vc.Proof) ([]byte, error) {
	if p == nil {
		return nil, errors.New("nil VC proof")
	}
	return encode(p)
}

func DecodeVC(data []byte) (*vc.Proof, error) { return decodeProof[vc.Proof](data) }

func EncodeDMT(p *dmt.Proof) ([]byte, error) {
	if p == nil {
		return nil, errors.New("nil DMT proof")
	}
	return encode(p)
}

func DecodeDMT(data []byte) (*dmt.Proof, error) { return decodeProof[dmt.Proof](data) }

// OutputBytes materializes the common full F for the requested business rows.
// Snapshot position, CID and version are already known request coordinates.
// Normalize both representations of empty sequences as in fields-v1.
func OutputBytes(rows []vc.Row) ([]byte, error) {
	canonical := make([]vc.Row, len(rows))
	copy(canonical, rows)
	for i := range canonical {
		r := &canonical[i]
		if len(r.Payload.Value) == 0 {
			r.Payload.Value = nil
		}
		if len(r.Interval.Regions) == 0 {
			r.Interval.Regions = nil
		}
	}
	return encode(canonical)
}

const headerLength = 12

// WrapResponse forms the actual two-section S5W1 response. Both adapters
// return the same output section plus their complete native witness. Any F
// repeated in that witness remains part of the measured additional material.
func WrapResponse(output, witness []byte) ([]byte, error) {
	total := uint64(headerLength) + uint64(len(output)) + uint64(len(witness))
	if uint64(len(output)) > math.MaxUint32 || uint64(len(witness)) > math.MaxUint32 || total > math.MaxInt {
		return nil, errors.New("S5 response exceeds frame length")
	}
	frame := make([]byte, int(total))
	copy(frame, "S5W1")
	binary.BigEndian.PutUint32(frame[4:8], uint32(len(output)))
	binary.BigEndian.PutUint32(frame[8:12], uint32(len(witness)))
	copy(frame[headerLength:], output)
	copy(frame[headerLength+len(output):], witness)
	return frame, nil
}

// SplitResponse rejects truncated frames and trailing bytes. Sections alias
// the frame and should be treated as read-only. The caller verifies the proof
// under its trusted root and compares OutputBytes(verifiedRows) with output.
func SplitResponse(frame []byte) (output, witness []byte, err error) {
	if len(frame) < headerLength || string(frame[:4]) != "S5W1" {
		return nil, nil, errors.New("invalid S5 wire header")
	}
	outLen := binary.BigEndian.Uint32(frame[4:8])
	witnessLen := binary.BigEndian.Uint32(frame[8:12])
	if uint64(outLen)+uint64(witnessLen) != uint64(len(frame)-headerLength) {
		return nil, nil, fmt.Errorf("invalid S5 response section lengths %d/%d", outLen, witnessLen)
	}
	split := headerLength + int(outLen)
	return frame[headerLength:split], frame[split:], nil
}
