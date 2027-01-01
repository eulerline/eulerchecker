package checker

// The edges of --changed-tests, as docs/contract.md states them: what reaches
// a command, which runs are shared, what is listed when a run stops early, and
// what is refused as a usage error.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// logRun is the start of a defined command that records its definition, how
// many arguments it got and the first one, as commandsRun reads them.
func logRun(definition string) string {
	return `printf '%s\000' ` + definition + ` "$#" "$1" >>"$LOG"; `
}

type testDefinition struct {
	Patterns []string `json:"patterns"`
	Command  string   `json:"command"`
	Argument string   `json:"argument,omitempty"`
}

// maintainerDefinesAll writes the definitions, in this order, and any exempt
// patterns into the configuration.
func maintainerDefinesAll(r *repo, exemptPatterns []string, definitions ...testDefinition) {
	r.t.Helper()
	file := map[string]any{"test_commands": definitions}
	if exemptPatterns != nil {
		file["exempt_patterns"] = exemptPatterns
	}
	content, err := json.Marshal(file)
	if err != nil {
		r.t.Fatal(err)
	}
	r.write(configFile, string(content)+"\n")
}

// rawRuns lists the recorded runs, sorted, with the argument exactly as the
// command got it: "definition count argument".
func rawRuns(t *testing.T, log string) []string {
	t.Helper()
	content, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("no command the base defines was run: %v", err)
	}
	fields := strings.Split(strings.TrimSuffix(string(content), "\x00"), "\x00")
	var runs []string
	for i := 0; i+2 < len(fields); i += 3 {
		runs = append(runs, fields[i]+" "+fields[i+1]+" "+fields[i+2])
	}
	sort.Strings(runs)
	return runs
}

// listed writes each entry of the document as "path argument verdict:reason
// statuses", with "-" for no argument.
func listed(res result) []string {
	var entries []string
	for _, e := range res.doc.Data.Tests {
		argument := e.Argument
		if argument == "" {
			argument = "-"
		}
		entries = append(entries, fmt.Sprintf("%s %s %s:%s %s", e.Path, argument, e.Verdict, e.ReasonCode, statuses(e)))
	}
	return entries
}

func expectListed(t *testing.T, res result, want ...string) {
	t.Helper()
	if got := listed(res); !reflect.DeepEqual(got, want) {
		t.Errorf("listed\n%s\nwant\n%s\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"), res.stderr)
	}
}

// expectReason checks the document's one-line reason.
func expectReason(t *testing.T, res result, want string) {
	t.Helper()
	if res.doc.Reason != want {
		t.Errorf("reason %q, want %q", res.doc.Reason, want)
	}
}

// expectNoTests checks a document that lists no test.
func expectNoTests(t *testing.T, res result, code int, kind, verdict, reasonCode string) {
	t.Helper()
	expectResult(t, res, code, kind, verdict)
	if res.doc.Data.ReasonCode != reasonCode {
		t.Errorf("data.reason_code %q, want %q\n%s", res.doc.Data.ReasonCode, reasonCode, res.stdout)
	}
	if !strings.Contains(res.stdout, `"tests": []`) {
		t.Errorf("tests must be an empty list:\n%s", res.stdout)
	}
}

// changeWith commits the base with these definitions, then a change that makes
// greet say "hello" and writes the given files.
func changeWith(t *testing.T, definitions []testDefinition, files map[string]string) (r *repo, base, head string) {
	t.Helper()
	r = newRepo(t)
	r.write("greet.sh", "greet() { echo hi; }\n")
	maintainerDefinesAll(r, nil, definitions...)
	base = r.commit("base")
	r.write("greet.sh", "greet() { echo hello; }\n")
	for path, content := range files {
		r.write(path, content)
	}
	head = r.commit("change")
	return r, base, head
}

const (
	needsChange = ". ./greet.sh; [ \"$(greet)\" = \"hello\" ]\n"
	anyGreeting = ". ./greet.sh; [ -n \"$(greet)\" ]\n"
)

var shellTests = []testDefinition{{Patterns: []string{"*_test.sh"}, Command: logRun("sh") + `sh "$1"`}}

