// Command updatestub stands in for the release the install scripts install,
// in the tests of their own step of moving it on to something newer: see
// buildUpdateStub in install_test.go.
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "update" {
		mode := os.Getenv("FAKE_UPDATE_MODE")
		if marker := os.Getenv("FAKE_UPDATE_MARKER"); marker != "" {
			os.WriteFile(marker, []byte(mode), 0o644)
		}
		if mode == "fail" {
			fmt.Fprintln(os.Stderr, "flockdeck update: simulated failure")
			os.Exit(1)
		}
		fmt.Println("flockdeck: updated to vFAKE. It will be in use from the next start.")
		return
	}
	fmt.Println("flockdeck update stub")
}
