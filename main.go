// Command eulerchecker checks whether a test depends on the change it claims
// to prove. What a caller can rely on is stated in docs/contract.md.
package main

import (
	"os"

	"github.com/eulerline/eulerchecker/internal/checker"
)

func main() {
	os.Exit(checker.Run(os.Args[1:], os.Stdout, os.Stderr))
}
