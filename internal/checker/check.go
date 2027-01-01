package checker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
)

// checker carries one run.
type checker struct {
	opts   options
	stderr io.Writer

	root   string // real path of the worktree
	gitDir string
	base   string // full hash, empty until resolved
	head   string
	impl   []implFile
	tests  []testResult
	build  *buildResult
	snap   *snapshot
}

// halt ends a run that reaches no answer: nothing is printed on standard
// output and the exit code is none of 0, 3 and 65.
type halt struct {
	code int
	msg  string
}

func (c *checker) say(format string, args ...any) {
	fmt.Fprintf(c.stderr, "eulerchecker: "+format+"\n", args...)
}

func (c *checker) run(stdout io.Writer) int {
	for _, command := range c.opts.tests {
		c.tests = append(c.tests, testResult{Command: command})
	}

	// A signal the tool can catch does not end it at once: the run stops the
	// command it is waiting for, puts everything back, and then exits.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var caught atomic.Int32
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	go func() {
		if sig, ok := (<-signals).(syscall.Signal); ok {
			caught.Store(int32(sig))
			cancel()
		}
	}()

	h := c.judge(ctx)
	if h == nil && ctx.Err() != nil {
		h = c.interrupted()
	}
	if h != nil {
		if sig := caught.Load(); sig != 0 {
			h.code = 128 + int(sig)
		}
		c.say("%s", h.msg)
		return h.code
	}

	doc := document{
		Schema:   schemaID,
		Tool:     "eulerchecker",
		Version:  version,
		Data:     documentData{Implementation: c.impl, Build: c.build, Tests: c.tests},
		Metadata: c.opts.metadata,
	}
	if doc.Data.Implementation == nil {
		doc.Data.Implementation = []implFile{}
	}
	if c.base != "" {
		doc.Data.Base = &c.base
	}
	if c.head != "" {
		doc.Data.Head = &c.head
	}
	code := doc.summarise()
	out, err := doc.encode()
	if err == nil {
		_, err = stdout.Write(out)
	}
	if err != nil {
		// Never exit 0 or 3 unless the whole document was written.
		c.say("the document could not be written: %v", err)
		return exitInternal
	}
	for _, t := range c.tests {
		c.say("%s (%s): %s", t.Verdict, t.ReasonCode, t.Command)
	}
	c.say("%s", doc.Reason)
	return code
}

// stop gives every test command the verdict cannot_falsify with one reason.
func (c *checker) stop(reasonCode string, detail any) *halt {
	for i := range c.tests {
		t := &c.tests[i]
		t.Verdict, t.ReasonCode = cannotFalsify, reasonCode
	}
	if detail != nil {
		c.say("%v", detail)
	}
	return nil
}

func internal(err error) *halt {
	return &halt{exitInternal, "internal error: " + err.Error()}
}

// interrupted puts everything back after the tool was told to stop.
func (c *checker) interrupted() *halt {
	msg := "interrupted; everything was put back"
	if err := c.putBack(); err != nil {
		msg = fmt.Sprintf("interrupted, and the worktree could not be put back: %v", err)
	}
	return &halt{exitInternal, msg}
}

// putBack undoes the swap and makes every tracked file equal to the head.
// The saved copies are removed only when all of that worked.
func (c *checker) putBack() error {
	var errs []error
	if c.snap != nil {
		errs = append(errs, c.snap.restore())
	}
	if c.head != "" && c.root != "" {
		errs = append(errs, restoreTracked(c.root, c.head))
	}
	err := errors.Join(errs...)
	if err == nil && c.snap != nil {
		c.snap.discard()
		c.snap = nil
	}
	return err
}

