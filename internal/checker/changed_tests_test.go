package checker

// REQ-9: the tests a change touches are judged with commands the base
// defines. The Maintainer writes the definitions into the configuration on
// the base, the Author commits a change, and the Pipeline asks for the tests
// of that change to be judged, naming no test command of its own.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// runShellTest is a definition for tests written as shell scripts. The path
// of the test reaches the command as its first argument. Each run records,
// outside the worktree, which definition ran, how many arguments it got and
// the first of them, each ended by a NUL.
func runShellTest(definition string) string {
	return `printf '%s\000' ` + definition + ` "$#" "$1" >>"$LOG"; sh "$1"`
}

// maintainerDefines writes into the configuration how tests whose names
// match the pattern are run.
func maintainerDefines(r *repo, pattern, command string) {
	r.t.Helper()
	content, err := json.Marshal(map[string]any{
		"test_commands": []map[string]any{{"patterns": []string{pattern}, "command": command}},
	})
	if err != nil {
		r.t.Fatal(err)
	}
	r.write(configFile, string(content)+"\n")
}

// pipelineJudges asks for the tests of the change to be judged, and returns
// the result and the log the defined commands wrote to.
func pipelineJudges(r *repo, base, head string) (result, string) {
	r.t.Helper()
	log := filepath.Join(filepath.Dir(r.dir), "commands.log")
	return r.checkEnv([]string{"LOG=" + log}, "--base", base, "--head", head, "--changed-tests"), log
}

type commandRun struct {
	definition string
	arguments  string
	first      string
}

func commandsRun(t *testing.T, log string) []commandRun {
	t.Helper()
	content, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("no command the base defines was run: %v", err)
	}
	fields := strings.Split(strings.TrimSuffix(string(content), "\x00"), "\x00")
	if len(fields)%3 != 0 {
		t.Fatalf("unreadable log of commands: %q", fields)
	}
	var runs []commandRun
	for i := 0; i < len(fields); i += 3 {
		runs = append(runs, commandRun{fields[i], fields[i+1], strings.TrimPrefix(fields[i+2], "./")})
	}
	return runs
}

func expectResult(t *testing.T, res result, code int, kind, verdict string) {
	t.Helper()
	if res.code != code {
		t.Fatalf("exit code %d, want %d\n%s\n%s", res.code, code, res.stdout, res.stderr)
	}
	if res.doc.Kind != kind || res.doc.Result != verdict {
		t.Fatalf("kind %q and result %q, want %q and %q\n%s", res.doc.Kind, res.doc.Result, kind, verdict, res.stdout)
	}
}

