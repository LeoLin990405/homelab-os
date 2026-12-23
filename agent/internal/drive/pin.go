package drive

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// ErrPathChanged means a checked path was replaced before it could be opened.
var ErrPathChanged = errors.New("path changed after validation")

// openVerified walks from base to dir one component at a time and refuses symlinks, so
// the returned handle is the directory that was validated even if another writer of the
// share swaps a component in between.
func openVerified(base, dir string) (*os.Root, error) {
	rel, err := filepath.Rel(base, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return nil, ErrPathChanged
	}
	cur, err := os.OpenRoot(base)
	if err != nil || rel == "." {
		return cur, err
	}
	for _, seg := range strings.Split(rel, string(os.PathSeparator)) {
		next, err := openVerifiedChild(cur, seg)
		_ = cur.Close()
		if err != nil {
			return nil, err
		}
		cur = next
	}
	return cur, nil
}

func openVerifiedChild(parent *os.Root, name string) (*os.Root, error) {
	want, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !want.IsDir() {
		return nil, ErrPathChanged
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	if got, err := child.Stat("."); err != nil || !os.SameFile(want, got) {
		_ = child.Close()
		return nil, ErrPathChanged
	}
	return child, nil
}

// OpenFile opens a validated regular file for reading.
func OpenFile(base, target string) (*os.File, error) {
	dir, err := openVerified(base, filepath.Dir(target))
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	name := filepath.Base(target)
	want, err := dir.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !want.Mode().IsRegular() {
		return nil, ErrPathChanged
	}
	// O_NONBLOCK keeps a FIFO swapped in at this moment from blocking the request.
	f, err := dir.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	if got, err := f.Stat(); err != nil || !os.SameFile(want, got) {
		_ = f.Close()
		return nil, ErrPathChanged
	}
	return f, nil
}

// OpenDir opens a validated directory for listing.
func OpenDir(base, dir string) (*os.File, error) {
	root, err := openVerified(base, dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Open(".")
}

// PinDir returns a path that keeps naming the validated directory until release is
// called. On Linux it goes through the open descriptor. Other systems, used only for
// development, get the plain path.
func PinDir(base, dir string) (pinned string, release func(), err error) {
	f, err := OpenDir(base, dir)
	if err != nil {
		return "", nil, err
	}
	pinned = fmt.Sprintf("/proc/self/fd/%d", f.Fd())
	if _, err := os.Stat(pinned); err != nil {
		pinned = dir
	}
	return pinned, func() { _ = f.Close() }, nil
}
