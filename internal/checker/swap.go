package checker

import (
	"bytes"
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

// snapshot holds, inside the worktree's git directory, everything needed to
// swap the implementation files and to put them back: a copy of each file as
// it is at head, a copy of its base content, and a manifest. It is complete
// on disk before the first file is swapped, so that a later run can undo the
// swap of a run that was killed.
type snapshot struct {
	root string
	dir  string

	Base    string       `json:"base"`
	Head    string       `json:"head"`
	Entries []*snapEntry `json:"entries"`
}

type snapEntry struct {
	Path        string      `json:"path"`
	Swap        string      `json:"swap"`
	HeadFile    string      `json:"head_file,omitempty"` // the copy of the file at head
	BaseFile    string      `json:"base_file,omitempty"` // the content the swap writes
	Perm        os.FileMode `json:"perm"`
	BaseExec    bool        `json:"base_exec"`
	CreatedDirs []string    `json:"created_dirs,omitempty"` // deepest first, from the root

	swapped bool
}

const manifestName = "manifest.json"

var errNoManifest = errors.New("no manifest")

func snapshotDir(gitDir string) string {
	return filepath.Join(gitDir, "eulerchecker-snapshot")
}

func (s *snapshot) full(rel string) string {
	return filepath.Join(s.root, filepath.FromSlash(rel))
}

// takeSnapshot saves what the swap and the restore need. Nothing in the
// worktree is touched.
func takeSnapshot(root, gitDir, base, head string, impl []implFile) (*snapshot, error) {
	s := &snapshot{root: root, dir: snapshotDir(gitDir), Base: base, Head: head}
	if err := os.Mkdir(s.dir, 0o700); err != nil {
		return nil, err
	}
	for i, f := range impl {
		e := &snapEntry{Path: f.Path, Swap: f.Swap, BaseExec: f.baseExec}
		if f.Swap != swapRecreated {
			info, err := os.Lstat(s.full(f.Path))
			if err != nil {
				return s, err
			}
			if !info.Mode().IsRegular() {
				return s, fmt.Errorf("%s is not a regular file", f.Path)
			}
			content, err := os.ReadFile(s.full(f.Path))
			if err != nil {
				return s, err
			}
			e.HeadFile = fmt.Sprintf("%d.head", i)
			e.Perm = info.Mode().Perm()
			if err := writeSynced(filepath.Join(s.dir, e.HeadFile), content); err != nil {
				return s, err
			}
		}
		if f.Swap != swapRemoved {
			content, err := contentAt(root, base, f.Path)
			if err != nil {
				return s, err
			}
			e.BaseFile = fmt.Sprintf("%d.base", i)
			if err := writeSynced(filepath.Join(s.dir, e.BaseFile), content); err != nil {
				return s, err
			}
		}
		if f.Swap == swapRecreated {
			// The directories the file needs and that are not there.
			for dir := filepath.Dir(s.full(f.Path)); dir != root; dir = filepath.Dir(dir) {
				if _, err := os.Lstat(dir); err == nil {
					break
				}
				rel, err := filepath.Rel(root, dir)
				if err != nil {
					return s, err
				}
				e.CreatedDirs = append(e.CreatedDirs, filepath.ToSlash(rel))
			}
		}
		s.Entries = append(s.Entries, e)
	}
	manifest, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return s, err
	}
	// Written under another name and renamed, so that a manifest that is
	// there is always whole.
	tmp := filepath.Join(s.dir, manifestName+".tmp")
	if err := writeSynced(tmp, manifest); err != nil {
		return s, err
	}
	return s, os.Rename(tmp, filepath.Join(s.dir, manifestName))
}

