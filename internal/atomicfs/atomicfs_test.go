package atomicfs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), TempPrefix) {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestWriteFileCreateReplaceAndMode(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.lnd")
	if err := WriteFile(p, []byte("one"), 0o640); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o640 {
		t.Fatalf("new file mode = %o, want 640", st.Mode().Perm())
	}
	if err := os.Chmod(p, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(p, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	st, _ = os.Stat(p)
	if string(b) != "two" || st.Mode().Perm() != 0o600 {
		t.Fatalf("content %q mode %o; want two and 600", b, st.Mode().Perm())
	}
	if l := leftovers(t, dir); len(l) != 0 {
		t.Fatalf("temp files left: %v", l)
	}
}

func TestWriteFileErrorLeavesNoTemp(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "a.lnd")
	os.WriteFile(p, []byte("old"), 0o644)
	os.Chmod(dir, 0o500) // cannot create temp files
	defer os.Chmod(dir, 0o700)
	if err := WriteFile(p, []byte("new"), 0o644); err == nil {
		t.Fatal("expected error")
	}
	os.Chmod(dir, 0o700)
	if b, _ := os.ReadFile(p); string(b) != "old" {
		t.Fatalf("target changed on error: %q", b)
	}
	if l := leftovers(t, dir); len(l) != 0 {
		t.Fatalf("temp files left: %v", l)
	}

	// rename fails: target is a directory, temp must be cleaned up
	d2 := filepath.Join(dir, "target")
	os.Mkdir(d2, 0o755)
	if err := WriteFile(d2, []byte("x"), 0o644); err == nil {
		t.Fatal("expected error for directory target")
	}
	if l := leftovers(t, dir); len(l) != 0 {
		t.Fatalf("temp files left after failed rename: %v", l)
	}
}

func TestReaderNeverSeesPartialFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "big.lnd")
	a := []byte(strings.Repeat("A", 1<<20) + "\n")
	b := []byte(strings.Repeat("B", 2<<20) + "\n")
	os.WriteFile(p, a, 0o644)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	bad := make(chan string, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			got, err := os.ReadFile(p)
			if err != nil {
				select {
				case bad <- err.Error():
				default:
				}
				return
			}
			if string(got) != string(a) && string(got) != string(b) {
				select {
				case bad <- fmt.Sprintf("partial read: %d bytes", len(got)):
				default:
				}
				return
			}
		}
	}()
	for i := 0; i < 40; i++ {
		next := a
		if i%2 == 0 {
			next = b
		}
		if err := WriteFile(p, next, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()
	select {
	case msg := <-bad:
		t.Fatal(msg)
	default:
	}
	if l := leftovers(t, dir); len(l) != 0 {
		t.Fatalf("temp files left: %v", l)
	}
}
