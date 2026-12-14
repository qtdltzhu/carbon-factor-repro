package a05snapshot

import (
	"context"
	"fmt"
	"strings"
)

// Configure/read the native writer before the first measurement.
// Both the store and this check share the store's single actual database connection.
func (s *Store) WriterSettings() (map[string]any, error) {
	ctx := context.Background()
	con, e := s.db.Conn(ctx)
	if e != nil {
		return nil, e
	}
	defer con.Close()
	vals := map[string]any{}
	var sync, pg int
	var j, ver string
	if e = con.QueryRowContext(ctx, "PRAGMA journal_mode=DELETE").Scan(&j); e != nil {
		return nil, e
	}
	if _, e = con.ExecContext(ctx, "PRAGMA synchronous=FULL"); e != nil {
		return nil, e
	}
	if _, e = con.ExecContext(ctx, "PRAGMA page_size=4096"); e != nil {
		return nil, e
	}
	if e = con.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&j); e != nil {
		return nil, e
	}
	if e = con.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&sync); e != nil {
		return nil, e
	}
	if e = con.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pg); e != nil {
		return nil, e
	}
	if e = con.QueryRowContext(ctx, "select sqlite_version()").Scan(&ver); e != nil {
		return nil, e
	}
	stats := s.db.Stats()
	if strings.ToLower(j) != "delete" || sync != 2 || pg != 4096 || stats.MaxOpenConnections != 1 || stats.OpenConnections != 1 {
		return nil, fmt.Errorf("unexpected writer pragmas journal=%s sync=%d pages=%d maxconn=%d", j, sync, pg, stats.MaxOpenConnections)
	}
	vals["journal_mode"] = j
	vals["synchronous"] = sync
	vals["synchronous_label"] = "FULL"
	vals["page_size"] = pg
	vals["writer_max_open_connections"] = stats.MaxOpenConnections
	vals["writer_open_connections"] = stats.OpenConnections
	vals["sqlite_version"] = ver
	vals["source"] = "the current connection of the native writer store (before timed operations)"
	return vals, nil
}
