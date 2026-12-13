package a05snapshot

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"carbon-chain-lab/pkg/mpt"
	_ "modernc.org/sqlite"
)

// Snapshot is the local publication position and its fields-v1 commitment.
// Position is publication metadata, outside the authenticated field set.
type Snapshot struct {
	Position int64
	Root     string
}

type Store struct{ db *sql.DB }

// A snapshot manifest identifies the three ordered component directories.
// Their entries name immutable objects. A main entry points directly to a
// fields-v1 payload digest, then PrevHash links backwards to version one.
type manifest struct{ Main, Intervals, States string }
type seriesRef struct {
	CID []byte
	Ref string
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.initialize(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) initialize() error {
	if _, err := s.db.Exec("PRAGMA synchronous=FULL"); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS objects (
		kind TEXT NOT NULL, id TEXT NOT NULL, data BLOB NOT NULL, PRIMARY KEY(kind,id));
		CREATE TABLE IF NOT EXISTS snapshots (
		position INTEGER PRIMARY KEY, root TEXT NOT NULL, manifest TEXT NOT NULL)`); err != nil {
		return err
	}
	var count int64
	if err = tx.QueryRow("SELECT count(*) FROM snapshots").Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		if _, err = writeSnapshot(tx, 0, Series{}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func objectDigest(kind string, data []byte) string {
	h := sha256.New()
	h.Write([]byte(kind))
	h.Write([]byte{0})
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

func putObject(tx *sql.Tx, kind, id string, data []byte) error {
	_, err := tx.Exec("INSERT INTO objects(kind,id,data) VALUES(?,?,?) ON CONFLICT(kind,id) DO NOTHING", kind, id, data)
	return err
}

func putJSON(tx *sql.Tx, kind string, v any) (string, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	id := objectDigest(kind, data)
	return id, putObject(tx, kind, id, data)
}

func loadObject(tx *sql.Tx, kind, id string) ([]byte, error) {
	var data []byte
	err := tx.QueryRow("SELECT data FROM objects WHERE kind=? AND id=?", kind, id).Scan(&data)
	if err != nil {
		return nil, fmt.Errorf("load %s %s: %w", kind, id, err)
	}
	return data, nil
}

func loadJSON(tx *sql.Tx, kind, id string, v any) error {
	data, err := loadObject(tx, kind, id)
	if err != nil {
		return err
	}
	if objectDigest(kind, data) != id {
		return fmt.Errorf("%s digest mismatch", kind)
	}
	return json.Unmarshal(data, v)
}

// Gob is a binary-safe transport for individual payload fields. Object identity
// uses the canonical fields-v1 codec, independently of the transport bytes.
func putPayload(tx *sql.Tx, p mpt.VersionedValue) (string, error) {
	id, err := mpt.VersionHashFieldsV1(p)
	if err != nil {
		return "", err
	}
	var data bytes.Buffer
	if err = gob.NewEncoder(&data).Encode(p); err != nil {
		return "", err
	}
	return id, putObject(tx, "payload", id, data.Bytes())
}

func loadPayload(tx *sql.Tx, id string) (mpt.VersionedValue, error) {
	var p mpt.VersionedValue
	data, err := loadObject(tx, "payload", id)
	if err != nil {
		return p, err
	}
	if err = gob.NewDecoder(bytes.NewReader(data)).Decode(&p); err != nil {
		return p, err
	}
	hash, err := mpt.VersionHashFieldsV1(p)
	if err != nil {
		return p, err
	}
	if hash != id {
		return p, errors.New("payload digest mismatch")
	}
	return p, nil
}

func writeSnapshot(tx *sql.Tx, position int64, series Series) (Snapshot, error) {
	tree, err := buildTree(series)
	if err != nil {
		return Snapshot{}, err
	}
	var main, intervals, states []seriesRef
	for _, cid := range slices.Sorted(maps.Keys(series)) {
		rows := series[cid]
		var head string
		ivs := make([]mpt.Interval, len(rows))
		sts := make([]mpt.State, len(rows))
		for i, row := range rows {
			if row.Payload.PrevHash != head {
				return Snapshot{}, fmt.Errorf("stale predecessor for CID %x version %d", cid, i+1)
			}
			head, err = putPayload(tx, row.Payload)
			if err != nil {
				return Snapshot{}, err
			}
			ivs[i], sts[i] = row.Interval, row.State
		}
		ivRef, err := putJSON(tx, "interval-list", ivs)
		if err != nil {
			return Snapshot{}, err
		}
		stateRef, err := putJSON(tx, "state-list", sts)
		if err != nil {
			return Snapshot{}, err
		}
		main = append(main, seriesRef{[]byte(cid), head})
		intervals = append(intervals, seriesRef{[]byte(cid), ivRef})
		states = append(states, seriesRef{[]byte(cid), stateRef})
	}
	var m manifest
	if m.Main, err = putJSON(tx, "main", main); err != nil {
		return Snapshot{}, err
	}
	if m.Intervals, err = putJSON(tx, "intervals", intervals); err != nil {
		return Snapshot{}, err
	}
	if m.States, err = putJSON(tx, "states", states); err != nil {
		return Snapshot{}, err
	}
	ref, err := putJSON(tx, "manifest", m)
	if err != nil {
		return Snapshot{}, err
	}
	h := Snapshot{position, tree.RootVC()}
	if _, err = tx.Exec("INSERT INTO snapshots(position,root,manifest) VALUES(?,?,?)", position, h.Root, ref); err != nil {
		return Snapshot{}, err
	}
	// Validate what was actually written, including reused objects, before
	// making the position visible. Failure rolls back the whole transaction.
	stored, _, err := readSnapshot(tx, position)
	if err == nil && h != stored {
		err = errors.New("snapshot publication mismatch")
	}
	return h, err
}

func loadSnapshotRows(tx *sql.Tx, position int64) (Snapshot, Series, error) {
	h := Snapshot{Position: position}
	var ref string
	if err := tx.QueryRow("SELECT root,manifest FROM snapshots WHERE position=?", position).Scan(&h.Root, &ref); err != nil {
		return Snapshot{}, nil, err
	}
	var m manifest
	if err := loadJSON(tx, "manifest", ref, &m); err != nil {
		return Snapshot{}, nil, err
	}
	var main, intervals, states []seriesRef
	if err := loadJSON(tx, "main", m.Main, &main); err != nil {
		return Snapshot{}, nil, err
	}
	if err := loadJSON(tx, "intervals", m.Intervals, &intervals); err != nil {
		return Snapshot{}, nil, err
	}
	if err := loadJSON(tx, "states", m.States, &states); err != nil {
		return Snapshot{}, nil, err
	}
	if len(main) != len(intervals) || len(main) != len(states) {
		return Snapshot{}, nil, errors.New("component directory sizes disagree")
	}
	series := make(Series, len(main))
	for i, key := range main {
		if (i > 0 && bytes.Compare(main[i-1].CID, key.CID) >= 0) || !bytes.Equal(key.CID, intervals[i].CID) || !bytes.Equal(key.CID, states[i].CID) {
			return Snapshot{}, nil, errors.New("component directory keys disagree or out of order")
		}
		var ivs []mpt.Interval
		var sts []mpt.State
		if err := loadJSON(tx, "interval-list", intervals[i].Ref, &ivs); err != nil {
			return Snapshot{}, nil, err
		}
		if err := loadJSON(tx, "state-list", states[i].Ref, &sts); err != nil {
			return Snapshot{}, nil, err
		}
		if len(ivs) == 0 || len(ivs) != len(sts) {
			return Snapshot{}, nil, errors.New("component version counts disagree")
		}
		rows := make([]Row, len(ivs))
		digest := key.Ref
		for j := len(rows) - 1; j >= 0; j-- {
			p, err := loadPayload(tx, digest)
			if err != nil {
				return Snapshot{}, nil, err
			}
			if uint64(p.Version) != uint64(j)+1 || ivs[j].Ver != p.Version || ivs[j].From != p.ValidFrom || ivs[j].To != p.ValidTo {
				return Snapshot{}, nil, errors.New("payload and interval disagree on version or endpoints")
			}
			rows[j] = Row{Payload: p, Interval: ivs[j], State: sts[j]}
			digest = p.PrevHash
		}
		if digest != "" {
			return Snapshot{}, nil, errors.New("nonempty first predecessor")
		}
		series[string(key.CID)] = rows
	}
	return h, series, nil
}
func readSnapshot(tx *sql.Tx, position int64) (Snapshot, Series, error) {
	h, series, err := loadSnapshotRows(tx, position)
	if err != nil {
		return Snapshot{}, nil, err
	}
	tree, err := buildTree(series)
	if err != nil {
		return Snapshot{}, nil, err
	}
	if tree.RootVC() != h.Root {
		return Snapshot{}, nil, errors.New("reconstructed aggregate root mismatch")
	}
	return h, series, nil
}

// Read reconstructs and validates all reachable objects at exactly position.
func (s *Store) Read(position int64) (Snapshot, Series, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Snapshot{}, nil, err
	}
	defer tx.Rollback()
	return readSnapshot(tx, position)
}

func latest(tx *sql.Tx) (Snapshot, error) {
	var h Snapshot
	err := tx.QueryRow("SELECT position,root FROM snapshots ORDER BY position DESC LIMIT 1").Scan(&h.Position, &h.Root)
	return h, err
}

func (s *Store) Head() (Snapshot, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Snapshot{}, err
	}
	defer tx.Rollback()
	return latest(tx)
}

func (s *Store) Publish(op Operation) (Snapshot, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Snapshot{}, err
	}
	defer tx.Rollback()
	base, err := latest(tx)
	if err != nil {
		return Snapshot{}, err
	}
	if base.Position != op.Base || base.Root != op.ExpectedRoot || base.Position == math.MaxInt64 || op.Position != base.Position+1 {
		return Snapshot{}, errors.New("stale base or nonconsecutive position")
	}
	_, series, err := readSnapshot(tx, base.Position)
	if err != nil {
		return Snapshot{}, err
	}
	next, err := applyOperation(series, op)
	if err != nil {
		return Snapshot{}, err
	}
	h, err := writeSnapshot(tx, op.Position, next)
	if err != nil {
		return Snapshot{}, err
	}
	if err = tx.Commit(); err != nil {
		return Snapshot{}, err
	}
	return h, nil
}
