package a06cost

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// ObjectTotals counts committed content-addressed rows and their data BLOB bytes.
// SQLite pages, keys, catalogs and journals are outside this logical endpoint.
type ObjectTotals struct {
	Objects      int64 `json:"objects"`
	PayloadBytes int64 `json:"payload_bytes"`
}

func (a ObjectTotals) Delta(b ObjectTotals) (ObjectTotals, error) {
	if a.Objects < b.Objects || a.PayloadBytes < b.PayloadBytes {
		return ObjectTotals{}, fmt.Errorf("immutable object totals decreased")
	}
	return ObjectTotals{Objects: a.Objects - b.Objects, PayloadBytes: a.PayloadBytes - b.PayloadBytes}, nil
}

// StorageObserver follows one append-only A05 or DMT object table. Both use
// automatically assigned rowids and INSERT ... ON CONFLICT DO NOTHING. Each
// capture reads only new committed rows; the writer is idle during capture.
type StorageObserver struct {
	db        *sql.DB
	query     string
	lastRowID int64
	totals    ObjectTotals
}

func readOnlyDB(path string) (*sql.DB, error) {
	full, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	name := filepath.ToSlash(full)
	if !strings.HasPrefix(name, "/") {
		name = "/" + name
	}
	uri := url.URL{Scheme: "file", Path: name, RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func InitStorageObserver(dbPath, adapter string) (*StorageObserver, error) {
	var table string
	switch adapter {
	case "vc":
		table = "objects"
	case "dmt":
		table = "dmt_objects"
	default:
		return nil, fmt.Errorf("unknown storage adapter %q", adapter)
	}
	db, err := readOnlyDB(dbPath)
	if err != nil {
		return nil, err
	}
	// Check identity before any observation or timed publication.
	var name string
	if err := db.QueryRow("SELECT name FROM sqlite_schema WHERE type='table' AND name=?", table).Scan(&name); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s object table: %w", adapter, err)
	}
	return &StorageObserver{db: db, query: "SELECT coalesce(max(rowid),?), count(*), coalesce(sum(length(data)),0) FROM " + table + " WHERE rowid>?"}, nil
}

func (s *StorageObserver) Close() error { return s.db.Close() }

func (s *StorageObserver) Capture() (ObjectTotals, error) {
	var next int64
	var delta ObjectTotals
	if err := s.db.QueryRow(s.query, s.lastRowID, s.lastRowID).Scan(&next, &delta.Objects, &delta.PayloadBytes); err != nil {
		return ObjectTotals{}, err
	}
	s.lastRowID = next
	s.totals.Objects += delta.Objects
	s.totals.PayloadBytes += delta.PayloadBytes
	return s.totals, nil
}

// CompactSize covers the complete retained SQLite main file after VACUUM INTO.
type CompactSize struct {
	Bytes    int64 `json:"bytes"`
	PageSize int64 `json:"page_size"`
}

// CompactSnapshot copies all retained publications, indexes and objects to a
// fresh database with 4096-byte pages. Run this outside the Publish timer.
func CompactSnapshot(sourcePath, destinationPath string) (CompactSize, error) {
	db, err := readOnlyDB(sourcePath)
	if err != nil {
		return CompactSize{}, err
	}
	defer db.Close()
	if _, err := db.Exec("PRAGMA page_size=4096"); err != nil {
		return CompactSize{}, err
	}
	f, err := os.OpenFile(destinationPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return CompactSize{}, err
	}
	completed := false
	defer func() {
		if !completed {
			os.Remove(destinationPath)
		}
	}()
	if err := f.Close(); err != nil {
		return CompactSize{}, err
	}
	if _, err := db.Exec("VACUUM main INTO ?", destinationPath); err != nil {
		return CompactSize{}, err
	}

	copyDB, err := readOnlyDB(destinationPath)
	if err != nil {
		return CompactSize{}, err
	}
	defer copyDB.Close()
	var pages, pageSize int64
	if err := copyDB.QueryRow("PRAGMA page_size").Scan(&pageSize); err != nil {
		return CompactSize{}, err
	}
	if err := copyDB.QueryRow("PRAGMA page_count").Scan(&pages); err != nil {
		return CompactSize{}, err
	}
	stat, err := os.Stat(destinationPath)
	if err != nil {
		return CompactSize{}, err
	}
	if pageSize != 4096 || stat.Size() != pages*pageSize {
		return CompactSize{}, fmt.Errorf("unexpected compact SQLite layout: %d bytes, %d pages of %d", stat.Size(), pages, pageSize)
	}
	completed = true
	return CompactSize{Bytes: stat.Size(), PageSize: pageSize}, nil
}
