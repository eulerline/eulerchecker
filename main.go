// Command eulerchecker checks whether a test depends on the change it claims
// to prove. What a caller can rely on is stated in docs/contract.md.
package main

import (
	"fmt"
	"io"
	"os"
)

// version is the tool's version, as printed by --version and in every
// document.
var version = "0.1.0"

// Exit codes. They follow the shared conventions; see docs/contract.md.
const (
	exitPositive      = 0
	exitNegative      = 3
	exitUsage         = 64
	exitIndeterminate = 65
	exitInternal      = 70
	exitTemporary     = 75
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	opts, mode, err := parseArgs(args)
	if err != nil {
		fmt.Fprintf(stderr, "eulerchecker: %v\n%s", err, usageText)
		return exitUsage
	}
	switch mode {
	case modeHelp:
		if _, err := io.WriteString(stdout, helpText); err != nil {
			return exitInternal
		}
		return exitPositive
	case modeVersion:
		if _, err := fmt.Fprintln(stdout, version); err != nil {
			return exitInternal
		}
		return exitPositive
	}
	c := &checker{opts: opts, stderr: stderr}
	return c.run(stdout)
}
