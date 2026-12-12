// Package zipread reads .zip archives in memory, for the index and the ingest inbox, with hard
// limits against zip bombs and hostile entry names. Nothing is ever extracted to disk.
//
// Policy (C5):
//   - Limits are enforced on bytes actually decompressed (counted through io.LimitReader), not
//     on the sizes declared in the headers; declared sizes only allow an early, cheaper refusal.
//   - Entries whose name is absolute, has a «..» segment, a backslash, a drive letter, a NUL or
//     is not valid UTF-8, symlinks and other non-regular entries are rejected (never resolved).
//   - Nesting depth is 0: an archive inside the archive (.zip, .jar, .7z, .rar, .tar, .gz, …) is
//     rejected, never opened. Office documents (docx, odt, …) are documents, not archives.
//   - An entry over MaxEntry, or whose expanded/compressed ratio exceeds MaxRatio, is rejected;
//     going over MaxTotal or MaxEntries rejects the rest of the archive (ErrLimit).
package zipread

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"unicode/utf8"
)

// Sep joins an archive path and an inner path into a stable virtual path: «a/b.zip!/in/x.lnd».
const Sep = "!/"

// Limits for one archive. Zero fields take the default.
type Limits struct {
	MaxArchive int64 // compressed size of the .zip itself (default 256 MiB)
	MaxTotal   int64 // decompressed bytes read from all entries (default 256 MiB)
	MaxEntry   int64 // decompressed bytes of one entry (default 32 MiB)
	MaxEntries int   // entries in the central directory, directories included (default 10000)
	MaxRatio   int64 // decompressed/compressed bytes of one entry (default 100)
}

// Defaults: safe limits for untrusted archives.
var Defaults = Limits{MaxArchive: 256 << 20, MaxTotal: 256 << 20, MaxEntry: 32 << 20, MaxEntries: 10000, MaxRatio: 100}

// ratioMin: entries smaller than this are not ratio-checked (tiny repetitive files compress well).
const ratioMin = 1 << 20

// Normal fills zero fields with the defaults.
func (l Limits) Normal() Limits {
	d := Defaults
	if l.MaxArchive > 0 {
		d.MaxArchive = l.MaxArchive
	}
	if l.MaxTotal > 0 {
		d.MaxTotal = l.MaxTotal
	}
	if l.MaxEntry > 0 {
		d.MaxEntry = l.MaxEntry
	}
	if l.MaxEntries > 0 {
		d.MaxEntries = l.MaxEntries
	}
	if l.MaxRatio > 0 {
		d.MaxRatio = l.MaxRatio
	}
	return d
}

// ErrLimit: the archive as a whole is over a limit; entries already delivered stay valid.
var ErrLimit = errors.New("zip limit exceeded")

// Rejected: an entry that was not delivered, and why.
type Rejected struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Entry: one accepted regular file. Name is clean, relative and «/»-separated.
type Entry struct {
	Name string
	Data []byte
}

// archivos: extensions of archive formats refused inside an archive (depth 0).
var archivos = map[string]bool{".zip": true, ".jar": true, ".war": true, ".apk": true, ".7z": true, ".rar": true, ".tar": true, ".tgz": true, ".gz": true, ".bz2": true, ".xz": true, ".zst": true, ".cab": true, ".iso": true}

// EsArchivo: the name is an archive format (refused when nested).
func EsArchivo(name string) bool { return archivos[strings.ToLower(path.Ext(name))] }

