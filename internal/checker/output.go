package checker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const schemaID = "eulerline/eulerchecker/verdict/v1"

// Verdicts.
const (
	falsified     = "falsified"
	notFalsified  = "not_falsified"
	cannotFalsify = "cannot_falsify"
	exempt        = "exempt"
)

// document is what a run that reaches an answer prints. It is described by
// docs/verdict.v1.schema.json.
type document struct {
	Schema   string          `json:"schema"`
	Tool     string          `json:"tool"`
	Version  string          `json:"version"`
	Kind     string          `json:"kind"`
	Result   string          `json:"result"`
	Reason   string          `json:"reason"`
	Data     documentData    `json:"data"`
	Metadata json.RawMessage `json:"metadata"`
}

type documentData struct {
	Base           *string      `json:"base"`
	Head           *string      `json:"head"`
	Implementation []implFile   `json:"implementation"`
	Build          *buildResult `json:"build"`
	// ReasonCode is only there when Tests is empty.
	ReasonCode string       `json:"reason_code,omitempty"`
	Tests      []testResult `json:"tests"`
}

// buildResult is the build command and how it ended. The exit status is
// null when the command was ended by a signal.
type buildResult struct {
	Command    string `json:"command"`
	ExitStatus *int   `json:"exit_status"`
}

// testResult is one test and its verdict. Path is only there for a test file
// of the change, and Argument only when the base defines a command that takes
// one for it, whether or not that command was run. Command is null when the
// base defines none for the file.
type testResult struct {
	Path              string  `json:"path,omitempty"`
	Command           *string `json:"command"`
	Argument          string  `json:"argument,omitempty"`
	Verdict           string  `json:"verdict"`
	ReasonCode        string  `json:"reason_code"`
	ExitAtHead        *int    `json:"exit_at_head"`
	ExitWithoutChange *int    `json:"exit_without_change"`
	ExitAtHeadAgain   *int    `json:"exit_at_head_again"`
}

// name says which test this is, for people. Anything that comes from a path
// is quoted, so that a name cannot pass for a line of its own.
func (t testResult) name() string {
	switch {
	case t.Command == nil:
		return strconv.Quote(t.Path)
	case t.Argument != "":
		return *t.Command + " with $1=" + strconv.Quote(t.Argument)
	case t.Path != "":
		return *t.Command + " for " + strconv.Quote(t.Path)
	}
	return *t.Command
}

// sentences says each reason code in words a person can read.
var sentences = map[string]string{
	"failed_without_change":       "The test fails without the change.",
	"passed_without_change":       "The test passes without the change, so it does not depend on it.",
	"not_a_worktree":              "The directory is not the top of a git worktree.",
	"base_unresolved":             "The base does not resolve to a commit.",
	"base_not_ancestor":           "The base is not an ancestor of the head, so the difference is not one change.",
	"head_mismatch":               "The head does not resolve, or the worktree has another commit checked out.",
	"worktree_dirty":              "A tracked file differs from the head before the run.",
	"unsupported_path":            "An implementation path is a link or a submodule, or leads outside the worktree.",
	"path_occupied":               "A file the run would bring back already has something untracked at its path.",
	"no_implementation_in_change": "The change has no implementation files, so there is nothing to put back.",
	"no_test_in_change":           "The change touches no test.",
	"no_command_for_test":         "The base defines no command for a test the change touches.",
	"fails_at_head":               "The test fails with the change in place.",
	"build_failed":                "The code does not build or load without the change, so a failing test would prove nothing.",
	"only_exempt_paths":           "Every file in the change matches an exempt pattern, so the question does not apply.",
	"no_behaviour_change":         "The change is declared to alter no behaviour, so the question does not apply.",
	"tests_only":                  "The change is declared to add or alter tests for behaviour that already exists, so the question does not apply.",
	"command_not_runnable":        "A command could not be run: its runner is missing or may not be executed.",
	"killed_by_signal":            "A command was ended by a signal.",
	"not_repeatable":              "The test failed without the change and did not pass again with it.",
	"snapshot_failed":             "A file could not be saved before the swap.",
	"restore_failed":              "A file could not be put back.",
}

