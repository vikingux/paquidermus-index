//go:build !windows

package atomicfs

import "os"

func rename(oldpath, newpath string) error { return os.Rename(oldpath, newpath) }