// judge does the work. It returns nil when every test command has a verdict.
func (c *checker) judge(ctx context.Context) *halt {
	root, err := worktreeRoot(c.opts.worktree)
	if err != nil {
		if _, lookErr := execLookGit(); lookErr != nil {
			return internal(lookErr)
		}
		return c.stop("not_a_worktree", err)
	}
	out, err := git(root, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return internal(err)
	}
	gitDir := strings.TrimRight(string(out), "\n")

	ok, err := lockWorktree(gitDir)
	if err != nil {
		return internal(err)
	}
	if !ok {
		return &halt{exitTemporary, "another run holds this worktree; nothing was touched, try again later"}
	}
	if err := c.recoverEarlierRun(root, gitDir); err != nil {
		return c.stop("restore_failed", err)
	}

	base, err := resolveCommit(root, c.opts.base)
	if err != nil {
		return c.stop("base_unresolved", fmt.Sprintf("the base %q does not resolve to a commit", c.opts.base))
	}
	c.base = base
	head, err := resolveCommit(root, c.opts.head)
	if err != nil {
		return c.stop("head_mismatch", fmt.Sprintf("the head %q does not resolve to a commit", c.opts.head))
	}
	current, err := resolveCommit(root, "HEAD")
	if err != nil || current != head {
		return c.stop("head_mismatch", fmt.Sprintf("the worktree does not have the head %s checked out", head))
	}
	c.head = head
	if !isAncestor(root, base, head) {
		return c.stop("base_not_ancestor", nil)
	}

	cfg, err := loadConfig(root, base)
	if err != nil {
		return &halt{exitUsage, err.Error()}
	}
	changes, err := changedFiles(root, base, head)
	if err != nil {
		return internal(err)
	}
	if reasonCode := exemption(c.opts, cfg, changes); reasonCode != "" {
		for i := range c.tests {
			c.tests[i].Verdict, c.tests[i].ReasonCode = exempt, reasonCode
		}
		return nil
	}

	dirty, err := trackedChanges(root)
	if err != nil {
		return internal(err)
	}
	if dirty != "" {
		return c.stop("worktree_dirty", "tracked files differ from the head:\n"+dirty)
	}

	var implChanges []change
	for _, ch := range changes {
		if matchesAny(cfg.testPatterns, ch.path) {
			continue
		}
		f := implFile{Path: ch.path, baseExec: ch.oldMode == modeExec}
		switch ch.status {
		case 'A':
			f.Swap = swapRemoved
		case 'D':
			f.Swap = swapRecreated
		default:
			f.Swap = swapReverted
		}
		c.impl = append(c.impl, f)
		implChanges = append(implChanges, ch)
	}
	if len(c.impl) == 0 {
		return c.stop("no_implementation_in_change", nil)
	}
	for i, ch := range implChanges {
		reasonCode, detail := checkPath(root, ch, c.impl[i])
		if reasonCode != "" {
			return c.stop(reasonCode, detail)
		}
	}

	// From here on the worktree may be changed, by the swap or by a command,
	// so every way out goes through putBack.
	c.root, c.gitDir = root, gitDir
	c.snap, err = takeSnapshot(root, gitDir, base, head, c.impl)
	if err != nil {
		if c.snap != nil {
			c.snap.discard()
			c.snap = nil
		}
		return c.stop("snapshot_failed", err)
	}
	if h := c.judgeTests(ctx); h != nil {
		if err := c.putBack(); err != nil {
			h.msg += fmt.Sprintf("; the worktree could not be put back: %v", err)
		}
		return h
	}
	if ctx.Err() != nil {
		return c.interrupted()
	}
	if err := c.putBack(); err != nil {
		return c.stop("restore_failed", err)
	}
	return nil
}

// judgeTests runs the commands: at head, with the implementation swapped,
// and at head again for each one that failed in between.
func (c *checker) judgeTests(ctx context.Context) *halt {
	pending := 0
	for i := range c.tests {
		t := &c.tests[i]
		c.say("running at head: %s", t.Command)
		res, err := runCommand(ctx, c.root, t.Command)
		if err != nil {
			return internal(err)
		}
		if res.interrupted {
			return nil
		}
		t.ExitAtHead = res.status
		switch res.outcome() {
		case ranPassed:
			pending++
		case ranFailed:
			t.Verdict, t.ReasonCode = cannotFalsify, "fails_at_head"
		case ranNotRunnable:
			t.Verdict, t.ReasonCode = cannotFalsify, "command_not_runnable"
		case ranKilled:
			t.Verdict, t.ReasonCode = cannotFalsify, "killed_by_signal"
		}
		if t.Verdict != "" {
			c.showTail(res)
		}
	}
	if pending == 0 {
		return nil
	}

	// A command may have changed tracked files. The swap starts from the head.
	if err := restoreTracked(c.root, c.head); err != nil {
		return c.stop("restore_failed", err)
	}
	if err := c.snap.swap(); err != nil {
		return internal(err)
	}
	for _, f := range c.impl {
		c.say("%s for the run: %s", f.Swap, f.Path)
	}
	if c.opts.build != "" {
		c.say("running the build command without the change: %s", c.opts.build)
		res, err := runCommand(ctx, c.root, c.opts.build)
		if err != nil {
			return internal(err)
		}
		if res.interrupted {
			return nil
		}
		c.build = &buildResult{Command: c.opts.build, ExitStatus: res.status}
		reasonCode := map[string]string{
			ranFailed:      "build_failed",
			ranNotRunnable: "command_not_runnable",
			ranKilled:      "killed_by_signal",
		}[res.outcome()]
		if reasonCode != "" {
			// A test that fails now would prove nothing, so none is run.
			c.showTail(res)
			for i := range c.tests {
				if t := &c.tests[i]; t.Verdict == "" {
					t.Verdict, t.ReasonCode = cannotFalsify, reasonCode
				}
			}
		}
	}
	var again []*testResult
	for i := range c.tests {
		t := &c.tests[i]
		if t.Verdict != "" {
			continue
		}
		c.say("running without the change: %s", t.Command)
		res, err := runCommand(ctx, c.root, t.Command)
		if err != nil {
			return internal(err)
		}
		if res.interrupted {
			return nil
		}
		t.ExitWithoutChange = res.status
		switch res.outcome() {
		case ranPassed:
			t.Verdict, t.ReasonCode = notFalsified, "passed_without_change"
		case ranFailed:
			again = append(again, t)
		case ranNotRunnable:
			t.Verdict, t.ReasonCode = cannotFalsify, "command_not_runnable"
		case ranKilled:
			t.Verdict, t.ReasonCode = cannotFalsify, "killed_by_signal"
		}
		c.showTail(res)
	}

	if err := c.putBack(); err != nil {
		return c.stop("restore_failed", err)
	}
	for _, t := range again {
		c.say("running at head again: %s", t.Command)
		res, err := runCommand(ctx, c.root, t.Command)
		if err != nil {
			return internal(err)
		}
		if res.interrupted {
			return nil
		}
		t.ExitAtHeadAgain = res.status
		if res.outcome() == ranPassed {
			t.Verdict, t.ReasonCode = falsified, "failed_without_change"
		} else {
			t.Verdict, t.ReasonCode = cannotFalsify, "not_repeatable"
			c.showTail(res)
		}
	}
	return nil
}

