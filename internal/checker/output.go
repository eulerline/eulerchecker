package checker

import (
	"bytes"
	"encoding/json"
	"fmt"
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
	Tests          []testResult `json:"tests"`
}

// buildResult is the build command and how it ended. The exit status is
// null when the command was ended by a signal.
type buildResult struct {
	Command    string `json:"command"`
	ExitStatus *int   `json:"exit_status"`
}

type testResult struct {
	Command           string `json:"command"`
	Verdict           string `json:"verdict"`
	ReasonCode        string `json:"reason_code"`
	ExitAtHead        *int   `json:"exit_at_head"`
	ExitWithoutChange *int   `json:"exit_without_change"`
	ExitAtHeadAgain   *int   `json:"exit_at_head_again"`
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
// returns the exit code that goes with it.
func (d *document) summarise() int {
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
	same := true
	for i := range d.Data.Tests {
		t := &d.Data.Tests[i]
		if t.Verdict != d.Result {
			continue
		}
		if first == nil {
			first = t
		} else if t.sentence() != first.sentence() {
			same = false
		}
	}
	total := len(d.Data.Tests)
	switch {
	case total == 1 || d.Result == exempt || (count[d.Result] == total && same && d.Result != falsified):
		d.Reason = first.sentence()
	case d.Result == falsified:
		d.Reason = "Every test fails without the change."
	default:
		s := first.sentence()
		d.Reason = fmt.Sprintf("%d of %d test commands ended as %s; the first of them: %s",
			count[d.Result], total, d.Result, strings.ToLower(s[:1])+s[1:])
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
