package checker

// The tests run the built program against small repositories made for each
// case, and check what docs/contract.md promises: the verdict, the exit
// code, the document, and the state of the worktree afterwards.

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

var program string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "eulerchecker-test-")
	if err != nil {
		panic(err)
	}
	program = filepath.Join(dir, "eulerchecker")
	if out, err := exec.Command("go", "build", "-o", program, "github.com/eulerline/eulerchecker").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "go build: %v\n%s", err, out)
		os.Exit(1)
	}
	// The repositories under test must not pick up the machine's git settings.
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	// The files of the test repositories are written with mode 0644. With this
	// mask, a tracked file that git checks out again gets the same mode.
	syscall.Umask(0o022)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &repo{t, filepath.Join(dir, "repo")}
	if err := os.Mkdir(r.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r.git("init", "-q", "-b", "main")
	r.git("config", "user.email", "test@example.invalid")
	r.git("config", "user.name", "test")
	return r
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", r.dir}, args...)...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *repo) write(path, content string) {
	r.t.Helper()
	full := filepath.Join(r.dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *repo) commit(message string) string {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "-m", message)
	return r.git("rev-parse", "HEAD")
}

// state describes every file in the worktree outside the git directory: its
// kind, its permission bits and its content.
func (r *repo) state() map[string]string {
	r.t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(r.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(r.dir, path)
		if rel == ".git" {
			return filepath.SkipDir
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		desc := info.Mode().String()
		if info.Mode().IsRegular() {
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			desc += fmt.Sprintf(" %x", sha256.Sum256(content))
		}
		files[rel] = desc
		return nil
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return files
}

// assertUntouched checks that the worktree is as it was, that git sees a
// clean checkout, and that no saved copies were left behind.
func (r *repo) assertUntouched(before map[string]string) {
	r.t.Helper()
	if after := r.state(); !reflect.DeepEqual(before, after) {
		r.t.Errorf("the worktree changed:\nbefore %v\nafter  %v", before, after)
	}
	if status := r.git("status", "--porcelain", "--untracked-files=no"); status != "" {
		r.t.Errorf("git sees changes:\n%s", status)
	}
	if _, err := os.Lstat(filepath.Join(r.dir, ".git", "eulerchecker-snapshot")); err == nil {
		r.t.Error("the saved copies were left behind")
	}
}

type result struct {
	code   int
	stdout string
	stderr string
	doc    document
}

func (r *repo) check(args ...string) result {
	r.t.Helper()
	return r.checkEnv(nil, args...)
}

func (r *repo) checkEnv(env []string, args ...string) result {
	r.t.Helper()
	cmd := exec.Command(program, append([]string{"--worktree", r.dir}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	res := result{stdout: stdout.String(), stderr: stderr.String()}
	if exit, ok := err.(*exec.ExitError); ok {
		res.code = exit.ExitCode()
	} else if err != nil {
		r.t.Fatal(err)
	}
	switch res.code {
	case 0, 3, 65:
		dec := json.NewDecoder(strings.NewReader(res.stdout))
		if err := dec.Decode(&res.doc); err != nil {
			r.t.Fatalf("exit %d without a readable document: %v\n%s\n%s", res.code, err, res.stdout, res.stderr)
		}
		if dec.More() {
			r.t.Errorf("more than one document on standard output:\n%s", res.stdout)
		}
	default:
		if res.stdout != "" {
			r.t.Errorf("exit %d with text on standard output:\n%s", res.code, res.stdout)
		}
	}
	return res
}

// expect checks the exit code and the document's kind and result, which
// must agree, and returns the verdicts for a closer look.
func (res result) expect(t *testing.T, code int, verdicts ...string) []testResult {
	t.Helper()
	if res.code != code {
		t.Fatalf("exit code %d, want %d\n%s\n%s", res.code, code, res.stdout, res.stderr)
	}
	want := map[int][2]string{
		0:  {"positive", "falsified"},
		3:  {"negative", "not_falsified"},
		65: {"indeterminate", "cannot_falsify"},
	}[code]
	if code == 0 && len(verdicts) > 0 && strings.HasPrefix(verdicts[0], "exempt:") {
		want[1] = "exempt"
	}
	d := res.doc
	if d.Kind != want[0] || d.Result != want[1] {
		t.Errorf("kind %q and result %q, want %q and %q", d.Kind, d.Result, want[0], want[1])
	}
	if d.Schema != "eulerline/eulerchecker/verdict/v1" || d.Tool != "eulerchecker" || d.Version == "" || d.Reason == "" {
		t.Errorf("the envelope is not filled in: %+v", d)
	}
	var got []string
	for _, test := range d.Data.Tests {
		got = append(got, test.Verdict+":"+test.ReasonCode)
	}
	if !reflect.DeepEqual(got, verdicts) {
		t.Errorf("verdicts %v, want %v\n%s", got, verdicts, res.stderr)
	}
	return d.Data.Tests
}

// statuses writes a test's three exit statuses as one string, such as
// "0 1 0" or "0 0 null".
func statuses(t testResult) string {
	var parts []string
	for _, p := range []*int{t.ExitAtHead, t.ExitWithoutChange, t.ExitAtHeadAgain} {
		if p == nil {
			parts = append(parts, "null")
		} else {
			parts = append(parts, fmt.Sprint(*p))
		}
	}
	return strings.Join(parts, " ")
}

// greetRepo is the repository of the contract's examples: the change makes
// greet say "hello" instead of "hi" and adds two tests, one of which depends
// on the change.
func greetRepo(t *testing.T) (r *repo, base, head string) {
	t.Helper()
	r = newRepo(t)
	r.write("greet.sh", "greet() { echo hi; }\n")
	r.write("notes.txt", "notes\n")
	base = r.commit("base")
	r.write("greet.sh", "greet() { echo hello; }\n")
	r.write("greet_test.sh", ". ./greet.sh; [ \"$(greet)\" = \"hello\" ]\n")
	r.write("shape_test.sh", ". ./greet.sh; [ -n \"$(greet)\" ]\n")
	head = r.commit("change")
	return r, base, head
}

// startAndWait starts a run whose test command creates the file named by
// MARK and then waits, and returns once that file exists. The run is ended
// with a signal it can catch, so that it stops what it started.
func startAndWait(t *testing.T, r *repo, mark string, args ...string) (*exec.Cmd, *bytes.Buffer) {
	t.Helper()
	cmd := exec.Command(program, append([]string{"--worktree", r.dir}, args...)...)
	cmd.Env = append(os.Environ(), "MARK="+mark)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cmd.Process.Signal(syscall.SIGTERM)
			cmd.Wait()
		}
	})
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(mark); err == nil {
			return cmd, &stdout
		}
		if time.Now().After(deadline) {
			t.Fatal("the test command never started")
		}
	}
}