// NombreSeguro checks one entry name; "" means acceptable.
func NombreSeguro(n string) string {
	switch {
	case n == "":
		return "empty name"
	case !utf8.ValidString(n) || strings.ContainsRune(n, 0):
		return "invalid name"
	case strings.Contains(n, `\`):
		return "backslash in name"
	case strings.HasPrefix(n, "/") || (len(n) >= 2 && n[1] == ':'):
		return "absolute path"
	}
	for _, s := range strings.Split(strings.TrimSuffix(n, "/"), "/") {
		if s == ".." {
			return "path traversal"
		}
	}
	if path.Clean(n) != strings.TrimSuffix(n, "/") {
		return "non-canonical path"
	}
	return ""
}

// Open reads the archive at p (size-checked) and walks it.
func Open(p string, lim Limits, keep func(name string) bool, fn func(Entry) error) ([]Rejected, error) {
	lim = lim.Normal()
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() > lim.MaxArchive {
		return nil, fmt.Errorf("%w: archive is %d bytes (max %d)", ErrLimit, st.Size(), lim.MaxArchive)
	}
	return Walk(f, st.Size(), lim, keep, fn)
}

// Bytes walks an archive held in memory.
func Bytes(b []byte, lim Limits, keep func(name string) bool, fn func(Entry) error) ([]Rejected, error) {
	lim = lim.Normal()
	if int64(len(b)) > lim.MaxArchive {
		return nil, fmt.Errorf("%w: archive is %d bytes (max %d)", ErrLimit, len(b), lim.MaxArchive)
	}
	return Walk(bytes.NewReader(b), int64(len(b)), lim, keep, fn)
}

// Walk delivers to fn, in central-directory order, every regular entry that passes the checks
// and keep (nil = all; keep sees only safe names, so callers may filter on extension). An error
// from fn stops the walk and is returned.
func Walk(r io.ReaderAt, size int64, lim Limits, keep func(name string) bool, fn func(Entry) error) ([]Rejected, error) {
	lim = lim.Normal()
	zr, err := zip.NewReader(r, size)
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) { // insecure names are checked below
		return nil, fmt.Errorf("not a readable zip: %w", err)
	}
	if len(zr.File) > lim.MaxEntries {
		return nil, fmt.Errorf("%w: %d entries (max %d)", ErrLimit, len(zr.File), lim.MaxEntries)
	}
	var rej []Rejected
	var total int64
	for _, f := range zr.File {
		no := func(why string) { rej = append(rej, Rejected{f.Name, why}) }
		if why := NombreSeguro(f.Name); why != "" {
			no(why)
			continue
		}
		m := f.Mode()
		if m.IsDir() || strings.HasSuffix(f.Name, "/") {
			continue
		}
		if m&os.ModeSymlink != 0 {
			no("symlink")
			continue
		}
		if !m.IsRegular() {
			no("not a regular file")
			continue
		}
		name := path.Clean(f.Name)
		if EsArchivo(name) {
			no("nested archive (depth 0)")
			continue
		}
		if keep != nil && !keep(name) {
			continue
		}
		if f.UncompressedSize64 > uint64(lim.MaxEntry) {
			no(fmt.Sprintf("declared size %d over %d", f.UncompressedSize64, lim.MaxEntry))
			continue
		}
		// the real cap for this entry: the per-entry limit, what is left of the total, and the
		// ratio against its compressed size (entries under ratioMin are exempt from the ratio);
		// one byte over the cap is read, so going over is detected on real bytes.
		resto := lim.MaxTotal - total
		porRatio := max(max(int64(f.CompressedSize64), 1)*lim.MaxRatio, ratioMin)
		limite := min(lim.MaxEntry, resto, porRatio)
		data, err := leer(f, limite)
		total += int64(len(data)) // rejected entries spend the budget too: bounded CPU
		if err != nil {
			no("unreadable: " + err.Error())
			continue
		}
		if int64(len(data)) > limite {
			switch limite {
			case porRatio:
				no(fmt.Sprintf("compression ratio over %d (possible zip bomb)", lim.MaxRatio))
			case lim.MaxEntry:
				no(fmt.Sprintf("size over %d bytes", lim.MaxEntry))
			default:
				no("total size limit")
				return rej, fmt.Errorf("%w: more than %d decompressed bytes", ErrLimit, lim.MaxTotal)
			}
			if total > lim.MaxTotal {
				return rej, fmt.Errorf("%w: more than %d decompressed bytes", ErrLimit, lim.MaxTotal)
			}
			continue
		}
		if err := fn(Entry{name, data}); err != nil {
			return rej, err
		}
	}
	return rej, nil
}

// leer decompresses at most limite+1 bytes: the extra byte tells «over the limit».
func leer(f *zip.File, limite int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, limite+1))
}

// Partir splits a virtual path into the archive path and the inner name (ok=false: not virtual).
func Partir(v string) (archivo, interno string, ok bool) {
	return strings.Cut(v, Sep)
}

// Leer returns one entry of the archive at p, under the same limits.
func Leer(p, interno string, lim Limits) ([]byte, error) {
	var out []byte
	hallado := errors.New("found")
	_, err := Open(p, lim, func(n string) bool { return n == interno }, func(e Entry) error { out = e.Data; return hallado })
	if err == hallado {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("%s: no such entry (or rejected by the zip limits)", interno)
}