// showTail prints the last lines of a command that did not pass.
func (c *checker) showTail(res cmdResult) {
	if res.outcome() == ranPassed || res.tail == "" {
		return
	}
	for _, line := range strings.Split(res.tail, "\n") {
		fmt.Fprintf(c.stderr, "  | %s\n", line)
	}
}

// checkPath refuses an implementation path the swap could not handle
// safely. It returns an empty reason code for a path that is fine.
func checkPath(root string, ch change, f implFile) (reasonCode, detail string) {
	for _, m := range []string{ch.oldMode, ch.newMode} {
		if m == modeLink || m == modeSubmodule {
			return "unsupported_path", f.Path + " is a symbolic link or a submodule"
		}
	}
	if ch.status != 'A' && ch.status != 'M' && ch.status != 'D' {
		return "unsupported_path", f.Path + " changed its type"
	}
	// Walk down from the root. A linked directory may not lead outside.
	dir := root
	parts := strings.Split(f.Path, "/")
	for _, part := range parts[:len(parts)-1] {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if err != nil {
			return "", "" // not there yet: the swap creates it
		}
		if info.Mode()&os.ModeSymlink != 0 {
			real, err := filepath.EvalSymlinks(dir)
			if err != nil || !within(root, real) {
				return "unsupported_path", f.Path + " lies under a linked directory that leads outside the worktree"
			}
			info, err = os.Stat(dir)
			if err != nil {
				return "unsupported_path", f.Path + " lies under a link that cannot be followed"
			}
		}
		if !info.IsDir() {
			return "path_occupied", f.Path + " cannot be brought back: " + part + " is in the way"
		}
	}
	info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(f.Path)))
	switch {
	case err == nil && info.Mode()&os.ModeSymlink != 0:
		return "unsupported_path", f.Path + " is a symbolic link on disk"
	case err == nil && f.Swap == swapRecreated:
		return "path_occupied", f.Path + " already has something untracked at its path"
	}
	return "", ""
}

// exemption returns the reason code when the question does not apply to the
// change, and an empty string when the change is to be judged.
func exemption(opts options, cfg config, changes []change) string {
	switch opts.exempt {
	case "no-behaviour-change":
		return "no_behaviour_change"
	case "tests-only":
		return "tests_only"
	}
	if len(changes) == 0 || len(cfg.exemptPatterns) == 0 {
		return ""
	}
	for _, ch := range changes {
		if !matchesAny(cfg.exemptPatterns, ch.path) {
			return ""
		}
	}
	return "only_exempt_paths"
}

// recoverEarlierRun looks for the saved copies of a run that was killed in
// this worktree, and undoes what is left of its swap.
func (c *checker) recoverEarlierRun(root, gitDir string) error {
	if _, err := os.Lstat(snapshotDir(gitDir)); err != nil {
		return nil
	}
	s, err := loadSnapshot(root, gitDir)
	if errors.Is(err, errNoManifest) {
		s.discard() // killed before it swapped anything
		return nil
	}
	if err != nil {
		return fmt.Errorf("an earlier run was killed, and its saved copies in %s cannot be read: %w", s.dir, err)
	}
	changed, err := s.recoverKilled()
	if err != nil {
		return fmt.Errorf("an earlier run was killed, and its files could not be put back from %s: %w", s.dir, err)
	}
	if len(changed) > 0 {
		return fmt.Errorf("an earlier run was killed while these files were swapped, and they have changed since, so they were left alone: %s. Their saved copies are in %s; put the files right and remove that directory",
			strings.Join(changed, ", "), s.dir)
	}
	s.discard()
	c.say("an earlier run in this worktree was killed; its %d swapped files were checked and put back", len(s.Entries))
	return nil
}
