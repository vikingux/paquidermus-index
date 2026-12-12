// Package atomicfs writes files crash-safely: the target is either fully old
// or fully new, never truncated. Write to a temp file in the same directory,
// fsync it, keep the existing mode, rename it over the target, then fsync the
// parent directory. Own code; no dependency.
package atomicfs

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// TempPrefix marks temp files created by this package.
const TempPrefix = ".pq-atomic-"

// WriteFile atomically replaces name with data. If name exists its permission
// bits are kept; otherwise perm is used. Temp files are removed on error.
func WriteFile(name string, data []byte, perm os.FileMode) error {
	if st, err := os.Stat(name); err == nil {
		if !st.Mode().IsRegular() {
			return &os.PathError{Op: "atomicfs", Path: name, Err: errors.New("not a regular file")}
		}
		perm = st.Mode().Perm()
	}
	dir := filepath.Dir(name)
	f, err := os.CreateTemp(dir, TempPrefix+"*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Chmod(perm); err != nil { // CreateTemp uses 0600; umask ignored on chmod
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := rename(tmp, name); err != nil {
		return err
	}
	ok = true
	syncDir(dir)
	return nil
}

// Rename moves oldpath to newpath and fsyncs the destination directory. It
// is the last step for callers that stage their own temp file; on Windows a
// locked target is retried briefly.
func Rename(oldpath, newpath string) error {
	if err := rename(oldpath, newpath); err != nil {
		return err
	}
	syncDir(filepath.Dir(newpath))
	return nil
}

// syncDir makes the rename durable. Windows cannot open a directory for
// sync; errors elsewhere (e.g. some network filesystems) are ignored because
// the data is already in place.
func syncDir(dir string) {
	if runtime.GOOS == "windows" {
		return
	}
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	d.Sync()
	d.Close()
}
