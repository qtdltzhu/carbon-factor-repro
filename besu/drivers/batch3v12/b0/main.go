package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	mode := flag.String("mode", "seed", "seed or live")
	flag.Parse()
	initInfo()
	if strings.HasPrefix(*mode, "bound:") {
		boundnet(strings.TrimPrefix(*mode, "bound:"))
		return
	}
	if strings.HasPrefix(*mode, "front:") {
		x := strings.TrimPrefix(*mode, "front:")
		os.Setenv("B0_KEY_SUFFIX", "-"+x)
		readKeys(true)
		runFront(x)
		return
	}
	readKeys(*mode == "seed")
	switch *mode {
	case "seed":
		l := local()
		l.def()
		l.bulk()
		l.export("prestate")
	case "forecast":
		forecast()
	case "live":
		live()
	default:
		fmt.Println("unknown mode")
	}
}
