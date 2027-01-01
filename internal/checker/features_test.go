package checker

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

const configFile = ".eulerline/eulerchecker.json"

// @verifies REQ-6
func TestTestPatternsFromTheBase(t *testing.T) {
	r := newRepo(t)
	r.write("greet.sh", "greet() { echo hi; }\n")
	r.write(configFile, `{"test_patterns": ["checks/"]}`)
	base := r.commit("base")
	r.write("greet.sh", "greet() { echo hello; }\n")
	r.write("checks/greet.sh", ". ./greet.sh; [ \"$(greet)\" = \"hello\" ]\n")
	// The change tries to turn everything into a test. It is not obeyed.
	r.write(configFile, `{"test_patterns": ["*"]}`)
	head := r.commit("change")
	before := r.state()
	res := r.check("--base", base, "--head", head, "--test-command", "sh checks/greet.sh")
	res.expect(t, 0, "falsified:failed_without_change")
	want := []implFile{{Path: configFile, Swap: "reverted"}, {Path: "greet.sh", Swap: "reverted"}}
	if !reflect.DeepEqual(res.doc.Data.Implementation, want) {
		t.Errorf("implementation %+v, want %+v", res.doc.Data.Implementation, want)
	}
	r.assertUntouched(before)
}

// @verifies REQ-6
func TestConfigurationErrorsAreUsageErrors(t *testing.T) {
	for _, content := range []string{
		`{"test_pattern": ["x"]}`,
		`{"test_patterns": "x"}`,
		`{"test_patterns": ["a[b"]}`,
		`{"exempt_patterns": [1]}`,
		`{`,
		`[]`,
		`{} {}`,
	} {
		r := newRepo(t)
		r.write("greet.sh", "greet() { echo hi; }\n")
		r.write(configFile, content)
		base := r.commit("base")
		r.write("greet.sh", "greet() { echo hello; }\n")
		head := r.commit("change")
		if res := r.check("--base", base, "--head", head, "--test-command", "true"); res.code != 64 || res.stderr == "" {
			t.Errorf("%s: exit %d, want 64 with a message\n%s", content, res.code, res.stderr)
		}
	}
}

// @verifies REQ-7
func TestDeclaredExemptions(t *testing.T) {
	r, base, head := greetRepo(t)
	before := r.state()
	ran := filepath.Join(filepath.Dir(r.dir), "ran")
	for flag, reasonCode := range map[string]string{"no-behaviour-change": "no_behaviour_change", "tests-only": "tests_only"} {
		res := r.check("--base", base, "--head", head, "--exempt", flag,
			"--test-command", "touch "+ran, "--test-command", "sh shape_test.sh", "--build-command", "touch "+ran)
		tests := res.expect(t, 0, "exempt:"+reasonCode, "exempt:"+reasonCode)
		if statuses(tests[0]) != "null null null" || len(res.doc.Data.Implementation) != 0 || res.doc.Data.Build != nil {
			t.Errorf("%s: an exempt change must list nothing swapped and nothing run:\n%s", flag, res.stdout)
		}
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("a command was run for an exempt change")
	}
	// The checks on the inputs come first.
	r.check("--base", "no-such-commit", "--head", head, "--exempt", "tests-only", "--test-command", "true").
		expect(t, 65, "cannot_falsify:base_unresolved")
	for _, value := range []string{"docs", "no_behaviour_change", ""} {
		if res := r.check("--base", base, "--head", head, "--exempt", value, "--test-command", "true"); res.code != 64 {
			t.Errorf("--exempt %q: exit %d, want 64", value, res.code)
		}
	}
	r.assertUntouched(before)
}

