package checker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type mode int

const (
	modeRun mode = iota
	modeHelp
	modeVersion
)

type options struct {
	base     string
	head     string
	worktree string
	tests    []string
	build    string
	exempt   string
	metadata json.RawMessage
}

const usageText = `usage: eulerchecker --base <commit> --head <commit> --test-command <command>
                    [--test-command <command>]... [--build-command <command>]
                    [--exempt <reason>] [--worktree <dir>] [--metadata <json>]
       eulerchecker --help
       eulerchecker --version
`

const helpText = `Checks whether a test depends on the change it claims to prove.

` + usageText + `
  --base <commit>           The commit the change starts from. An ancestor of
                            the head.
  --head <commit>           The commit that holds the change. The worktree must
                            have exactly this commit checked out.
  --test-command <command>  A test to judge, run by sh -c in the worktree.
                            Repeat it to judge several; each gets a verdict.
  --build-command <command> A command that fails when the code cannot be built
                            or loaded, without running tests. Run once with
                            the implementation swapped; if it fails, no test
                            is judged.
  --exempt <reason>         Declares that the question does not apply to this
                            change: no-behaviour-change or tests-only. Pass
                            it only for a mark the author of the change
                            cannot set.
  --worktree <dir>          The checkout to work in. Defaults to the current
                            directory.
  --metadata <json>         A JSON object, returned unchanged in the output.

The implementation files of the change are put back to their base state, the
tests stay as they are at head, each test command is run, and everything is
put back.

.eulerline/eulerchecker.json, read from the base commit, may set
test_patterns (what counts as a test; replaces the defaults) and
exempt_patterns (a change whose files all match is exempt). Both use the
syntax of .gitignore.

Exit codes:
   0  every test fails without the change (falsified), or the change is
      exempt
   3  at least one test passes without the change (not falsified)
  64  usage error
  65  the question could not be answered (cannot falsify)
  75  another run holds this worktree; try again later

A run that ends with 0, 3 or 65 prints one JSON document on standard output.
Text for people goes to standard error. See docs/contract.md.
`

// parseArgs reads the command line. Flags are long, take their value as the
// next argument or after "=", and never depend on their order.
func parseArgs(args []string) (options, mode, error) {
	var o options
	if len(args) == 1 && args[0] == "--help" {
		return o, modeHelp, nil
	}
	if len(args) == 1 && args[0] == "--version" {
		return o, modeVersion, nil
	}
	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") || arg == "--" {
			return o, modeRun, fmt.Errorf("unexpected argument %q", arg)
		}
		name, value, hasValue := strings.Cut(arg, "=")
		switch name {
		case "--help", "--version":
			return o, modeRun, fmt.Errorf("%s is accepted only on its own", name)
		case "--base", "--head", "--worktree", "--metadata", "--test-command", "--build-command", "--exempt":
		default:
			return o, modeRun, fmt.Errorf("unknown flag %s", name)
		}
		if !hasValue {
			if i+1 >= len(args) {
				return o, modeRun, fmt.Errorf("%s needs a value", name)
			}
			i++
			value = args[i]
		}
		if value == "" {
			return o, modeRun, fmt.Errorf("%s needs a value that is not empty", name)
		}
		if name == "--test-command" {
			if strings.TrimSpace(value) == "" {
				return o, modeRun, errors.New("--test-command needs a command")
			}
			o.tests = append(o.tests, value)
			continue
		}
		if seen[name] {
			return o, modeRun, fmt.Errorf("%s is given more than once", name)
		}
		seen[name] = true
		switch name {
		case "--base":
			o.base = value
		case "--head":
			o.head = value
		case "--worktree":
			o.worktree = value
		case "--build-command":
			if strings.TrimSpace(value) == "" {
				return o, modeRun, errors.New("--build-command needs a command")
			}
			o.build = value
		case "--exempt":
			if value != "no-behaviour-change" && value != "tests-only" {
				return o, modeRun, fmt.Errorf("--exempt %s: the reason must be no-behaviour-change or tests-only", value)
			}
			o.exempt = value
		case "--metadata":
			raw := bytes.TrimSpace([]byte(value))
			if !json.Valid(raw) || len(raw) == 0 || raw[0] != '{' {
				return o, modeRun, errors.New("--metadata must be a JSON object")
			}
			o.metadata = json.RawMessage(raw)
		}
	}
	switch {
	case o.base == "":
		return o, modeRun, errors.New("--base is required")
	case o.head == "":
		return o, modeRun, errors.New("--head is required")
	case len(o.tests) == 0:
		return o, modeRun, errors.New("at least one --test-command is required")
	}
	if o.worktree == "" {
		o.worktree = "."
	}
	if o.metadata == nil {
		o.metadata = json.RawMessage("{}")
	}
	return o, modeRun, nil
}
