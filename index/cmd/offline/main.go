package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"

	cost "carbon-chain-lab/paper-experiments/v2-besu/a06cost"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	dir, side := os.Args[1], os.Args[2]
	enc := json.NewEncoder(os.Stdout)
	if side == "vc" || side == "dmt" {
		length, err := strconv.Atoi(os.Args[3])
		check(err)
		var factors []cost.Factor
		check(json.NewDecoder(os.Stdin).Decode(&factors))
		result, err := cost.RunPaperSide(dir, side, length, os.Args[4], factors)
		check(err)
		result.DBFile = filepath.Base(result.DBFile)
		check(enc.Encode(result))
		return
	}
	var queries []cost.Query
	check(json.NewDecoder(os.Stdin).Decode(&queries))
	rows, err := cost.Rerun(filepath.Join(dir, "proof.sqlite"), side, queries)
	check(err)
	check(enc.Encode(rows))
}
