package checker

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// git runs git in the given directory and returns its standard output.
func git(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.Bytes(), fmt.Errorf("git %s: %s", args[0], msg)
	}
	return stdout.Bytes(), nil
}

// worktreeRoot returns the real path of dir when dir is the top of a git
// worktree. A directory inside a worktree is refused: the swap would then
// work on files the caller did not mean.
func worktreeRoot(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	out, err := git(real, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	top, err := filepath.EvalSymlinks(strings.TrimRight(string(out), "\n"))
	if err != nil {
		return "", err
	}
	if top != real {
		return "", fmt.Errorf("%s is not the top of its worktree (that is %s)", dir, top)
	}
	return real, nil
}

// resolveCommit returns the full hash of the commit that rev names.
func resolveCommit(root, rev string) (string, error) {
	out, err := git(root, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func isAncestor(root, base, head string) bool {
	_, err := git(root, "merge-base", "--is-ancestor", base, head)
	return err == nil
}

// trackedChanges lists what differs from the checked-out commit among
// tracked files, in the index or on disk. Empty means a clean checkout.
func trackedChanges(root string) (string, error) {
	out, err := git(root, "status", "--porcelain", "--untracked-files=no")
	return strings.TrimRight(string(out), "\n"), err
}

// change is one file that differs between base and head.
type change struct {
	path    string
	status  byte // A, M, D or T
	oldMode string
	newMode string
}

const (
	modeLink      = "120000"
	modeSubmodule = "160000"
	modeExec      = "100755"
)

// changedFiles lists the files that differ between two commits. A rename is
// reported as a deleted file and a new file.
func changedFiles(root, base, head string) ([]change, error) {
	out, err := git(root, "diff-tree", "-r", "--raw", "-z", "--no-renames", "--no-abbrev", base, head)
	if err != nil {
		return nil, err
	}
	fields := strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
	if len(fields) == 1 && fields[0] == "" {
		return nil, nil
	}
	if len(fields)%2 != 0 {
		return nil, errors.New("git diff-tree: unexpected output")
	}
	var changes []change
	for i := 0; i < len(fields); i += 2 {
		meta := strings.Fields(strings.TrimPrefix(fields[i], ":"))
		if len(meta) != 5 || len(meta[4]) == 0 {
			return nil, errors.New("git diff-tree: unexpected output")
		}
		changes = append(changes, change{
			path:    fields[i+1],
			status:  meta[4][0],
			oldMode: meta[0],
			newMode: meta[1],
		})
	}
	return changes, nil
}

// contentAt returns a file's content at a commit, in the form git would
// check it out: end-of-line conversion and filters applied.
func contentAt(root, commit, path string) ([]byte, error) {
	return git(root, "cat-file", "--filters", commit+":"+path)
}

// restoreTracked makes every tracked file, and the index, equal to the head
// again. It does nothing when they already are.
func restoreTracked(root, head string) error {
	current, err := git(root, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(current)) != head {
		return errors.New("a command moved the worktree to another commit")
	}
	dirty, err := trackedChanges(root)
	if err != nil {
		return err
	}
	if dirty == "" {
		return nil
	}
	if _, err := git(root, "checkout", "--force", head, "--", "."); err != nil {
		return err
	}
	dirty, err = trackedChanges(root)
	if err != nil {
		return err
	}
	if dirty != "" {
		return fmt.Errorf("tracked files still differ from the head:\n%s", dirty)
	}
	return nil
}

// within reports whether path is root or lies under it. Both are real paths.
func within(root, path string) bool {
	return path == root || strings.HasPrefix(path, root+string(os.PathSeparator))
}

func execLookGit() (string, error) {
	return exec.LookPath("git")
}
