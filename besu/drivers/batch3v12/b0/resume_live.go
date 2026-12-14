package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func (n *netRun) resumePublished(dir string) {
	f, e := os.Open(filepath.Join(dir, "events.jsonl"))
	must(e)
	r := bufio.NewScanner(f)
	r.Buffer(make([]byte, 65536), 20<<20)
	var last uint64
	for r.Scan() {
		var x struct {
			Sender, Receiver string
			Calldata         string
			Okay             bool
			Receipt          struct{ BlockNumber, Status hexutil.Uint64 }
		}
		must(json.Unmarshal(r.Bytes(), &x))
		n.np++
		if x.Okay {
			n.good++
		} else {
			n.unexpected++
		}
		if x.Receipt.Status == 0 {
			n.negative++
		}
		if uint64(x.Receipt.BlockNumber) > last {
			last = uint64(x.Receipt.BlockNumber)
		}
		n.logged[common.HexToAddress(x.Sender).Hex()+common.HexToAddress(x.Receiver).Hex()+x.Calldata] = true
	}
	must(r.Err())
	must(f.Close())
	chk(n.unexpected == 0, "earlier postconditions require review")
	var h hexutil.Uint64
	must(json.Unmarshal(n.read("eth_blockNumber"), &h))
	var pending []map[string]any
	for bn := last; bn <= uint64(h); bn++ {
		var b struct {
			Transactions []struct {
				Hash     common.Hash
				From, To common.Address
				Input    string
			}
		}
		must(json.Unmarshal(n.read("eth_getBlockByNumber", hexutil.EncodeUint64(bn), true), &b))
		for _, tx := range b.Transactions {
			if tx.From != addrs["enterprise"] {
				continue
			}
			key := tx.From.Hex() + tx.To.Hex() + tx.Input
			if n.logged[key] {
				continue
			}
			n.knownTx[key] = tx.Hash
			pending = append(pending, map[string]any{"block": bn, "hash": tx.Hash, "input_sha256": hash([]byte(tx.Input))})
		}
	}
	write(filepath.Join(dir, fmt.Sprintf("resume-%d-%d.json", last, h)), map[string]any{"reason": "The node accepts at most five pending nonces per account in this run. Previous client tried a sixth before the new block; eth_sendRawTransaction rejected admission, not a failed on-chain receipt. Five already mined rows were recovered from the canonical chain by exact sender, destination and calldata. Remaining groups contain at most five same-account submissions before observing their receipts. Prior E10 transactions are not replayed.", "last_persisted_block": last, "last_checked_block": h, "recovered": pending, "already_persisted": n.np})
}

var _ = bytes.Equal
var _ = strings.Index
var _ = url.PathEscape
