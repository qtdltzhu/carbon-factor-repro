package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"carbon-chain-lab/pkg/mpt"
	_ "modernc.org/sqlite"
)

type sealAudit struct {
	FinalPosition                                                      int
	FinalRoot, FinalManifest, ReachableSetSHA256                       string
	RetainedPositions, SourcePositions, RetainedObjects, SourceObjects int
	Kinds                                                              map[string]int
}

func seal(input, dir string, last int, root string) sealAudit {
	dst := filepath.Join(dir, "I3-only.sqlite")
	if _, e := os.Stat(dst); !os.IsNotExist(e) {
		panic("preserve existing I3 destination")
	}
	in, e := sql.Open("sqlite", input)
	must(e)
	defer in.Close()
	out, e := sql.Open("sqlite", dst)
	must(e)
	defer out.Close()
	tx, e := out.Begin()
	must(e)
	defer tx.Rollback()
	_, e = tx.Exec("CREATE TABLE objects(kind TEXT NOT NULL,id TEXT NOT NULL,data BLOB NOT NULL,PRIMARY KEY(kind,id)); CREATE TABLE snapshots(position INTEGER PRIMARY KEY,root TEXT NOT NULL,manifest TEXT NOT NULL)")
	must(e)
	a := sealAudit{FinalPosition: last, FinalRoot: root, Kinds: map[string]int{}}
	var rr string
	must(in.QueryRow("SELECT root,manifest FROM snapshots WHERE position=?", last).Scan(&rr, &a.FinalManifest))
	insist(rr == root, "external publication root differs")
	must(in.QueryRow("SELECT count(*) FROM snapshots").Scan(&a.SourcePositions))
	must(in.QueryRow("SELECT count(*) FROM objects").Scan(&a.SourceObjects))
	seen := map[string]bool{}
	var visit func(string, string)
	visit = func(kind, id string) {
		k := kind + "/" + id
		if seen[k] {
			return
		}
		seen[k] = true
		a.Kinds[kind]++
		var data []byte
		must(in.QueryRow("SELECT data FROM objects WHERE kind=? AND id=?", kind, id).Scan(&data))
		if kind == "payload" {
			var p mpt.VersionedValue
			must(gob.NewDecoder(bytes.NewReader(data)).Decode(&p))
			got, e := mpt.VersionHashFieldsV1(p)
			must(e)
			insist(got == id, "payload digest")
			if p.PrevHash != "" {
				visit("payload", p.PrevHash)
			}
		} else {
			h := sha256.New()
			h.Write([]byte(kind))
			h.Write([]byte{0})
			h.Write(data)
			insist(hex.EncodeToString(h.Sum(nil)) == id, "catalog address")
			switch kind {
			case "manifest":
				var m struct{ Main, Intervals, States string }
				must(json.Unmarshal(data, &m))
				visit("main", m.Main)
				visit("intervals", m.Intervals)
				visit("states", m.States)
			case "main", "intervals", "states":
				var refs []struct{ Ref string }
				must(json.Unmarshal(data, &refs))
				for _, r := range refs {
					visit(map[string]string{"main": "payload", "intervals": "interval-list", "states": "state-list"}[kind], r.Ref)
				}
			case "interval-list", "state-list":
			default:
				panic(kind)
			}
		}
		_, e := tx.Exec("INSERT INTO objects(kind,id,data) VALUES(?,?,?)", kind, id, data)
		must(e)
	}
	visit("manifest", a.FinalManifest)
	_, e = tx.Exec("INSERT INTO snapshots(position,root,manifest) VALUES(?,?,?)", last, root, a.FinalManifest)
	must(e)
	must(tx.Commit())
	must(out.QueryRow("SELECT count(*) FROM snapshots").Scan(&a.RetainedPositions))
	must(out.QueryRow("SELECT count(*) FROM objects").Scan(&a.RetainedObjects))
	insist(a.RetainedPositions == 1 && a.RetainedObjects == len(seen), "I3 closure mismatch")
	var ids []string
	for k := range seen {
		ids = append(ids, k)
	}
	sort.Strings(ids)
	a.ReachableSetSHA256 = digest([]byte(strings.Join(ids, "\n") + "\n"))
	jsonFile(filepath.Join(dir, "I3-seal.json"), a)
	return a
}

var _ = fmt.Sprint