// loadSnapshot reads the saved copies an earlier run left behind. It
// returns errNoManifest when that run was killed before it swapped anything.
func loadSnapshot(root, gitDir string) (*snapshot, error) {
	s := &snapshot{root: root, dir: snapshotDir(gitDir)}
	manifest, err := os.ReadFile(filepath.Join(s.dir, manifestName))
	if errors.Is(err, os.ErrNotExist) {
		return s, errNoManifest
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(manifest, s); err != nil {
		return s, fmt.Errorf("%s: %w", manifestName, err)
	}
	return s, nil
}

func (s *snapshot) saved(name string) ([]byte, error) {
	return os.ReadFile(filepath.Join(s.dir, filepath.Base(name)))
}

// swap puts every implementation file into its base state.
func (s *snapshot) swap() error {
	for _, e := range s.Entries {
		full := s.full(e.Path)
		switch e.Swap {
		case swapReverted:
			content, err := s.saved(e.BaseFile)
			if err != nil {
				return err
			}
			perm := e.Perm &^ 0o111
			if e.BaseExec {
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
			content, err := s.saved(e.BaseFile)
			if err != nil {
				return err
			}
			for i := len(e.CreatedDirs) - 1; i >= 0; i-- {
				if err := os.Mkdir(s.full(e.CreatedDirs[i]), 0o755); err != nil {
					return err
				}
			}
			perm := os.FileMode(0o644)
			if e.BaseExec {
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

// restore puts back every file this run swapped, with its content and its
// permission bits. It goes on after a failure and reports all of them.
func (s *snapshot) restore() error {
	var errs []error
	for _, e := range s.Entries {
		if e.Swap == swapRecreated {
			if e.swapped {
				if err := os.Remove(s.full(e.Path)); err != nil && !errors.Is(err, os.ErrNotExist) {
					errs = append(errs, err)
					continue
				}
			}
			s.removeCreatedDirs(e)
			e.swapped = false
			continue
		}
		if !e.swapped {
			continue
		}
		if err := s.putHeadFileBack(e); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Path, err))
			continue
		}
		e.swapped = false
	}
	return errors.Join(errs...)
}

func (s *snapshot) putHeadFileBack(e *snapEntry) error {
	content, err := s.saved(e.HeadFile)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.full(e.Path)), 0o755); err != nil {
		return err
	}
	return replaceFile(s.full(e.Path), content, e.Perm)
}

func (s *snapshot) removeCreatedDirs(e *snapEntry) {
	for _, dir := range e.CreatedDirs {
		os.Remove(s.full(dir)) // only succeeds when empty
	}
}

// recoverKilled undoes the swap of an earlier run that was killed before it
// could. Each file is judged by what is on disk now: a file still in the
// state the swap gave it is put back; a file already as it was at head is
// fine; any other file has changed since and is left alone. It returns the
// paths it left alone.
func (s *snapshot) recoverKilled() (changed []string, err error) {
	var errs []error
	for _, e := range s.Entries {
		err = nil
		full := s.full(e.Path)
		info, statErr := os.Lstat(full)
		absent := errors.Is(statErr, os.ErrNotExist)
		var current []byte
		if statErr == nil && info.Mode().IsRegular() {
			if current, err = os.ReadFile(full); err != nil {
				errs = append(errs, err)
				continue
			}
		} else if !absent {
			changed = append(changed, e.Path) // a directory, a link, or unreadable
			continue
		}

		var headContent, baseContent []byte
		if e.HeadFile != "" {
			if headContent, err = s.saved(e.HeadFile); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		if e.BaseFile != "" {
			if baseContent, err = s.saved(e.BaseFile); err != nil {
				errs = append(errs, err)
				continue
			}
		}

		switch e.Swap {
		case swapReverted, swapRemoved:
			switch {
			case !absent && bytes.Equal(current, headContent):
				if info.Mode().Perm() != e.Perm {
					err = os.Chmod(full, e.Perm)
				}
			case absent && e.Swap == swapRemoved,
				!absent && e.Swap == swapReverted && bytes.Equal(current, baseContent):
				err = s.putHeadFileBack(e)
			default:
				changed = append(changed, e.Path)
			}
		case swapRecreated:
			switch {
			case absent:
				s.removeCreatedDirs(e)
			case bytes.Equal(current, baseContent):
				if err = os.Remove(full); err == nil {
					s.removeCreatedDirs(e)
				}
			default:
				changed = append(changed, e.Path)
			}
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Path, err))
		}
	}
	return changed, errors.Join(errs...)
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

func writeSynced(path string, content []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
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
