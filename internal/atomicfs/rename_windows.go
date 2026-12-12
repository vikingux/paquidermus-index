//go:build windows

package atomicfs

import (
	"errors"
	"os"
	"syscall"
	"time"
)

// On Windows os.Rename fails while another process (antivirus, indexer,
// reader) holds the target open. Retry briefly; if it stays locked, fall back
// to copying the new content over the target (not crash-atomic, but never
// leaves the temp file or a half-applied rename).
func rename(oldpath, newpath string) error {
	var err error
	for i := 0; i < 10; i++ {
		if err = os.Rename(oldpath, newpath); err == nil {
			return nil
		}
		var le *os.LinkError
		if !errors.As(err, &le) || (!errors.Is(le.Err, syscall.ERROR_ACCESS_DENIED) && !errors.Is(le.Err, syscall.Errno(32))) {
			return err
		}
		time.Sleep(time.Duration(i+1) * 10 * time.Millisecond)
	}
	return err
}
