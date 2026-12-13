package a06dmt

import (
	"database/sql"
	"errors"
	"fmt"
	"math"

	"carbon-chain-lab/paper-experiments/v2-besu/a05snapshot"
	_ "modernc.org/sqlite"
)

// The schema tag identifies a standalone A06 DMT database, including the
// encoding and tree format. Never initialize tables in another index's file.
const applicationID = 0x41303644 // A06D

type Store struct{ db *sql.DB }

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
	var id int64
	if err := tx.QueryRow("PRAGMA application_id").Scan(&id); err != nil {
		return err
	}
	if id == applicationID {
		// Opening a damaged store must not replace its history with genesis.
		_, err = latest(tx)
		return err
	}
	if id != 0 {
		return errors.New("SQLite application ID belongs to another format")
	}
	var entries, userVersion int64
	if err := tx.QueryRow("SELECT count(*) FROM sqlite_schema").Scan(&entries); err != nil {
		return err
	}
	if err := tx.QueryRow("PRAGMA user_version").Scan(&userVersion); err != nil {
		return err
	}
	if entries != 0 || userVersion != 0 {
		return errors.New("refusing to initialize DMT in an existing SQLite schema")
	}
	if _, err = tx.Exec(fmt.Sprintf("PRAGMA application_id=%d", applicationID)); err != nil {
		return err
	}
	if _, err = tx.Exec(`CREATE TABLE dmt_objects (
        id TEXT PRIMARY KEY NOT NULL, data BLOB NOT NULL);
        CREATE TABLE dmt_snapshots (
        position INTEGER PRIMARY KEY, root TEXT NOT NULL)`); err != nil {
		return err
	}
	if _, err = persist(tx, 0, a05snapshot.Series{}); err != nil {
		return err
	}
	return tx.Commit()
}

func latest(tx *sql.Tx) (a05snapshot.Snapshot, error) {
	var snap a05snapshot.Snapshot
	err := tx.QueryRow("SELECT position,root FROM dmt_snapshots ORDER BY position DESC LIMIT 1").Scan(&snap.Position, &snap.Root)
	return snap, err
}

// Head returns the published position and commitment. Read traverses its graph.
func (s *Store) Head() (a05snapshot.Snapshot, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return a05snapshot.Snapshot{}, err
	}
	defer tx.Rollback()
	return latest(tx)
}

func atPosition(tx *sql.Tx, position int64) (a05snapshot.Snapshot, error) {
	snap := a05snapshot.Snapshot{Position: position}
	err := tx.QueryRow("SELECT root FROM dmt_snapshots WHERE position=?", position).Scan(&snap.Root)
	return snap, err
}

func readObject(tx *sql.Tx) func(string) ([]byte, error) {
	return func(id string) ([]byte, error) {
		var data []byte
		if err := tx.QueryRow("SELECT data FROM dmt_objects WHERE id=?", id).Scan(&data); err != nil {
			return nil, fmt.Errorf("read DMT object %s: %w", id, err)
		}
		return data, nil
	}
}

func (s *Store) Read(position int64) (a05snapshot.Snapshot, a05snapshot.Series, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return a05snapshot.Snapshot{}, nil, err
	}
	defer tx.Rollback()
	snap, err := atPosition(tx, position)
	if err != nil {
		return a05snapshot.Snapshot{}, nil, err
	}
	rows, err := restore(snap.Root, readObject(tx))
	if err != nil {
		return a05snapshot.Snapshot{}, nil, err
	}
	return snap, rows, nil
}

// persist adds immutable objects and validates them through the publication
// record, all in the caller's transaction. Reused objects are traversed too.
func persist(tx *sql.Tx, position int64, rows a05snapshot.Series) (a05snapshot.Snapshot, error) {
	root, objects, err := build(rows)
	if err != nil {
		return a05snapshot.Snapshot{}, err
	}
	for id, data := range objects {
		if _, err = tx.Exec("INSERT INTO dmt_objects(id,data) VALUES(?,?) ON CONFLICT(id) DO NOTHING", id, data); err != nil {
			return a05snapshot.Snapshot{}, err
		}
	}
	if _, err = tx.Exec("INSERT INTO dmt_snapshots(position,root) VALUES(?,?)", position, root); err != nil {
		return a05snapshot.Snapshot{}, err
	}
	snap, err := atPosition(tx, position)
	if err != nil {
		return a05snapshot.Snapshot{}, err
	}
	if snap.Root != root {
		return a05snapshot.Snapshot{}, errors.New("stored DMT publication root differs from candidate")
	}
	if _, err := restore(snap.Root, readObject(tx)); err != nil {
		return a05snapshot.Snapshot{}, err
	}
	return snap, nil
}

// Publish resolves the complete successful operation against this store's own
// base, then publishes exactly one position. SQLite isolates competing writers.
func (s *Store) Publish(op a05snapshot.Operation) (a05snapshot.Snapshot, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return a05snapshot.Snapshot{}, err
	}
	defer tx.Rollback()
	base, err := latest(tx)
	if err != nil {
		return a05snapshot.Snapshot{}, err
	}
	if base.Position != op.Base || base.Root != op.ExpectedRoot || base.Position == math.MaxInt64 || op.Position != base.Position+1 {
		return a05snapshot.Snapshot{}, errors.New("stale DMT base or nonconsecutive position")
	}
	rows, err := restore(base.Root, readObject(tx))
	if err != nil {
		return a05snapshot.Snapshot{}, err
	}
	next, err := a05snapshot.ApplyProjection(rows, op)
	if err != nil {
		return a05snapshot.Snapshot{}, err
	}
	snap, err := persist(tx, op.Position, next)
	if err != nil {
		return a05snapshot.Snapshot{}, err
	}
	if err := tx.Commit(); err != nil {
		return a05snapshot.Snapshot{}, err
	}
	return snap, nil
}

func (s *Store) ProveVersion(position int64, cid []byte, version uint32) (*Proof, error) {
	if version == 0 {
		return nil, errors.New("version must be positive")
	}
	return s.proofAt(position, cid, version)
}

func (s *Store) ProveHistory(position int64, cid []byte) (*Proof, error) {
	return s.proofAt(position, cid, 0)
}

func (s *Store) proofAt(position int64, cid []byte, version uint32) (*Proof, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	snap, err := atPosition(tx, position)
	if err != nil {
		return nil, err
	}
	return prove(snap.Root, readObject(tx), cid, version)
}
