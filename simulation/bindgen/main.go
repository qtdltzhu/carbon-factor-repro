package main

import (
	"encoding/json"
	"github.com/ethereum/go-ethereum/accounts/abi/abigen"
	"os"
	"strings"
)

func main() {
	var contracts map[string]struct {
		ABI json.RawMessage
		Bin string
	}
	if err := json.NewDecoder(os.Stdin).Decode(&contracts); err != nil {
		panic(err)
	}
	for name, c := range contracts {
		pkg := strings.ToLower(name)
		code, err := abigen.Bind([]string{name}, []string{string(c.ABI)}, []string{c.Bin}, nil, pkg, nil, nil)
		if err != nil {
			panic(err)
		}
		dir := "contracts/generated/" + pkg
		if err = os.MkdirAll(dir, 0755); err != nil {
			panic(err)
		}
		if err = os.WriteFile(dir+"/binding.go", []byte(code), 0600); err != nil {
			panic(err)
		}
	}
}
