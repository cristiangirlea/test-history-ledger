// Command test-history-ledger builds a deterministic test history report from
// explicitly supplied JUnit XML files. It never touches the network.
package main

import (
	"os"

	"github.com/cristiangirlea/test-history-ledger/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
