package main

import (
	"encoding/json"
	"flag"

	"os"
)

func decode(b []byte, v any) { must(json.Unmarshal(b, v)) }
func enjson(v any) string    { b, e := json.Marshal(v); must(e); return string(b) }
func main() {

	base := flag.String("out", "", "new stage output directory")
	length := flag.Int("L", 0, "target proposals")
	mix := flag.String("mix", "", "P1, P2 or P3")
	flag.Parse()
	insist(*base != "", "use explicit --out")
	_, e := os.Stat(*base)
	must(e)

	insist(*mix == "P1" || *mix == "P2" || *mix == "P3", "unknown mix")
	insist(*length >= 4 && *length <= 200, "invalid length")
	runCell(*base, *length, *mix)
}
