package checker

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// cmdResult is how one run of a test command ended.
type cmdResult struct {
	status      *int // nil when the command was ended by a signal
	tail        string
	interrupted bool // the tool itself was told to stop
}

// How a run of a command counts.
const (
	ranPassed      = "passed"
	ranFailed      = "failed"
	ranNotRunnable = "not_runnable"
	ranKilled      = "killed"
)

func (r cmdResult) outcome() string {
	switch {
	case r.status == nil || *r.status >= 128:
		return ranKilled
	case *r.status == 126 || *r.status == 127:
		return ranNotRunnable
	case *r.status == 0:
		return ranPassed
	default:
		return ranFailed
	}
}

// runCommand runs a command with sh -c in dir and waits for it. An argument
// that is not empty is handed to the shell beside the command, as $1, and is
// never part of what the shell reads as code. The command reads nothing from
// the terminal. What it prints is kept only as its last
// lines. When ctx ends, the command and everything it started is stopped.
func runCommand(ctx context.Context, dir, command, argument string) (cmdResult, error) {
	var res cmdResult
	out, err := os.CreateTemp("", "eulerchecker-output-*")
	if err != nil {
		return res, err
	}
	defer os.Remove(out.Name())
	defer out.Close()

	cmd := exec.Command("sh", "-c", command)
	if argument != "" {
		cmd.Args = append(cmd.Args, "sh", argument) // $0 and $1
	}
	cmd.Dir = dir
	cmd.Stdout = out
	cmd.Stderr = out
	// A process group of its own, so that stopping reaches what it started.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return res, err
	}
	done := make(chan struct{})
	go func() {
		cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		res.interrupted = true
		syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			<-done
		}
	}
	if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); !ok || !ws.Signaled() {
		code := cmd.ProcessState.ExitCode()
		res.status = &code
	}
	res.tail = lastLines(out, 20)
	return res, nil
}

// lastLines returns up to n of the last lines written to f.
func lastLines(f *os.File, n int) string {
	const window = 8 << 10
	info, err := f.Stat()
	if err != nil {
		return ""
	}
	start := max(info.Size()-window, 0)
	buf := make([]byte, info.Size()-start)
	if _, err := f.ReadAt(buf, start); err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(buf), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// lockWorktree takes this worktree's turn. The turn belongs to the process
// and ends with it, however it ends. ok is false when another run holds it.
func lockWorktree(gitDir string) (ok bool, err error) {
	f, err := os.OpenFile(gitDir+"/eulerchecker.lock", os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return false, err
	}
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == syscall.EWOULDBLOCK {
		f.Close()
		return false, nil
	}
	if err != nil {
		f.Close()
		return false, err
	}
	heldLock = f // kept open for the life of the process
	return true, nil
}

var heldLock *os.File