// @verifies REQ-9
func TestChangedTestNamedLikeAnOption(t *testing.T) {
	// Without "./" in front, sh would read the name as its own options.
	r, base, head := changeWith(t, shellTests, map[string]string{"-n_test.sh": needsChange})
	before := r.state()

	res, log := pipelineJudges(r, base, head)

	expectResult(t, res, 0, "positive", "falsified")
	expectListed(t, res, "-n_test.sh ./-n_test.sh falsified:failed_without_change 0 1 0")
	want := []string{"sh 1 ./-n_test.sh", "sh 1 ./-n_test.sh", "sh 1 ./-n_test.sh"}
	if got := rawRuns(t, log); !reflect.DeepEqual(got, want) {
		t.Errorf("runs %q, want %q", got, want)
	}
	r.assertUntouched(before)
}

// @verifies REQ-9
func TestChangedTestArgumentDirectory(t *testing.T) {
	command := logRun("dir") + `for f in "$1"/*_test.sh; do sh "$f" || exit 1; done`
	r, base, head := changeWith(t,
		[]testDefinition{{Patterns: []string{"*_test.sh"}, Command: command, Argument: "directory"}},
		map[string]string{
			"-dash/a_test.sh":   needsChange,
			"deep/er/b_test.sh": anyGreeting,
			"root_test.sh":      needsChange,
		})
	before := r.state()

	res, log := pipelineJudges(r, base, head)

	expectResult(t, res, 3, "negative", "not_falsified")
	expectListed(t, res,
		"-dash/a_test.sh ./-dash falsified:failed_without_change 0 1 0",
		"deep/er/b_test.sh ./deep/er not_falsified:passed_without_change 0 0 null",
		"root_test.sh . falsified:failed_without_change 0 1 0")
	want := []string{
		"dir 1 .", "dir 1 .", "dir 1 .",
		"dir 1 ./-dash", "dir 1 ./-dash", "dir 1 ./-dash",
		"dir 1 ./deep/er", "dir 1 ./deep/er",
	}
	if got := rawRuns(t, log); !reflect.DeepEqual(got, want) {
		t.Errorf("runs %q, want %q", got, want)
	}
	r.assertUntouched(before)
}

// @verifies REQ-9
func TestChangedTestsWithEqualCommandAndArgumentShareOneRun(t *testing.T) {
	loop := `for f in "$1"/*_test.sh; do sh "$f" || exit 1; done`
	r, base, head := changeWith(t,
		[]testDefinition{
			{Patterns: []string{"*_test.sh"}, Command: logRun("shell") + loop, Argument: "directory"},
			// The same directory, but another command: a run of its own.
			{Patterns: []string{"*.spec.sh"}, Command: logRun("spec") + `true`, Argument: "directory"},
		},
		map[string]string{
			"pkg/a_test.sh": needsChange,
			"pkg/b_test.sh": anyGreeting,
			"pkg/c.spec.sh": "true\n",
		})
	before := r.state()

	res, log := pipelineJudges(r, base, head)

	expectResult(t, res, 3, "negative", "not_falsified")
	expectListed(t, res,
		"pkg/a_test.sh ./pkg falsified:failed_without_change 0 1 0",
		"pkg/b_test.sh ./pkg falsified:failed_without_change 0 1 0",
		"pkg/c.spec.sh ./pkg not_falsified:passed_without_change 0 0 null")
	want := []string{
		"shell 1 ./pkg", "shell 1 ./pkg", "shell 1 ./pkg", // head, swapped, head again
		"spec 1 ./pkg", "spec 1 ./pkg",
	}
	if got := rawRuns(t, log); !reflect.DeepEqual(got, want) {
		t.Errorf("runs %q, want %q", got, want)
	}
	r.assertUntouched(before)
}

// @verifies REQ-9
func TestChangedTestsWithArgumentNone(t *testing.T) {
	r, base, head := changeWith(t,
		[]testDefinition{{Patterns: []string{"*_test.sh"}, Command: logRun("all") + `sh a_test.sh`, Argument: "none"}},
		map[string]string{"a_test.sh": needsChange, "sub/b_test.sh": anyGreeting})
	before := r.state()

	res, log := pipelineJudges(r, base, head)

	expectResult(t, res, 0, "positive", "falsified")
	expectListed(t, res,
		"a_test.sh - falsified:failed_without_change 0 1 0",
		"sub/b_test.sh - falsified:failed_without_change 0 1 0")
	if strings.Contains(res.stdout, `"argument"`) {
		t.Errorf("a command that got no argument must not list one:\n%s", res.stdout)
	}
	want := []string{"all 0 ", "all 0 ", "all 0 "}
	if got := rawRuns(t, log); !reflect.DeepEqual(got, want) {
		t.Errorf("runs %q, want %q", got, want)
	}
	r.assertUntouched(before)
}

