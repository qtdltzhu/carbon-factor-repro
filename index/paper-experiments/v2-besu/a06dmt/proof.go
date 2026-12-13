package a06dmt

import (
	"bytes"
	"errors"

	a05 "carbon-chain-lab/paper-experiments/v2-besu/a05snapshot"
)

// Proof includes the radix nodes on the requested CID path, its terminal
// numbered directory, and the requested record(s). Neither the server's
// claimed position nor a separately supplied version count is trusted.
type Proof struct {
	Path    [][]byte
	Records [][]byte
}

// walkPath checks every hash and slot against the external root and CID.
func walkPath(root string, cid []byte, fetch func(depth int, id string) ([]byte, error)) ([]edge, error) {
	if len(cid) != cidLen {
		return nil, errors.New("CID must be 32 bytes")
	}
	id := root
	for depth := 0; depth <= cidLen; depth++ {
		data, err := fetch(depth, id)
		if err != nil {
			return nil, err
		}
		if objectID(data) != id {
			return nil, errors.New("wrong path digest")
		}
		if depth == cidLen {
			return decodeEdges(data, directoryKind, cid)
		}
		children, err := decodeEdges(data, branchKind, []byte{byte(depth)})
		if err != nil {
			return nil, err
		}
		id = ""
		for _, child := range children {
			if child.slot == uint32(cid[depth]) {
				id = child.id
				break
			}
		}
		if id == "" {
			return nil, errors.New("CID absent from snapshot")
		}
	}
	return nil, errors.New("missing terminal directory")
}

func prove(root string, get func(string) ([]byte, error), cid []byte, version uint32) (*Proof, error) {
	p := &Proof{}
	directory, err := walkPath(root, cid, func(_ int, id string) ([]byte, error) {
		b, err := get(id)
		if err != nil {
			return nil, err
		}
		b = bytes.Clone(b)
		p.Path = append(p.Path, b)
		return b, nil
	})
	if err != nil {
		return nil, err
	}
	if uint64(version) > uint64(len(directory)) {
		return nil, errors.New("version absent from directory")
	}
	if version != 0 {
		directory = directory[version-1 : version]
	}
	for _, entry := range directory {
		b, err := loadChecked(entry.id, get)
		if err != nil {
			return nil, err
		}
		p.Records = append(p.Records, bytes.Clone(b))
	}
	return p, nil
}

func (p *Proof) directory(root string, cid []byte) ([]edge, error) {
	if p == nil || len(p.Path) != cidLen+1 {
		return nil, errors.New("wrong path length")
	}
	return walkPath(root, cid, func(depth int, _ string) ([]byte, error) { return p.Path[depth], nil })
}

// VerifyVersion authenticates the entire declared Q1 field set and derives the
// Q3 interval coordinates from the authenticated record, including an open end.
func VerifyVersion(root string, cid []byte, version uint32, p *Proof) (a05.Row, bool) {
	if p == nil || len(p.Records) != 1 || version == 0 {
		return a05.Row{}, false
	}
	dir, err := p.directory(root, cid)
	if err != nil || uint64(version) > uint64(len(dir)) {
		return a05.Row{}, false
	}
	if objectID(p.Records[0]) != dir[version-1].id {
		return a05.Row{}, false
	}
	row, err := decodeRecord(p.Records[0], cid, version)
	return row, err == nil
}

// VerifyHistory checks the complete directory committed by the root, every
// numbered row and the derived predecessor field across all proposal states.
func VerifyHistory(root string, cid []byte, p *Proof) ([]a05.Row, bool) {
	dir, err := p.directory(root, cid)
	if err != nil || len(dir) != len(p.Records) {
		return nil, false
	}
	rows, err := readHistory(cid, dir, func(e edge) ([]byte, error) {
		b := p.Records[e.slot-1]
		if objectID(b) != e.id {
			return nil, errors.New("wrong version digest")
		}
		return b, nil
	})
	return rows, err == nil
}
