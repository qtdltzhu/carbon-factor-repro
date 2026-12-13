// Package a06dmt adapts the Document Management Tree to operation-level
// snapshots. A raw 32-byte CID supplies the radix segments. Its terminal
// directory commits numbered versions and the content identifier of each row.
package a06dmt

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	a05 "carbon-chain-lab/paper-experiments/v2-besu/a05snapshot"
	"carbon-chain-lab/pkg/mpt"
)

const (
	branchKind    byte = 1
	directoryKind byte = 2
	recordKind    byte = 3
	cidLen             = 32
	edgeSize           = 4 + sha256.Size
)

func objectID(data []byte) string {
	h := sha256.New()
	h.Write([]byte("A06:DMT:1\x00"))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// Slots are CID octets on internal nodes and 1..L proposal numbers in the
// directory. The slot labels and cardinality enter the hash alongside the IDs.
type edge struct {
	slot uint32
	id   string
}

func encodeEdges(kind byte, coordinate []byte, edges []edge) []byte {
	data := append([]byte{kind}, coordinate...)
	data = binary.BigEndian.AppendUint32(data, uint32(len(edges)))
	for _, e := range edges {
		data = binary.BigEndian.AppendUint32(data, e.slot)
		id, _ := hex.DecodeString(e.id) // only locally generated SHA-256 IDs enter the encoder
		data = append(data, id...)
	}
	return data
}

func decodeEdges(data []byte, kind byte, coordinate []byte) ([]edge, error) {
	start := 1 + len(coordinate)
	if len(data) < start+4 || data[0] != kind || !bytes.Equal(data[1:start], coordinate) {
		return nil, errors.New("DMT node kind or coordinate mismatch")
	}
	n := binary.BigEndian.Uint32(data[start:])
	body := data[start+4:]
	if uint64(n)*edgeSize != uint64(len(body)) || (kind == branchKind && n > 256) {
		return nil, errors.New("invalid DMT child count")
	}
	if n == 0 && (kind != branchKind || coordinate[0] != 0) {
		return nil, errors.New("empty non-root node")
	}
	edges := make([]edge, 0, int(n))
	for len(body) > 0 {
		slot := binary.BigEndian.Uint32(body)
		if kind == directoryKind && slot != uint32(len(edges))+1 {
			return nil, errors.New("nonsequential directory slot")
		}
		if kind == branchKind && (slot > 255 || len(edges) > 0 && edges[len(edges)-1].slot >= slot) {
			return nil, errors.New("invalid radix slot")
		}
		edges = append(edges, edge{slot, hex.EncodeToString(body[4:edgeSize])})
		body = body[edgeSize:]
	}
	return edges, nil
}

// The business interval is derived from the payload's version and times.
// The two additional interval attributes and the lifecycle state are committed
// in the same document. Raw Go strings use Base64 in this fixed JSON grammar.
type document struct {
	Payload mpt.VersionedValue
	Regions []uint32
	Owner   uint64
	State   mpt.State
}

func rawStrings(p *mpt.VersionedValue) []*string {
	return []*string{&p.AttrCID, &p.MethHash, &p.Prov.SourceHash, &p.Prov.QARecord, &p.Prov.VoterSet, &p.Prov.TxHash}
}

func validCoordinates(r a05.Row, v uint32) bool {
	p, i := r.Payload, r.Interval
	if len(i.Regions) > math.MaxUint16 || p.Version != v || v == 0 || i.Ver != v ||
		i.From != p.ValidFrom || i.To != p.ValidTo || i.From <= 0 || (i.To != 0 && i.To < i.From) ||
		r.State < mpt.SSubmitted || r.State > mpt.SArchived {
		return false
	}
	if v == 1 {
		return p.PrevHash == ""
	}
	prev, err := hex.DecodeString(p.PrevHash)
	return err == nil && len(prev) == sha256.Size && hex.EncodeToString(prev) == p.PrevHash
}

func encodeRecord(cid []byte, r a05.Row) ([]byte, error) {
	d := document{r.Payload, r.Interval.Regions, r.Interval.Owner, r.State}
	if len(d.Payload.Value) == 0 {
		d.Payload.Value = nil
	}
	if len(d.Regions) == 0 {
		d.Regions = nil
	}
	for _, s := range rawStrings(&d.Payload) {
		*s = base64.StdEncoding.EncodeToString([]byte(*s))
	}
	body, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	return append(append([]byte{recordKind}, cid...), body...), nil
}

func decodeRecord(data, cid []byte, v uint32) (a05.Row, error) {
	if len(data) < cidLen+1 || data[0] != recordKind || !bytes.Equal(data[1:1+cidLen], cid) {
		return a05.Row{}, errors.New("record kind or CID mismatch")
	}
	var d document
	if err := json.Unmarshal(data[1+cidLen:], &d); err != nil {
		return a05.Row{}, err
	}
	for _, s := range rawStrings(&d.Payload) {
		raw, err := base64.StdEncoding.DecodeString(*s)
		if err != nil {
			return a05.Row{}, err
		}
		*s = string(raw)
	}
	p := d.Payload
	r := a05.Row{Payload: p, Interval: mpt.Interval{From: p.ValidFrom, To: p.ValidTo, Ver: p.Version, Regions: d.Regions, Owner: d.Owner}, State: d.State}
	if !validCoordinates(r, v) {
		return a05.Row{}, errors.New("invalid document fields")
	}
	canonical, err := encodeRecord(cid, r)
	if err != nil || !bytes.Equal(data, canonical) {
		return a05.Row{}, errors.New("noncanonical DMT document")
	}
	return r, nil
}

func loadChecked(id string, get func(string) ([]byte, error)) ([]byte, error) {
	data, err := get(id)
	if err != nil {
		return nil, fmt.Errorf("DMT object %s: %w", id, err)
	}
	if objectID(data) != id {
		return nil, errors.New("DMT object digest mismatch")
	}
	return data, nil
}

func build(series a05.Series) (string, map[string][]byte, error) {
	objects := map[string][]byte{}
	put := func(data []byte) string { id := objectID(data); objects[id] = data; return id }
	keys := slices.Sorted(maps.Keys(series))
	directories := make(map[string]string, len(keys))
	for _, key := range keys {
		rows := series[key]
		if len(key) != cidLen || len(rows) == 0 || uint64(len(rows)) > math.MaxUint32 {
			return "", nil, errors.New("invalid CID or series length")
		}
		entries := make([]edge, 0, len(rows))
		prev := ""
		for i, r := range rows {
			v := uint32(i) + 1
			if !validCoordinates(r, v) || r.Payload.PrevHash != prev {
				return "", nil, fmt.Errorf("invalid projected version %d", v)
			}
			digest, err := mpt.VersionHashFieldsV1(r.Payload)
			if err != nil {
				return "", nil, err
			}
			prev = digest
			data, err := encodeRecord([]byte(key), r)
			if err != nil {
				return "", nil, err
			}
			entries = append(entries, edge{v, put(data)})
		}
		directories[key] = put(encodeEdges(directoryKind, []byte(key), entries))
	}

	// Group sorted CIDs by the next document-ID segment. Unmodified subtrees
	// and earlier unmodified version records retain exactly the same IDs.
	var branch func([]string, int) string
	branch = func(keys []string, depth int) string {
		if depth == cidLen {
			return directories[keys[0]]
		}
		var edges []edge
		for start := 0; start < len(keys); {
			slot := keys[start][depth]
			end := start + 1
			for end < len(keys) && keys[end][depth] == slot {
				end++
			}
			edges = append(edges, edge{uint32(slot), branch(keys[start:end], depth+1)})
			start = end
		}
		return put(encodeEdges(branchKind, []byte{byte(depth)}, edges))
	}
	return branch(keys, 0), objects, nil
}

func restore(root string, get func(string) ([]byte, error)) (a05.Series, error) {
	series := a05.Series{}
	var walk func(string, []byte) error
	walk = func(id string, prefix []byte) error {
		data, err := loadChecked(id, get)
		if err != nil {
			return err
		}
		if len(prefix) == cidLen {
			directory, err := decodeEdges(data, directoryKind, prefix)
			if err != nil {
				return err
			}
			rows, err := readHistory(prefix, directory, func(e edge) ([]byte, error) { return loadChecked(e.id, get) })
			if err != nil {
				return err
			}
			series[string(prefix)] = rows
			return nil
		}
		edges, err := decodeEdges(data, branchKind, []byte{byte(len(prefix))})
		if err != nil {
			return err
		}
		for _, child := range edges {
			if err := walk(child.id, append(prefix, byte(child.slot))); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(root, nil); err != nil {
		return nil, err
	}
	return series, nil
}

func readHistory(cid []byte, directory []edge, fetch func(edge) ([]byte, error)) ([]a05.Row, error) {
	rows := make([]a05.Row, 0, len(directory))
	prev := ""
	for _, e := range directory {
		data, err := fetch(e)
		if err != nil {
			return nil, err
		}
		row, err := decodeRecord(data, cid, e.slot)
		if err != nil {
			return nil, err
		}
		if row.Payload.PrevHash != prev {
			return nil, errors.New("incorrect common predecessor field")
		}
		prev, err = mpt.VersionHashFieldsV1(row.Payload)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}