// exemptReasons are the reason codes of exempt. Every other code of a run that
// judged no test belongs to cannot_falsify.
var exemptReasons = map[string]bool{
	"only_exempt_paths":   true,
	"no_behaviour_change": true,
	"tests_only":          true,
}

func (t testResult) sentence() string {
	if t.ReasonCode == "command_not_runnable" && t.ExitAtHead != nil {
		switch *t.ExitAtHead {
		case 127:
			return "The test command could not be run: its runner is missing."
		case 126:
			return "The test command could not be run: its runner may not be executed."
		}
	}
	return sentences[t.ReasonCode]
}

// summarise gives the document its one kind, the worst of the verdicts, and
// returns the exit code that goes with it. A document that lists no test is
// never falsified: it is exempt or cannot_falsify, by its own reason code.
// ended is the reason code of a run that ended before its tests were judged,
// and empty for a run that judged them.
func (d *document) summarise(ended string) int {
	if len(d.Data.Tests) == 0 {
		d.Reason = sentences[d.Data.ReasonCode]
		if exemptReasons[d.Data.ReasonCode] {
			d.Kind, d.Result = "positive", exempt
			return exitPositive
		}
		d.Kind, d.Result = "indeterminate", cannotFalsify
		return exitIndeterminate
	}
	count := map[string]int{}
	for _, t := range d.Data.Tests {
		count[t.Verdict]++
	}
	code := exitPositive
	d.Kind, d.Result = "positive", falsified
	switch {
	case count[exempt] > 0:
		d.Result = exempt
	case count[cannotFalsify] > 0:
		d.Kind, d.Result, code = "indeterminate", cannotFalsify, exitIndeterminate
	case count[notFalsified] > 0:
		d.Kind, d.Result, code = "negative", notFalsified, exitNegative
	}
	var first *testResult
	var uncovered []string // tests the base has no command for
	same, noun := true, "test commands"
	for i := range d.Data.Tests {
		t := &d.Data.Tests[i]
		if t.Path != "" {
			noun = "tests"
		}
		if t.Verdict != d.Result {
			continue
		}
		// Not by its reason code, which restore_failed replaces.
		if t.Command == nil && d.Result == cannotFalsify {
			uncovered = append(uncovered, strconv.Quote(t.Path))
		}
		if first == nil {
			first = t
		} else if t.sentence() != first.sentence() {
			same = false
		}
	}
	missing := "" // names every test in uncovered
	switch {
	case len(uncovered) == 1:
		missing = "The base defines no command for a test the change touches: " + uncovered[0] + "."
	case len(uncovered) > 1:
		missing = fmt.Sprintf("The base defines no command for %d tests the change touches: %s.",
			len(uncovered), strings.Join(uncovered, ", "))
	}
	total := len(d.Data.Tests)
	switch {
	case missing != "" && ended != "":
		// The cause comes first: adding the missing command would not have
		// given this run an answer. Both make one sentence.
		d.Reason = strings.TrimSuffix(sentences[ended], ".") + "; " +
			strings.ToLower(missing[:1]) + missing[1:]
	case missing != "":
		d.Reason = missing
	case total == 1 || d.Result == exempt || (count[d.Result] == total && same && d.Result != falsified):
		d.Reason = first.sentence()
	case d.Result == falsified:
		d.Reason = "Every test fails without the change."
	default:
		s := first.sentence()
		d.Reason = fmt.Sprintf("%d of %d %s ended as %s; the first of them: %s",
			count[d.Result], total, noun, d.Result, strings.ToLower(s[:1])+s[1:])
	}
	return code
}

// encode writes the document as indented JSON with a final newline.
func (d *document) encode() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(d)
	return buf.Bytes(), err
}
