// Command cmd writes the generated TypeScript: run `go generate ./ide/proto`.
package main

import (
	"flag"
	"log"
	"os"

	"github.com/jmwri/flockdeck/ide/proto/tsgen"
)

func main() {
	out := flag.String("out", "ts/proto.ts", "file to write")
	flag.Parse()
	b, err := tsgen.Generate()
	if err == nil {
		err = os.WriteFile(*out, b, 0o644)
	}
	if err != nil {
		log.Fatal(err)
	}
}
