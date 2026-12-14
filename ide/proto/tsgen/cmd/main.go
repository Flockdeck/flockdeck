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
	audit := flag.String("audit", "ts/audit.ts", "file to write the audit actions to")
	flag.Parse()
	b, err := tsgen.Generate()
	if err == nil {
		err = os.WriteFile(*out, b, 0o644)
	}
	if err == nil {
		err = os.WriteFile(*audit, tsgen.GenerateAudit(), 0o644)
	}
	if err != nil {
		log.Fatal(err)
	}
}
