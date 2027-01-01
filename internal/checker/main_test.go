package checker

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

// @verifies REQ-1
func TestFalsified(t *testing.T) {
	r, base, head := greetRepo(t)
	before := r.state()
	res := r.check("--base", base, "--head", head, "--test-command", "sh greet_test.sh")
	tests := res.expect(t, 0, "falsified:failed_without_change")
	if got := statuses(tests[0]); got != "0 1 0" {
		t.Errorf("exit statuses %s, want 0 1 0", got)
	}
	d := res.doc
	if d.Reason != "The test fails without the change." {
		t.Errorf("reason %q", d.Reason)
	}
	if *d.Data.Base != base || *d.Data.Head != head {
		t.Errorf("base %s and head %s, want full hashes %s and %s", *d.Data.Base, *d.Data.Head, base, head)
	}
	if want := []implFile{{Path: "greet.sh", Swap: "reverted"}}; !reflect.DeepEqual(d.Data.Implementation, want) {
		t.Errorf("implementation %+v, want %+v", d.Data.Implementation, want)
	}
	if !strings.Contains(res.stdout, `"build": null`) || string(d.Metadata) != "{}" {
		t.Errorf("build must be null and metadata empty:\n%s", res.stdout)
	}
	r.assertUntouched(before)
}

// @verifies REQ-2
func TestNotFalsified(t *testing.T) {
	r, base, head := greetRepo(t)
	before := r.state()
	res := r.check("--base", base, "--head", head, "--test-command", "sh shape_test.sh")
	tests := res.expect(t, 3, "not_falsified:passed_without_change")
	if got := statuses(tests[0]); got != "0 0 null" {
		t.Errorf("exit statuses %s, want 0 0 null", got)
	}
	r.assertUntouched(before)
}

// @verifies REQ-8
func TestSeveralTestsGiveTheWorstKind(t *testing.T) {
	r, base, head := greetRepo(t)
	before := r.state()
	r.check("--base", base, "--head", head,
		"--test-command", "sh greet_test.sh", "--test-command=sh shape_test.sh").
		expect(t, 3, "falsified:failed_without_change", "not_falsified:passed_without_change")
	r.check("--base", base, "--head", head,
		"--test-command", "sh shape_test.sh", "--test-command", "no-such-runner", "--test-command", "sh greet_test.sh").
		expect(t, 65, "not_falsified:passed_without_change", "cannot_falsify:command_not_runnable", "falsified:failed_without_change")
	r.check("--base", base, "--head", head,
		"--test-command", "sh greet_test.sh", "--test-command", "sh greet_test.sh").
		expect(t, 0, "falsified:failed_without_change", "falsified:failed_without_change")
	r.assertUntouched(before)
}

// @verifies REQ-3
func TestCommandsThatDoNotRunCleanly(t *testing.T) {
	r, base, head := greetRepo(t)
	r.write("runner_test.sh", "echo ran\n") // not executable
	head = r.commit("a runner that may not be executed")
	before := r.state()
	cases := []struct {
		command    string
		reasonCode string
		statuses   string
	}{
		{"no-such-runner greet_test.sh", "command_not_runnable", "127 null null"},
		{"./runner_test.sh", "command_not_runnable", "126 null null"},
		{"kill -TERM $$", "killed_by_signal", ""},
		{"exit 200", "killed_by_signal", "200 null null"},
		{"false", "fails_at_head", "1 null null"},
	}
	for _, c := range cases {
		res := r.check("--base", base, "--head", head, "--test-command", c.command)
		tests := res.expect(t, 65, "cannot_falsify:"+c.reasonCode)
		if got := statuses(tests[0]); c.statuses != "" && got != c.statuses {
			t.Errorf("%s: exit statuses %s, want %s", c.command, got, c.statuses)
		}
		if tests[0].ExitWithoutChange != nil {
			t.Errorf("%s: ran without the change although it did not pass at head", c.command)
		}
		if len(res.doc.Data.Implementation) != 1 {
			t.Errorf("%s: the implementation that would have been swapped is not listed", c.command)
		}
	}
	r.assertUntouched(before)
}

// @verifies REQ-3
func TestCrashWithoutTheChangeIsNotEvidence(t *testing.T) {
	r, base, head := greetRepo(t)
	before := r.state()
	r.check("--base", base, "--head", head,
		"--test-command", `. ./greet.sh; [ "$(greet)" = hello ] || kill -KILL $$`).
		expect(t, 65, "cannot_falsify:killed_by_signal")
	r.check("--base", base, "--head", head,
		"--test-command", `. ./greet.sh; [ "$(greet)" = hello ] || no-such-runner`).
		expect(t, 65, "cannot_falsify:command_not_runnable")
	r.assertUntouched(before)
}

