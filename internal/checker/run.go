// Package checker is the whole of eulerchecker: it checks whether a test
// depends on the change it claims to prove. What a caller can rely on is
// stated in docs/contract.md.
package checker

import (
	"fmt"
	"io"
)

// version is the tool's version, as printed by --version and in every
// document. scripts/release.sh sets it by name when it builds a version to
// publish; any other build is "dev".
var version = "dev"

// Exit codes. They follow the shared conventions; see docs/contract.md.
const (
	exitPositive      = 0
	exitNegative      = 3
	exitUsage         = 64
	exitIndeterminate = 65
	exitInternal      = 70
	exitTemporary     = 75
)

// Run is the program: it reads the command line, does the work and returns
// the exit code.
func Run(args []string, stdout, stderr io.Writer) int {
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