// Commands the caller gives are not shared: each is run, even when two are
// equal.
//
// @verifies REQ-8
func TestEqualTestCommandsOfTheCallerEachRun(t *testing.T) {
	r, base, head := greetRepo(t)
	log := filepath.Join(filepath.Dir(r.dir), "commands.log")
	command := logRun("caller") + "sh greet_test.sh"
	res := r.checkEnv([]string{"LOG=" + log}, "--base", base, "--head", head,
		"--test-command", command, "--test-command", command)
	res.expect(t, 0, "falsified:failed_without_change", "falsified:failed_without_change")
	if got := len(rawRuns(t, log)); got != 6 {
		t.Errorf("%d runs, want 3 for each of the 2 commands", got)
	}
}

// @verifies REQ-9
func TestFirstDefinitionThatMatchesIsUsed(t *testing.T) {
	define := func(name string, patterns ...string) testDefinition {
		return testDefinition{Patterns: patterns, Command: logRun(name) + `sh "$1"`}
	}
	r, base, head := changeWith(t,
		[]testDefinition{
			define("narrow-first", "special_test.sh"),
			// A definition may match a file that is not a test; that does not
			// make it one.
			define("broad", "*.sh"),
			define("too-late", "special_test.sh", "late_test.sh"),
		},
		map[string]string{"special_test.sh": needsChange, "late_test.sh": needsChange})

	res, log := pipelineJudges(r, base, head)

	expectResult(t, res, 0, "positive", "falsified")
	if got := len(res.doc.Data.Tests); got != 2 {
		t.Errorf("%d entries, want the 2 tests only\n%s", got, res.stdout)
	}
	ran := map[string]string{}
	for _, run := range commandsRun(t, log) {
		ran[run.first] += run.definition + " "
	}
	want := map[string]string{
		"special_test.sh": "narrow-first narrow-first narrow-first ",
		"late_test.sh":    "broad broad broad ",
	}
	if !reflect.DeepEqual(ran, want) {
		t.Errorf("ran %v, want %v", ran, want)
	}
}

// @verifies REQ-9
func TestChangeThatOnlyDeletesTests(t *testing.T) {
	r := newRepo(t)
	r.write("greet.sh", "greet() { echo hi; }\n")
	r.write("old_test.sh", "true\n")
	r.write("other_test.sh", "true\n")
	maintainerDefinesAll(r, nil, shellTests...)
	base := r.commit("base")
	r.git("rm", "-q", "old_test.sh")
	onlyTests := r.commit("delete a test")

	res, _ := pipelineJudges(r, base, onlyTests)
	expectNoTests(t, res, 65, "indeterminate", "cannot_falsify", "no_test_in_change")
	if !strings.Contains(res.doc.Reason, "touches no test") {
		t.Errorf("reason %q", res.doc.Reason)
	}

	r.write("greet.sh", "greet() { echo hello; }\n")
	r.git("rm", "-q", "other_test.sh")
	withCode := r.commit("and change the code")
	before := r.state()
	res, _ = pipelineJudges(r, base, withCode)
	expectNoTests(t, res, 65, "indeterminate", "cannot_falsify", "no_test_in_change")
	r.assertUntouched(before)
}

// @verifies REQ-9
func TestRenamedTestCountsUnderItsNewPath(t *testing.T) {
	r := newRepo(t)
	r.write("greet.sh", "greet() { echo hi; }\n")
	r.write("old_test.sh", anyGreeting)
	maintainerDefinesAll(r, nil, shellTests...)
	base := r.commit("base")
	r.write("greet.sh", "greet() { echo hello; }\n")
	r.git("mv", "old_test.sh", "new_test.sh")
	head := r.commit("rename")
	before := r.state()

	res, _ := pipelineJudges(r, base, head)

	expectResult(t, res, 3, "negative", "not_falsified")
	expectListed(t, res, "new_test.sh ./new_test.sh not_falsified:passed_without_change 0 0 null")
	r.assertUntouched(before)
}