// @verifies REQ-7
func TestExemptPaths(t *testing.T) {
	r := newRepo(t)
	r.write("greet.sh", "greet() { echo hi; }\n")
	r.write("docs/guide.md", "guide\n")
	r.write(configFile, `{"exempt_patterns": ["docs/", "*.md"]}`)
	base := r.commit("base")
	r.write("docs/guide.md", "a better guide\n")
	r.write("README.md", "read me\n")
	docs := r.commit("documentation only")
	r.check("--base", base, "--head", docs, "--test-command", "false").
		expect(t, 0, "exempt:only_exempt_paths")

	// One file outside the patterns, and the change is judged as usual.
	r.write("greet.sh", "greet() { echo hello; }\n")
	r.write("greet_test.sh", ". ./greet.sh; [ \"$(greet)\" = \"hello\" ]\n")
	mixed := r.commit("documentation and code")
	r.check("--base", base, "--head", mixed, "--test-command", "sh greet_test.sh").
		expect(t, 0, "falsified:failed_without_change")
	// A change with no files is not exempt.
	r.check("--base", mixed, "--head", mixed, "--test-command", "true").
		expect(t, 65, "cannot_falsify:no_implementation_in_change")
}

// @verifies REQ-3
func TestBuildCommand(t *testing.T) {
	r, base, head := greetRepo(t)
	before := r.state()
	build := func(res result) string {
		if res.doc.Data.Build == nil {
			return "null"
		}
		status := "null"
		if s := res.doc.Data.Build.ExitStatus; s != nil {
			status = strconv.Itoa(*s)
		}
		return res.doc.Data.Build.Command + " -> " + status
	}

	// A build that still works without the change: the tests are judged.
	res := r.check("--base", base, "--head", head, "--build-command", "sh -n greet.sh",
		"--test-command", "sh greet_test.sh", "--test-command", "sh shape_test.sh")
	res.expect(t, 3, "falsified:failed_without_change", "not_falsified:passed_without_change")
	if got := build(res); got != "sh -n greet.sh -> 0" {
		t.Errorf("build %s", got)
	}

	// A build that breaks without the change: no test is run in that state.
	ran := filepath.Join(filepath.Dir(r.dir), "ran")
	swapped := `if grep -q hi greet.sh; then touch "` + ran + `"; fi; sh greet_test.sh`
	res = r.check("--base", base, "--head", head, "--build-command", "grep -q hello greet.sh",
		"--test-command", swapped, "--test-command", "false")
	tests := res.expect(t, 65, "cannot_falsify:build_failed", "cannot_falsify:fails_at_head")
	if got := build(res); got != "grep -q hello greet.sh -> 1" {
		t.Errorf("build %s", got)
	}
	if statuses(tests[0]) != "0 null null" {
		t.Errorf("exit statuses %s, want 0 null null", statuses(tests[0]))
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("a test was run although the build failed")
	}

	// A build command that cannot run, or crashes, is not a failed build.
	r.check("--base", base, "--head", head, "--build-command", "no-such-builder", "--test-command", "sh greet_test.sh").
		expect(t, 65, "cannot_falsify:command_not_runnable")
	res = r.check("--base", base, "--head", head, "--build-command", "kill -KILL $$", "--test-command", "sh greet_test.sh")
	res.expect(t, 65, "cannot_falsify:killed_by_signal")
	if res.doc.Data.Build == nil {
		t.Error("a build command that was run must be listed")
	}

	// No test passes at head, so nothing is swapped and the build never runs.
	res = r.check("--base", base, "--head", head, "--build-command", "true", "--test-command", "false")
	res.expect(t, 65, "cannot_falsify:fails_at_head")
	if got := build(res); got != "null" {
		t.Errorf("build %s, want null", got)
	}
	r.assertUntouched(before)
}