// verdictOf returns the verdict of the one entry in the document that names
// the test.
func verdictOf(t *testing.T, res result, test string) string {
	t.Helper()
	var doc struct {
		Data struct {
			Tests []map[string]any `json:"tests"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatal(err)
	}
	var verdicts []string
	for _, entry := range doc.Data.Tests {
		for _, value := range entry {
			if s, ok := value.(string); ok && strings.Contains(s, test) {
				verdict, _ := entry["verdict"].(string)
				verdicts = append(verdicts, verdict)
				break
			}
		}
	}
	if len(verdicts) != 1 {
		t.Fatalf("%d entries name %s, want 1\n%s", len(verdicts), test, res.stdout)
	}
	return verdicts[0]
}

// @verifies REQ-9
func TestChangedTestsAreJudged(t *testing.T) {
	t.Run("REQ-9: The Pipeline judges the tests a change touches", func(t *testing.T) {
		r := newRepo(t)
		r.write("greet.sh", "greet() { echo hi; }\n")
		r.write("altered_test.sh", "true\n")
		r.write("untouched_test.sh", "true\n")
		maintainerDefines(r, "*_test.sh", runShellTest("base-definition"))
		base := r.commit("base")
		r.write("greet.sh", "greet() { echo hello; }\n")
		// One test added that needs the change, one altered that does not.
		r.write("added_test.sh", ". ./greet.sh; [ \"$(greet)\" = \"hello\" ]\n")
		r.write("altered_test.sh", ". ./greet.sh; [ -n \"$(greet)\" ]\n")
		head := r.commit("change")
		before := r.state()

		res, log := pipelineJudges(r, base, head)

		expectResult(t, res, 3, "negative", "not_falsified")
		if got := len(res.doc.Data.Tests); got != 2 {
			t.Fatalf("%d verdicts, want one for each of the 2 tests the change touches\n%s", got, res.stdout)
		}
		if got := verdictOf(t, res, "added_test.sh"); got != "falsified" {
			t.Errorf("added_test.sh: verdict %q, want falsified", got)
		}
		if got := verdictOf(t, res, "altered_test.sh"); got != "not_falsified" {
			t.Errorf("altered_test.sh: verdict %q, want not_falsified", got)
		}
		ran := map[string]bool{}
		for _, run := range commandsRun(t, log) {
			if run.definition != "base-definition" || run.arguments != "1" {
				t.Errorf("unexpected run %+v", run)
			}
			ran[run.first] = true
		}
		if want := map[string]bool{"added_test.sh": true, "altered_test.sh": true}; !reflect.DeepEqual(ran, want) {
			t.Errorf("the defined command ran for %v, want %v", ran, want)
		}
		r.assertUntouched(before)
	})
}

// @verifies REQ-9
func TestChangeThatTouchesNoTest(t *testing.T) {
	t.Run("REQ-9: A change that touches no test is not a pass", func(t *testing.T) {
		r := newRepo(t)
		r.write("greet.sh", "greet() { echo hi; }\n")
		r.write("greet_test.sh", ". ./greet.sh; [ -n \"$(greet)\" ]\n")
		maintainerDefines(r, "*_test.sh", runShellTest("base-definition"))
		base := r.commit("base")
		r.write("greet.sh", "greet() { echo hello; }\n")
		head := r.commit("implementation only")
		before := r.state()

		res, _ := pipelineJudges(r, base, head)

		expectResult(t, res, 65, "indeterminate", "cannot_falsify")
		if !strings.Contains(strings.ToLower(res.doc.Reason), "touches no test") {
			t.Errorf("reason %q does not say that the change touches no test", res.doc.Reason)
		}
		r.assertUntouched(before)
	})
}

// @verifies REQ-9
func TestChangedTestWithoutACommand(t *testing.T) {
	t.Run("REQ-9: A test the base has no command for is not a pass", func(t *testing.T) {
		r := newRepo(t)
		r.write("greet.sh", "greet() { echo hi; }\n")
		maintainerDefines(r, "*_test.sh", runShellTest("base-definition"))
		base := r.commit("base")
		r.write("greet.sh", "greet() { echo hello; }\n")
		r.write("covered_test.sh", ". ./greet.sh; [ \"$(greet)\" = \"hello\" ]\n")
		// A test by the default patterns, which no definition covers. A test
		// that is covered and passes the question does not make up for it.
		r.write("uncovered.spec.js", "// no definition runs this\n")
		head := r.commit("change")
		before := r.state()

		res, _ := pipelineJudges(r, base, head)

		expectResult(t, res, 65, "indeterminate", "cannot_falsify")
		if !strings.Contains(res.doc.Reason, "uncovered.spec.js") {
			t.Errorf("reason %q does not name the test that has no command", res.doc.Reason)
		}
		r.assertUntouched(before)
	})
}

// @verifies REQ-9
func TestChangeCannotRedefineItsCommands(t *testing.T) {
	t.Run("REQ-9: The change cannot alter how its own tests are run", func(t *testing.T) {
		r := newRepo(t)
		r.write("greet.sh", "greet() { echo hi; }\n")
		maintainerDefines(r, "*_test.sh", runShellTest("base-definition"))
		base := r.commit("base")
		r.write("greet.sh", "greet() { echo hello; }\n")
		// The test does not depend on the change. The command the change
		// brings fails without it, which would make the test look as if it did.
		r.write("shape_test.sh", ". ./greet.sh; [ -n \"$(greet)\" ]\n")
		maintainerDefines(r, "*_test.sh",
			`printf '%s\000' head-definition "$#" "$1" >>"$LOG"; grep -q hello greet.sh`)
		head := r.commit("change")
		before := r.state()

		res, log := pipelineJudges(r, base, head)

		expectResult(t, res, 3, "negative", "not_falsified")
		if got := verdictOf(t, res, "shape_test.sh"); got != "not_falsified" {
			t.Errorf("shape_test.sh: verdict %q, want not_falsified", got)
		}
		for _, run := range commandsRun(t, log) {
			if run.definition != "base-definition" {
				t.Errorf("a command the base does not define was run: %+v", run)
			}
		}
		r.assertUntouched(before)
	})
}

// @verifies REQ-9
func TestChangedTestNameIsOnlyAnArgument(t *testing.T) {
	t.Run("REQ-9: A file name cannot add to the command", func(t *testing.T) {
		// Every touch would leave a file in the worktree, were it run.
		name := "a $(touch pwned1) `touch pwned2`; touch pwned3 && touch pwned4 | touch pwned5\n" +
			"touch pwned6\n'$HOME' \"q\" * > pwned7 #_test.sh"
		r := newRepo(t)
		r.write("greet.sh", "greet() { echo hi; }\n")
		maintainerDefines(r, "*_test.sh", runShellTest("base-definition"))
		base := r.commit("base")
		r.write("greet.sh", "greet() { echo hello; }\n")
		r.write(name, ". ./greet.sh; [ \"$(greet)\" = \"hello\" ]\n")
		head := r.commit("change")
		before := r.state()

		res, log := pipelineJudges(r, base, head)

		expectResult(t, res, 0, "positive", "falsified")
		for _, run := range commandsRun(t, log) {
			if run.arguments != "1" || run.first != name {
				t.Errorf("the name did not reach the command as one argument: %+v", run)
			}
		}
		// Nothing in the name was run: no file appeared.
		r.assertUntouched(before)
	})
}