// @verifies REQ-9
func TestSeveralTestsWithoutACommandAreAllNamed(t *testing.T) {
	r, base, head := changeWith(t, shellTests, map[string]string{
		"a.spec.js":       "//\n",
		"b_test.sh":       needsChange,
		"tests/helper.js": "//\n",
	})
	before := r.state()

	res, _ := pipelineJudges(r, base, head)

	expectResult(t, res, 65, "indeterminate", "cannot_falsify")
	expectListed(t, res,
		"a.spec.js - cannot_falsify:no_command_for_test null null null",
		"b_test.sh ./b_test.sh falsified:failed_without_change 0 1 0",
		"tests/helper.js - cannot_falsify:no_command_for_test null null null")
	want := `The base defines no command for 2 tests the change touches: "a.spec.js", "tests/helper.js".`
	if res.doc.Reason != want {
		t.Errorf("reason %q, want %q", res.doc.Reason, want)
	}
	if !strings.Contains(res.stdout, `"command": null`) {
		t.Errorf("a test without a command must list a null command:\n%s", res.stdout)
	}
	r.assertUntouched(before)
}

// @verifies REQ-9
func TestTestWithoutACommandBesideOneThatFailsAtHead(t *testing.T) {
	r, base, head := changeWith(t, shellTests, map[string]string{
		"a_test.sh": "false\n",
		"b.spec.js": "//\n",
	})
	before := r.state()

	res, _ := pipelineJudges(r, base, head)

	expectResult(t, res, 65, "indeterminate", "cannot_falsify")
	expectListed(t, res,
		"a_test.sh ./a_test.sh cannot_falsify:fails_at_head 1 null null",
		"b.spec.js - cannot_falsify:no_command_for_test null null null")
	want := `The base defines no command for a test the change touches: "b.spec.js".`
	if res.doc.Reason != want {
		t.Errorf("reason %q, want %q", res.doc.Reason, want)
	}
	r.assertUntouched(before)
}

// @verifies REQ-9
func TestTestWithoutACommandKeepsItsReasonWhenTheRunStops(t *testing.T) {
	r := newRepo(t)
	r.write("greet.sh", "greet() { echo hi; }\n")
	maintainerDefinesAll(r, nil, shellTests...)
	base := r.commit("base")
	r.write("a_test.sh", "true\n")
	r.write("b.spec.js", "//\n")
	testsOnly := r.commit("tests only")

	res, _ := pipelineJudges(r, base, testsOnly)
	expectResult(t, res, 65, "indeterminate", "cannot_falsify")
	expectListed(t, res,
		"a_test.sh ./a_test.sh cannot_falsify:no_implementation_in_change null null null",
		"b.spec.js - cannot_falsify:no_command_for_test null null null")
	expectReason(t, res, "The change has no implementation files, so there is nothing to put back; "+
		`the base defines no command for a test the change touches: "b.spec.js".`)

	r.write("tests/helper.js", "//\n")
	twoWithout := r.commit("another test without a command")
	r.write("greet.sh", "greet() { echo edited; }\n") // not committed
	res, _ = pipelineJudges(r, base, twoWithout)
	expectResult(t, res, 65, "indeterminate", "cannot_falsify")
	expectListed(t, res,
		"a_test.sh ./a_test.sh cannot_falsify:worktree_dirty null null null",
		"b.spec.js - cannot_falsify:no_command_for_test null null null",
		"tests/helper.js - cannot_falsify:no_command_for_test null null null")
	expectReason(t, res, "A tracked file differs from the head before the run; "+
		`the base defines no command for 2 tests the change touches: "b.spec.js", "tests/helper.js".`)
}

// @verifies REQ-3
func TestRestoreFailedReplacesNoCommandForTest(t *testing.T) {
	// Without the change lib.sh is gone, and the command puts a directory that
	// is not empty in its place, so the file cannot be put back.
	command := `[ -e lib.sh ] || { mkdir -p lib.sh/x; exit 1; }`
	r, base, head := changeWith(t,
		[]testDefinition{{Patterns: []string{"*_test.sh"}, Command: command}},
		map[string]string{"lib.sh": "true\n", "a_test.sh": "true\n", "b.spec.js": "//\n"})

	res, _ := pipelineJudges(r, base, head)

	expectResult(t, res, 65, "indeterminate", "cannot_falsify")
	expectListed(t, res,
		"a_test.sh ./a_test.sh cannot_falsify:restore_failed 0 1 null",
		"b.spec.js - cannot_falsify:restore_failed null null null")
	expectReason(t, res, "A file could not be put back; "+
		`the base defines no command for a test the change touches: "b.spec.js".`)
	if !strings.Contains(res.stderr, "lib.sh") {
		t.Errorf("the file is not named on standard error:\n%s", res.stderr)
	}
}