// killedRepo returns a repository in which a run was killed outright while
// its implementation files were swapped: one modified, one new and one
// deleted by the change.
func killedRepo(t *testing.T) (r *repo, base, head string, before map[string]string) {
	t.Helper()
	r = newRepo(t)
	r.write("greet.sh", "greet() { echo hi; }\n")
	r.write("old/legacy.sh", "legacy\n")
	base = r.commit("base")
	r.write("greet.sh", "greet() { echo hello; }\n")
	r.write("lib/new.sh", "new\n")
	r.git("rm", "-q", "old/legacy.sh")
	r.write("greet_test.sh", ". ./greet.sh; [ \"$(greet)\" = \"hello\" ]\n")
	head = r.commit("change")
	os.Chmod(filepath.Join(r.dir, "greet.sh"), 0o600)
	before = r.state()

	mark := filepath.Join(filepath.Dir(r.dir), "mark")
	// While the implementation is swapped, the command records its process
	// id and becomes a long wait, so that the test can end exactly that
	// process afterwards.
	command := `if grep -q hi greet.sh; then echo $$ >"$MARK.tmp"; mv "$MARK.tmp" "$MARK"; exec sleep 60; fi`
	cmd, _ := startAndWait(t, r, mark, "--base", base, "--head", head, "--test-command", command)
	cmd.Process.Kill() // SIGKILL: the tool cannot put anything back
	cmd.Wait()
	if pid, err := os.ReadFile(mark); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(string(pid))); err == nil {
			syscall.Kill(n, syscall.SIGKILL)
		}
	}
	after := r.state()
	if after["greet.sh"] == before["greet.sh"] || after["lib/new.sh"] != "" || after["old/legacy.sh"] == "" {
		t.Fatalf("the killed run did not leave the implementation swapped: %v", after)
	}
	return r, base, head, before
}

// @verifies REQ-4
func TestNextRunRecoversFromAKilledRun(t *testing.T) {
	r, base, head, before := killedRepo(t)
	res := r.check("--base", base, "--head", head, "--test-command", "sh greet_test.sh")
	res.expect(t, 0, "falsified:failed_without_change")
	if !strings.Contains(res.stderr, "killed") {
		t.Errorf("the recovery is not mentioned:\n%s", res.stderr)
	}
	r.assertUntouched(before)
}

// @verifies REQ-4
func TestRecoveryLeavesAChangedFileAlone(t *testing.T) {
	r, base, head, before := killedRepo(t)
	r.write("greet.sh", "my own edit\n")
	r.write("old/legacy.sh", "my own file\n")
	res := r.check("--base", base, "--head", head, "--test-command", "sh greet_test.sh")
	res.expect(t, 65, "cannot_falsify:restore_failed")
	after := r.state()
	for _, path := range []string{"greet.sh", "old/legacy.sh"} {
		if content, _ := os.ReadFile(filepath.Join(r.dir, path)); !strings.HasPrefix(string(content), "my own") {
			t.Errorf("%s was changed after the kill and has been overwritten: %q", path, content)
		}
		if !strings.Contains(res.stderr, path) {
			t.Errorf("%s is not named on standard error:\n%s", path, res.stderr)
		}
	}
	if after["lib/new.sh"] != before["lib/new.sh"] {
		t.Error("the file that was still as the killed run left it was not put back")
	}
	if _, err := os.Lstat(filepath.Join(r.dir, ".git", "eulerchecker-snapshot")); err != nil {
		t.Error("the saved copies were removed although files could not be put back")
	}

	// Once the files are put right by hand, the next run finishes the job.
	r.write("greet.sh", "greet() { echo hi; }\n") // the state the swap gave it
	os.RemoveAll(filepath.Join(r.dir, "old"))
	r.check("--base", base, "--head", head, "--test-command", "sh greet_test.sh").
		expect(t, 0, "falsified:failed_without_change")
	r.assertUntouched(before)
}

// @verifies REQ-4
func TestRunKilledBeforeTheSwapLeavesNothingToRecover(t *testing.T) {
	r, base, head := greetRepo(t)
	before := r.state()
	// Saved copies without a manifest: the run died while saving them.
	dir := filepath.Join(r.dir, ".git", "eulerchecker-snapshot")
	os.Mkdir(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "0.head"), []byte("partial"), 0o600)
	r.check("--base", base, "--head", head, "--test-command", "sh greet_test.sh").
		expect(t, 0, "falsified:failed_without_change")
	r.assertUntouched(before)
}