// @verifies REQ-3
func TestNotRepeatable(t *testing.T) {
	r, base, head := greetRepo(t)
	before := r.state()
	count := filepath.Join(filepath.Dir(r.dir), "count")
	// Passes the first time it is run, and never again.
	command := `n=$(cat "$COUNT" 2>/dev/null || echo 0); echo $((n+1)) >"$COUNT"; [ "$n" -eq 0 ]`
	res := r.checkEnv([]string{"COUNT=" + count}, "--base", base, "--head", head, "--test-command", command)
	tests := res.expect(t, 65, "cannot_falsify:not_repeatable")
	if got := statuses(tests[0]); got != "0 1 1" {
		t.Errorf("exit statuses %s, want 0 1 1", got)
	}
	r.assertUntouched(before)
}

// @verifies REQ-3
func TestInputsThatCannotBeJudged(t *testing.T) {
	r, base, head := greetRepo(t)
	r.git("switch", "-q", "-c", "side", base)
	r.write("side.txt", "side\n")
	side := r.commit("not on the way to the head")
	r.git("switch", "-q", "main")
	before := r.state()

	res := r.check("--base", strings.Repeat("0", 40), "--head", head, "--test-command", "true")
	res.expect(t, 65, "cannot_falsify:base_unresolved")
	if res.doc.Data.Base != nil {
		t.Errorf("a base that does not resolve must be null, got %s", *res.doc.Data.Base)
	}
	r.check("--base", base, "--head", "no-such-branch", "--test-command", "true").
		expect(t, 65, "cannot_falsify:head_mismatch")
	r.check("--base", base, "--head", base, "--test-command", "true").
		expect(t, 65, "cannot_falsify:head_mismatch")
	r.check("--base", side, "--head", head, "--test-command", "true").
		expect(t, 65, "cannot_falsify:base_not_ancestor")
	r.check("--base", head, "--head", head, "--test-command", "true").
		expect(t, 65, "cannot_falsify:no_implementation_in_change")
	r.check("--base", "main~1", "--head", "main", "--test-command", "false", "--test-command", "false").
		expect(t, 65, "cannot_falsify:fails_at_head", "cannot_falsify:fails_at_head")
	r.assertUntouched(before)

	sub := filepath.Join(r.dir, "sub")
	os.Mkdir(sub, 0o755)
	for _, dir := range []string{sub, filepath.Dir(r.dir), filepath.Join(r.dir, "missing")} {
		cmd := exec.Command(program, "--worktree", dir, "--base", base, "--head", head, "--test-command", "true")
		out, _ := cmd.Output()
		if cmd.ProcessState.ExitCode() != 65 || !strings.Contains(string(out), `"not_a_worktree"`) {
			t.Errorf("%s: exit %d, want 65 with not_a_worktree\n%s", dir, cmd.ProcessState.ExitCode(), out)
		}
	}
}

// @verifies REQ-7
func TestOnlyTestsChanged(t *testing.T) {
	r, _, head := greetRepo(t)
	r.write("tests/more.sh", "true\n")
	r.write("shape_test.sh", "true\n")
	next := r.commit("tests only")
	r.check("--base", head, "--head", next, "--test-command", "sh shape_test.sh").
		expect(t, 65, "cannot_falsify:no_implementation_in_change")
}

// @verifies REQ-3
func TestDirtyWorktree(t *testing.T) {
	r, base, head := greetRepo(t)
	r.write("notes.txt", "edited\n")
	before := r.state()
	r.check("--base", base, "--head", head, "--test-command", "sh greet_test.sh").
		expect(t, 65, "cannot_falsify:worktree_dirty")
	if after := r.state(); !reflect.DeepEqual(before, after) {
		t.Error("a dirty worktree was changed")
	}
	// An untracked file is not a change to a tracked one.
	r.git("checkout", "-q", "--", "notes.txt")
	r.write("scratch.txt", "mine\n")
	r.check("--base", base, "--head", head, "--test-command", "sh greet_test.sh").
		expect(t, 0, "falsified:failed_without_change")
}