// @verifies REQ-7
func TestExemptionsWithTheTestsOfTheChange(t *testing.T) {
	r := newRepo(t)
	r.write("greet.sh", "greet() { echo hi; }\n")
	maintainerDefinesAll(r, []string{"docs/"}, shellTests...)
	base := r.commit("base")
	r.write("docs/a_test.sh", "false\n")
	r.write("docs/b.spec.js", "//\n")
	exemptPaths := r.commit("exempt paths with tests")
	log := filepath.Join(filepath.Dir(r.dir), "commands.log")
	judge := func(base, head string, more ...string) result {
		return r.checkEnv([]string{"LOG=" + log},
			append([]string{"--base", base, "--head", head, "--changed-tests"}, more...)...)
	}

	// Every test is listed as exempt, the one without a command too.
	res := judge(base, exemptPaths)
	expectResult(t, res, 0, "positive", "exempt")
	expectListed(t, res,
		"docs/a_test.sh ./docs/a_test.sh exempt:only_exempt_paths null null null",
		"docs/b.spec.js - exempt:only_exempt_paths null null null")
	expectReason(t, res, "Every file in the change matches an exempt pattern, so the question does not apply.")

	res = judge(base, exemptPaths, "--exempt", "tests-only")
	expectResult(t, res, 0, "positive", "exempt")
	expectListed(t, res,
		"docs/a_test.sh ./docs/a_test.sh exempt:tests_only null null null",
		"docs/b.spec.js - exempt:tests_only null null null")

	// A change that touches no test: exempt comes before no_test_in_change.
	r.write("docs/guide.md", "guide\n")
	noTest := r.commit("documentation only")
	res = judge(exemptPaths, noTest)
	expectNoTests(t, res, 0, "positive", "exempt", "only_exempt_paths")

	r.write("greet.sh", "greet() { echo hello; }\n")
	code := r.commit("code without a test")
	res = judge(noTest, code, "--exempt", "no-behaviour-change")
	expectNoTests(t, res, 0, "positive", "exempt", "no_behaviour_change")

	if _, err := os.Stat(log); err == nil {
		t.Error("a command was run for an exempt change")
	}
}

// @verifies REQ-3
func TestNoTestIsListedWhenTheRunStopsBeforeFindingThem(t *testing.T) {
	r, base, head := changeWith(t, shellTests, map[string]string{"a_test.sh": needsChange})
	before := r.state()

	res, _ := pipelineJudges(r, "no-such-commit", head)
	expectNoTests(t, res, 65, "indeterminate", "cannot_falsify", "base_unresolved")

	res, _ = pipelineJudges(r, base, base)
	expectNoTests(t, res, 65, "indeterminate", "cannot_falsify", "head_mismatch")
	r.assertUntouched(before)
}

// @verifies REQ-9
func TestBuildCommandWithTheTestsOfTheChange(t *testing.T) {
	r, base, head := changeWith(t,
		[]testDefinition{{Patterns: []string{"*_test.sh"}, Command: logRun("all") + `sh a_test.sh`, Argument: "none"}},
		map[string]string{"a_test.sh": needsChange, "b_test.sh": anyGreeting, "c.spec.js": "//\n"})
	before := r.state()
	log := filepath.Join(filepath.Dir(r.dir), "commands.log")
	judge := func(build string) result {
		os.Remove(log)
		return r.checkEnv([]string{"LOG=" + log}, "--base", base, "--head", head,
			"--changed-tests", "--build-command", build)
	}

	res := judge("true")
	expectResult(t, res, 65, "indeterminate", "cannot_falsify")
	expectListed(t, res,
		"a_test.sh - falsified:failed_without_change 0 1 0",
		"b_test.sh - falsified:failed_without_change 0 1 0",
		"c.spec.js - cannot_falsify:no_command_for_test null null null")
	expectReason(t, res, `The base defines no command for a test the change touches: "c.spec.js".`)
	if b := res.doc.Data.Build; b == nil || b.ExitStatus == nil || *b.ExitStatus != 0 {
		t.Errorf("the build that succeeded is not listed:\n%s", res.stdout)
	}

	res = judge("grep -q hello greet.sh")
	expectResult(t, res, 65, "indeterminate", "cannot_falsify")
	expectListed(t, res,
		"a_test.sh - cannot_falsify:build_failed 0 null null",
		"b_test.sh - cannot_falsify:build_failed 0 null null",
		"c.spec.js - cannot_falsify:no_command_for_test null null null")
	expectReason(t, res, "The code does not build or load without the change, so a failing test would prove nothing; "+
		`the base defines no command for a test the change touches: "c.spec.js".`)
	if got := len(rawRuns(t, log)); got != 1 {
		t.Errorf("%d runs, want only the one at head", got)
	}

	res = judge("exit 127")
	expectResult(t, res, 65, "indeterminate", "cannot_falsify")
	expectListed(t, res,
		"a_test.sh - cannot_falsify:command_not_runnable 0 null null",
		"b_test.sh - cannot_falsify:command_not_runnable 0 null null",
		"c.spec.js - cannot_falsify:no_command_for_test null null null")
	expectReason(t, res, "A command could not be run: its runner is missing or may not be executed; "+
		`the base defines no command for a test the change touches: "c.spec.js".`)
	r.assertUntouched(before)
}

