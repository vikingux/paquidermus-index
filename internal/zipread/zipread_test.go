package zipread

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"errors"
	"hash/crc32"
	"io/fs"
	"strings"
	"testing"
)

type ent struct {
	name string
	data []byte
	mode fs.FileMode
}

func hacer(t *testing.T, es ...ent) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range es {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(e.data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func todo(b []byte, lim Limits) (map[string]string, []Rejected, error) {
	got := map[string]string{}
	rej, err := Bytes(b, lim, nil, func(e Entry) error { got[e.Name] = string(e.Data); return nil })
	return got, rej, err
}

func razones(rej []Rejected) string {
	var s []string
	for _, r := range rej {
		s = append(s, r.Name+"="+r.Reason)
	}
	return strings.Join(s, "; ")
}

func TestOK(t *testing.T) {
	b := hacer(t, ent{"docs/", nil, fs.ModeDir | 0o755}, ent{"docs/a.lnd", []byte("@nota a\n@@\n"), 0}, ent{"b.txt", []byte("hola"), 0})
	got, rej, err := todo(b, Limits{})
	if err != nil || len(rej) != 0 || got["docs/a.lnd"] != "@nota a\n@@\n" || got["b.txt"] != "hola" || len(got) != 2 {
		t.Fatalf("got %v rej %v err %v", got, rej, err)
	}
	if a, i, ok := Partir("x/y.zip" + Sep + "docs/a.lnd"); !ok || a != "x/y.zip" || i != "docs/a.lnd" {
		t.Fatal(a, i, ok)
	}
}

func TestTraversalSymlinkNested(t *testing.T) {
	b := hacer(t,
		ent{"../fuera.lnd", []byte("x"), 0},
		ent{"a/../../fuera.lnd", []byte("x"), 0},
		ent{"/etc/abs.lnd", []byte("x"), 0},
		ent{`a\b.lnd`, []byte("x"), 0},
		ent{"C:/win.lnd", []byte("x"), 0},
		ent{"link.lnd", []byte("/etc/passwd"), fs.ModeSymlink | 0o777},
		ent{"inner/otro.zip", hacer(t, ent{"z.lnd", []byte("x"), 0}), 0},
		ent{"bien.lnd", []byte("ok"), 0},
	)
	got, rej, err := todo(b, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["bien.lnd"] != "ok" {
		t.Fatalf("only bien.lnd may pass: %v", got)
	}
	r := razones(rej)
	for _, w := range []string{"../fuera.lnd=path traversal", "a/../../fuera.lnd=path traversal", "/etc/abs.lnd=absolute path", `a\b.lnd=backslash`, "C:/win.lnd=absolute path", "link.lnd=symlink", "inner/otro.zip=nested archive"} {
		if !strings.Contains(r, w) {
			t.Errorf("missing %q in %s", w, r)
		}
	}
}

func TestTooManyEntries(t *testing.T) {
	var es []ent
	for i := 0; i < 12; i++ {
		es = append(es, ent{strings.Repeat("a", i+1) + ".lnd", []byte("x"), 0})
	}
	_, _, err := todo(hacer(t, es...), Limits{MaxEntries: 10})
	if !errors.Is(err, ErrLimit) {
		t.Fatalf("want ErrLimit, got %v", err)
	}
	if _, _, err := todo(hacer(t, es...), Limits{MaxEntries: 12}); err != nil {
		t.Fatal(err)
	}
}

func TestBombRatio(t *testing.T) {
	ceros := make([]byte, 8<<20) // ~8 KiB compressed: ratio ~1000
	got, rej, err := todo(hacer(t, ent{"bomba.lnd", ceros, 0}, ent{"bien.lnd", []byte("ok"), 0}), Limits{})
	if err != nil || len(got) != 1 || !strings.Contains(razones(rej), "bomba.lnd=compression ratio") {
		t.Fatalf("got %d rej %v err %v", len(got), rej, err)
	}
	// the same entry passes with a permissive ratio, and the per-entry limit still applies
	if got, _, _ := todo(hacer(t, ent{"bomba.lnd", ceros, 0}), Limits{MaxRatio: 1 << 20}); len(got) != 1 {
		t.Fatal("ratio limit not configurable")
	}
	if _, rej, _ := todo(hacer(t, ent{"bomba.lnd", ceros, 0}), Limits{MaxRatio: 1 << 20, MaxEntry: 1 << 20}); !strings.Contains(razones(rej), "over 1048576") {
		t.Fatalf("per-entry limit: %v", rej)
	}
}

// A header that lies about the size: the limit is enforced on bytes really decompressed.
func TestBombLyingHeader(t *testing.T) {
	ceros := make([]byte, 4<<20)
	var comp bytes.Buffer
	fw, _ := flate.NewWriter(&comp, flate.BestCompression)
	fw.Write(ceros)
	fw.Close()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.CreateRaw(&zip.FileHeader{Name: "miente.lnd", Method: zip.Deflate, CRC32: crc32.ChecksumIEEE(ceros), CompressedSize64: uint64(comp.Len()), UncompressedSize64: 10})
	if err != nil {
		t.Fatal(err)
	}
	w.Write(comp.Bytes())
	zw.Close()
	got, rej, err := todo(buf.Bytes(), Limits{MaxRatio: 1 << 30, MaxEntry: 1 << 20})
	if err != nil || len(got) != 0 || len(rej) != 1 {
		t.Fatalf("got %v rej %v err %v", got, rej, err)
	}
}

func TestTotalLimit(t *testing.T) {
	var es []ent
	for i := 0; i < 5; i++ {
		es = append(es, ent{strings.Repeat("b", i+1) + ".txt", bytes.Repeat([]byte("abcdefgh"), 64<<10), 0}) // 512 KiB each
	}
	got, _, err := todo(hacer(t, es...), Limits{MaxTotal: 1200 << 10, MaxRatio: 1 << 20})
	if !errors.Is(err, ErrLimit) || len(got) != 2 {
		t.Fatalf("want 2 entries then ErrLimit, got %d, %v", len(got), err)
	}
}

func TestArchiveSize(t *testing.T) {
	b := hacer(t, ent{"a.lnd", []byte("x"), 0})
	if _, _, err := todo(b, Limits{MaxArchive: 10}); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	if _, _, err := todo([]byte("not a zip"), Limits{}); err == nil {
		t.Fatal("garbage accepted")
	}
}