// @verifies REQ-4
func TestNewFileIsRemovedAndComesBackWithItsPermissions(t *testing.T) {
	r := newRepo(t)
	r.write("keep.txt", "x\n")
	base := r.commit("base")
	r.write("lib/new.sh", "feature() { return 0; }\n")
	r.write("new_test.sh", "[ -e lib/new.sh ] && . lib/new.sh && feature\n")
	head := r.commit("change")
	// Bits that git does not record, so only a saved copy can bring them back.
	if err := os.Chmod(filepath.Join(r.dir, "lib/new.sh"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := r.state()
	res := r.check("--base", base, "--head", head, "--test-command", "sh new_test.sh")
	res.expect(t, 0, "falsified:failed_without_change")
	if want := []implFile{{Path: "lib/new.sh", Swap: "removed"}}; !reflect.DeepEqual(res.doc.Data.Implementation, want) {
		t.Errorf("implementation %+v, want %+v", res.doc.Data.Implementation, want)
	}
	r.assertUntouched(before)
}

// @verifies REQ-4
func TestDeletedFileIsBroughtBackForTheRun(t *testing.T) {
	r := newRepo(t)
	r.write("old/legacy.sh", "legacy() { echo legacy; }\n")
	r.write("keep.txt", "x\n")
	base := r.commit("base")
	r.git("rm", "-q", "old/legacy.sh")
	r.write("gone_test.sh", "[ ! -e old/legacy.sh ]\n")
	head := r.commit("remove the legacy code")
	before := r.state()
	res := r.check("--base", base, "--head", head, "--test-command", "sh gone_test.sh")
	res.expect(t, 0, "falsified:failed_without_change")
	if want := []implFile{{Path: "old/legacy.sh", Swap: "recreated"}}; !reflect.DeepEqual(res.doc.Data.Implementation, want) {
		t.Errorf("implementation %+v, want %+v", res.doc.Data.Implementation, want)
	}
	r.assertUntouched(before)

	// Something untracked at the path is never overwritten.
	r.write("old/legacy.sh", "mine\n")
	before = r.state()
	r.check("--base", base, "--head", head, "--test-command", "sh gone_test.sh").
		expect(t, 65, "cannot_falsify:path_occupied")
	if after := r.state(); !reflect.DeepEqual(before, after) {
		t.Error("an occupied path was changed")
	}
}

// @verifies REQ-5
func TestLinksAreRefused(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside")
	os.Mkdir(outside, 0o755)
	os.WriteFile(filepath.Join(outside, "legacy.sh"), []byte("do not touch\n"), 0o644)

	// A file the change deleted, whose directory is now a link to elsewhere.
	r := newRepo(t)
	r.write("old/legacy.sh", "legacy() { echo legacy; }\n")
	r.write("keep.txt", "x\n")
	base := r.commit("base")
	r.git("rm", "-q", "old/legacy.sh")
	head := r.commit("remove the legacy code")
	if err := os.Symlink(outside, filepath.Join(r.dir, "old")); err != nil {
		t.Fatal(err)
	}
	r.check("--base", base, "--head", head, "--test-command", "true").
		expect(t, 65, "cannot_falsify:unsupported_path")

	// An implementation path that is itself a link.
	r = newRepo(t)
	r.write("a.txt", "a\n")
	os.Symlink("a.txt", filepath.Join(r.dir, "current"))
	base = r.commit("base")
	os.Remove(filepath.Join(r.dir, "current"))
	os.Symlink(filepath.Join(outside, "legacy.sh"), filepath.Join(r.dir, "current"))
	head = r.commit("point the link elsewhere")
	r.check("--base", base, "--head", head, "--test-command", "true").
		expect(t, 65, "cannot_falsify:unsupported_path")

	if content, _ := os.ReadFile(filepath.Join(outside, "legacy.sh")); string(content) != "do not touch\n" {
		t.Errorf("a file outside the worktree was changed: %q", content)
	}
}

// @verifies REQ-4
func TestWhatTheCommandsLeaveBehind(t *testing.T) {
	r, base, head := greetRepo(t)
	before := r.state()
	// A tracked file a command changes or removes is put back. A file a
	// command creates belongs to the caller and stays.
	command := "echo more >>notes.txt; echo report >report.txt; sh greet_test.sh; s=$?; rm -f shape_test.sh; exit $s"
	r.check("--base", base, "--head", head, "--test-command", command).
		expect(t, 0, "falsified:failed_without_change")
	if content, err := os.ReadFile(filepath.Join(r.dir, "report.txt")); err != nil || string(content) != "report\n" {
		t.Errorf("the file the command created is gone or changed: %q %v", content, err)
	}
	os.Remove(filepath.Join(r.dir, "report.txt"))
	r.assertUntouched(before)
}

// @verifies REQ-8
func TestMetadataIsReturned(t *testing.T) {
	r, base, head := greetRepo(t)
	res := r.check("--base", base, "--head", head, "--test-command", "sh greet_test.sh",
		"--metadata", `{"run": 7, "tags": ["a", "b"]}`)
	res.expect(t, 0, "falsified:failed_without_change")
	var got any
	json.Unmarshal(res.doc.Metadata, &got)
	if want := map[string]any{"run": 7.0, "tags": []any{"a", "b"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("metadata %v, want %v", got, want)
	}
}

// @verifies REQ-8
func TestUsageErrors(t *testing.T) {
	r, base, head := greetRepo(t)
	before := r.state()
	cases := [][]string{
		{"--head", head, "--test-command", "true"},
		{"--base", base, "--test-command", "true"},
		{"--base", base, "--head", head},
		{"--base", base, "--head", head, "--test-command", "true", "--no-such-flag"},
		{"--base", base, "--head", head, "--test-command", "true", "extra"},
		{"--base", base, "--head", head, "--test-command"},
		{"--base", base, "--head", head, "--test-command", " "},
		{"--base", base, "--base", base, "--head", head, "--test-command", "true"},
		{"--base", base, "--head", head, "--test-command", "true", "--metadata", "[1]"},
		{"--base", base, "--head", head, "--test-command", "true", "--metadata", "{"},
		{"--base", base, "--head", head, "--test-command", "true", "--help"},
		{"--base", base, "--head", head, "--test-command", "true", "--version"},
		{"-base", base, "--head", head, "--test-command", "true"},
	}
	for _, args := range cases {
		if res := r.check(args...); res.code != 64 || res.stderr == "" {
			t.Errorf("%v: exit %d, want 64 with a message\n%s", args, res.code, res.stderr)
		}
	}
	r.assertUntouched(before)
}

// @verifies REQ-8
func TestHelpAndVersion(t *testing.T) {
	for _, flag := range []string{"--help", "--version"} {
		out, err := exec.Command(program, flag).Output()
		if err != nil || len(out) == 0 {
			t.Errorf("%s: %v, output %q", flag, err, out)
		}
	}
	out, _ := exec.Command(program, "--version").Output()
	if string(out) != version+"\n" {
		t.Errorf("--version printed %q", out)
	}
}

// @verifies REQ-4
func TestInterruptedRunPutsEverythingBack(t *testing.T) {
	r, base, head := greetRepo(t)
	before := r.state()
	mark := filepath.Join(filepath.Dir(r.dir), "mark")
	// Waits only while the implementation is swapped, so the signal arrives
	// halfway: after the swap and before the restore.
	command := `if grep -q hi greet.sh; then echo more >>notes.txt; touch "$MARK"; sleep 60; fi`
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		os.Remove(mark)
		cmd, stdout := startAndWait(t, r, mark, "--base", base, "--head", head, "--test-command", command)
		if content, _ := os.ReadFile(filepath.Join(r.dir, "greet.sh")); !strings.Contains(string(content), "hi") {
			t.Fatalf("the implementation was not swapped when the signal was sent: %q", content)
		}
		cmd.Process.Signal(sig)
		cmd.Wait()
		if code := cmd.ProcessState.ExitCode(); code != 128+int(sig) {
			t.Errorf("%v: exit code %d, want %d", sig, code, 128+int(sig))
		}
		if stdout.Len() != 0 {
			t.Errorf("%v: an interrupted run printed a document:\n%s", sig, stdout)
		}
		r.assertUntouched(before)
	}
	// The worktree is free again and the answer is unchanged.
	r.check("--base", base, "--head", head, "--test-command", "sh greet_test.sh").
		expect(t, 0, "falsified:failed_without_change")
}

// @verifies REQ-5
func TestSecondRunInTheSameWorktreeWaitsItsTurn(t *testing.T) {
	r, base, head := greetRepo(t)
	before := r.state()
	mark := filepath.Join(filepath.Dir(r.dir), "mark")
	first, _ := startAndWait(t, r, mark, "--base", base, "--head", head, "--test-command", `touch "$MARK"; sleep 60`)
	res := r.check("--base", base, "--head", head, "--test-command", "sh greet_test.sh")
	if res.code != 75 {
		t.Errorf("exit code %d, want 75\n%s", res.code, res.stderr)
	}
	// The turn ends with the process that holds it.
	first.Process.Signal(syscall.SIGTERM)
	first.Wait()
	r.check("--base", base, "--head", head, "--test-command", "sh greet_test.sh").
		expect(t, 0, "falsified:failed_without_change")
	r.assertUntouched(before)
}