// @verifies REQ-8
func TestChangedTestsUsageErrors(t *testing.T) {
	r, base, head := greetRepo(t)
	before := r.state()
	cases := []struct {
		args    []string
		message string
	}{
		{[]string{"--changed-tests", "--test-command", "true"}, "exclude each other"},
		{[]string{"--test-command=true", "--changed-tests"}, "exclude each other"},
		{[]string{"--changed-tests=true"}, "takes no value"},
		{[]string{"--changed-tests="}, "takes no value"},
		{[]string{"--changed-tests", "true"}, `unexpected argument "true"`},
		{[]string{"--changed-tests", "--changed-tests"}, "more than once"},
		{nil, "or --changed-tests, is required"},
	}
	for _, c := range cases {
		res := r.check(append([]string{"--base", base, "--head", head}, c.args...)...)
		if res.code != 64 || !strings.Contains(res.stderr, c.message) {
			t.Errorf("%v: exit %d, want 64 saying %q\n%s", c.args, res.code, c.message, res.stderr)
		}
	}
	r.assertUntouched(before)
}

// @verifies REQ-6
func TestMalformedTestCommandsAreUsageErrors(t *testing.T) {
	const good = `{"patterns": ["*_test.sh"], "command": "true"}`
	cases := []struct {
		entry   string
		message string
	}{
		{`{"command": "true"}`, "at least one pattern"},
		{`{"patterns": [], "command": "true"}`, "at least one pattern"},
		{`{"patterns": ["# a comment", ""], "command": "true"}`, "at least one pattern"},
		{`{"patterns": ["a[b"], "command": "true"}`, "malformed pattern"},
		{`{"patterns": "x", "command": "true"}`, "patterns"},
		{`{"patterns": ["x"]}`, "a command is required"},
		{`{"patterns": ["x"], "command": " "}`, "a command is required"},
		{`{"patterns": ["x"], "command": ["true"]}`, "command"},
		{`{"patterns": ["x"], "command": "true", "argument": "path"}`, "file, directory or none"},
		{`{"patterns": ["x"], "command": "true", "argument": ""}`, "file, directory or none"},
		{`{"patterns": ["x"], "command": "true", "argument": 1}`, "argument"},
		{`{"patterns": ["x"], "command": "true", "args": "file"}`, "unknown field"},
		{`"true"`, "test_commands"},
	}
	for _, c := range cases {
		r := newRepo(t)
		r.write("greet.sh", "greet() { echo hi; }\n")
		// The second entry is the wrong one.
		r.write(configFile, `{"test_commands": [`+good+`, `+c.entry+`]}`)
		base := r.commit("base")
		r.write("greet.sh", "greet() { echo hello; }\n")
		head := r.commit("change")
		// The configuration is refused however the tests are asked for.
		for _, ask := range [][]string{{"--changed-tests"}, {"--test-command", "true"}} {
			res := r.check(append([]string{"--base", base, "--head", head}, ask...)...)
			if res.code != 64 || !strings.Contains(res.stderr, c.message) {
				t.Errorf("%s %v: exit %d, want 64 saying %q\n%s", c.entry, ask, res.code, c.message, res.stderr)
			}
		}
	}
}
