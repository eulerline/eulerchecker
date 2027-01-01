package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// How a file is swapped. The names are the ones the document uses.
const (
	swapReverted  = "reverted"
	swapRemoved   = "removed"
	swapRecreated = "recreated"
)

// implFile is one implementation file of the change.
type implFile struct {
	Path string `json:"path"`
	Swap string `json:"swap"`

	baseExec bool
}

// snapshot holds the saved copies of the implementation files, inside the
// worktree's git directory, and what is needed to put them back.
type snapshot struct {
	root    string
	dir     string
	base    string
	entries []*snapEntry
}

type snapEntry struct {
	Path string      `json:"path"`
	Swap string      `json:"swap"`
	File string      `json:"file,omitempty"`
	Perm os.FileMode `json:"perm"`

	baseExec    bool
	swapped     bool
	createdDirs []string
}

func snapshotDir(gitDir string) string {
	return filepath.Join(gitDir, "eulerchecker-snapshot")
}

// takeSnapshot saves every file the swap will change or remove. Nothing in
// the worktree is touched.
func takeSnapshot(root, gitDir, base, head string, impl []implFile) (*snapshot, error) {
	s := &snapshot{root: root, dir: snapshotDir(gitDir), base: base}
	if err := os.Mkdir(s.dir, 0o700); err != nil {
		return nil, err
	}
	for i, f := range impl {
		e := &snapEntry{Path: f.Path, Swap: f.Swap, baseExec: f.baseExec}
		if f.Swap != swapRecreated {
			full := filepath.Join(root, filepath.FromSlash(f.Path))
			info, err := os.Lstat(full)
			if err != nil {
				return s, err
			}
			if !info.Mode().IsRegular() {
				return s, fmt.Errorf("%s is not a regular file", f.Path)
			}
			content, err := os.ReadFile(full)
			if err != nil {
				return s, err
			}
			e.File = fmt.Sprintf("%d", i)
			e.Perm = info.Mode().Perm()
			if err := writeSynced(filepath.Join(s.dir, e.File), content, 0o600); err != nil {
				return s, err
			}
		}
		s.entries = append(s.entries, e)
	}
	manifest, err := json.MarshalIndent(struct {
		Base    string       `json:"base"`
		Head    string       `json:"head"`
		Entries []*snapEntry `json:"entries"`
	}{base, head, s.entries}, "", "  ")
	if err != nil {
		return s, err
	}
	return s, writeSynced(filepath.Join(s.dir, "manifest.json"), manifest, 0o600)
}

// swap puts every implementation file into its base state.
func (s *snapshot) swap() error {
	for _, e := range s.entries {
		full := filepath.Join(s.root, filepath.FromSlash(e.Path))
		switch e.Swap {
		case swapReverted:
			content, err := contentAt(s.root, s.base, e.Path)
			if err != nil {
				return err
			}
			perm := e.Perm &^ 0o111
			if e.baseExec {
				perm |= (e.Perm & 0o444) >> 2
			}
			e.swapped = true
			if err := replaceFile(full, content, perm); err != nil {
				return err
			}
		case swapRemoved:
			e.swapped = true
			if err := os.Remove(full); err != nil {
				return err
			}
		case swapRecreated:
			content, err := contentAt(s.root, s.base, e.Path)
			if err != nil {
				return err
			}
			if err := s.makeParents(e); err != nil {
				return err
			}
			perm := os.FileMode(0o644)
			if e.baseExec {
				perm = 0o755
			}
			// O_EXCL: never overwrite, and never write through a link.
			f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
			if err != nil {
				return err
			}
			e.swapped = true // from here on the file is ours to remove
			_, err = f.Write(content)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// makeParents creates the directories a recreated file needs and remembers
// them, so that restore can take them away again.
func (s *snapshot) makeParents(e *snapEntry) error {
	var missing []string
	dir := filepath.Dir(filepath.Join(s.root, filepath.FromSlash(e.Path)))
	for dir != s.root {
		if _, err := os.Lstat(dir); err == nil {
			break
		}
		missing = append(missing, dir)
		dir = filepath.Dir(dir)
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := os.Mkdir(missing[i], 0o755); err != nil {
			return err
		}
		e.createdDirs = append([]string{missing[i]}, e.createdDirs...)
	}
	return nil
}

// restore puts back every file the swap touched, with its content and its
// permission bits. It goes on after a failure and reports all of them.
func (s *snapshot) restore() error {
	var errs []error
	for _, e := range s.entries {
		full := filepath.Join(s.root, filepath.FromSlash(e.Path))
		if e.Swap == swapRecreated {
			if e.swapped {
				if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) {
					errs = append(errs, err)
				}
			}
			for _, dir := range e.createdDirs {
				os.Remove(dir) // only succeeds when empty
			}
			e.swapped, e.createdDirs = false, nil
			continue
		}
		if !e.swapped {
			continue
		}
		content, err := os.ReadFile(filepath.Join(s.dir, e.File))
		if err == nil {
			err = os.MkdirAll(filepath.Dir(full), 0o755)
		}
		if err == nil {
			err = replaceFile(full, content, e.Perm)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Path, err))
			continue
		}
		e.swapped = false
	}
	return errors.Join(errs...)
}

// discard removes the saved copies. Only called when nothing is swapped.
func (s *snapshot) discard() {
	os.RemoveAll(s.dir)
}

// replaceFile puts content at path by writing a new file beside it and
// renaming that into place. The old file is never opened for writing, so
// nothing is written through a link.
func replaceFile(path string, content []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".eulerchecker-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(content)
	if err == nil {
		err = tmp.Chmod(perm)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

func writeSynced(path string, content []byte, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
