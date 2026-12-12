package indice

// .zip archives in the workspace (C5): the .lnd files inside are indexed read-only under a
// stable virtual path «dir/a.zip!/inner/x.lnd», read in memory under zipread's limits; nothing
// is extracted. Memory Defense and the hidden filter apply to inner content as to any file
// (insertarArchivo). Config: «zip: no» turns it off; zip_max_* tune the limits.

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"paquidermus/internal/zipread"
)

// infoInterna: the archive's stat (mtime) with the inner file's size.
type infoInterna struct {
	os.FileInfo
	n int64
}

func (i infoInterna) Size() int64 { return i.n }

// EsVirtual: the path names a file inside an archive.
func EsVirtual(ruta string) bool { return strings.Contains(ruta, zipread.Sep) }

// LeerFuente reads an indexed source: a file on disk, or an entry of an archive (virtual path).
func (w *Workspace) LeerFuente(ruta string) ([]byte, error) {
	if a, in, ok := zipread.Partir(ruta); ok {
		return zipread.Leer(filepath.Join(w.Raiz, filepath.FromSlash(a)), in, w.ZipLim)
	}
	return os.ReadFile(filepath.Join(w.Raiz, filepath.FromSlash(ruta)))
}

// StatFuente: the stat of the file on disk that holds ruta (the archive for a virtual path).
func (w *Workspace) StatFuente(ruta string) (os.FileInfo, error) {
	if a, _, ok := zipread.Partir(ruta); ok {
		ruta = a
	}
	return os.Stat(filepath.Join(w.Raiz, filepath.FromSlash(ruta)))
}

// internoVisible: inner names that are indexed — .lnd by extension, no hidden segment
// («.x», «__MACOSX»), not ignored by name or by the path it would have unpacked next to it.
func (w *Workspace) internoVisible(zrel, in string) bool {
	for _, s := range strings.Split(in, "/") {
		if strings.HasPrefix(s, ".") || s == "__MACOSX" {
			return false
		}
	}
	nombre := path.Base(in)
	if !w.esLND(nombre) || w.ignorado(in, nombre) {
		return false
	}
	return !w.ignorado(path.Join(path.Dir(zrel), in), nombre)
}

func (w *Workspace) scanZip(tx *sql.Tx, z string, forzar bool, prev map[string]infoArchivo, vistos map[string]bool, r *Resumen, indexar func(string, []byte, os.FileInfo) error, ahoraFS time.Time) error {
	st, err := os.Stat(filepath.Join(w.Raiz, filepath.FromSlash(z)))
	if err != nil {
		r.Avisos = append(r.Avisos, Warning{File: z, Code: "unreadable", Message: err.Error()})
		return nil
	}
	clave := "zip:" + z
	firma := fmt.Sprintf("%d|%d", st.Size(), mtimeGuardado(st, ahoraFS))
	var antes string
	tx.QueryRow("SELECT v FROM meta WHERE k=?", clave).Scan(&antes)
	pre := z + zipread.Sep
	if !forzar && antes == firma && mtimeGuardado(st, ahoraFS) != 0 {
		for ruta := range prev {
			if strings.HasPrefix(ruta, pre) {
				vistos[ruta] = true
				r.Archivos++
				r.SinCambios++
			}
		}
		return nil
	}
	rej, err := zipread.Open(filepath.Join(w.Raiz, filepath.FromSlash(z)), w.ZipLim, func(in string) bool { return w.internoVisible(z, in) }, func(e zipread.Entry) error {
		v := pre + e.Name
		vistos[v] = true
		r.Archivos++
		return indexar(v, e.Data, infoInterna{st, int64(len(e.Data))})
	})
	for _, x := range rej {
		r.Avisos = append(r.Avisos, Warning{File: pre + x.Name, Code: "zip-entry-rejected", Message: x.Reason})
	}
	if err != nil {
		var limite bool = errors.Is(err, zipread.ErrLimit)
		if !limite && !strings.HasPrefix(err.Error(), "not a readable zip") && !os.IsNotExist(err) {
			return err // an index error from indexar
		}
		r.Avisos = append(r.Avisos, Warning{File: z, Code: "zip-rejected", Message: err.Error()})
	}
	_, err = tx.Exec("INSERT INTO meta(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v", clave, firma)
	return err
}

// tamConfig: «12345», «64KiB», «32MiB», «1GiB».
func tamConfig(v string) (int64, bool) {
	v = strings.TrimSpace(v)
	mult := int64(1)
	for suf, m := range map[string]int64{"KiB": 1 << 10, "MiB": 1 << 20, "GiB": 1 << 30} {
		if strings.HasSuffix(v, suf) {
			v, mult = strings.TrimSpace(strings.TrimSuffix(v, suf)), m
		}
	}
	n, err := strconv.ParseInt(v, 10, 64)
	return n * mult, err == nil && n > 0
}

// configZip handles the zip* keys of @config; false if k is not one of them.
func (w *Workspace) configZip(k, v string) bool {
	var dst *int64
	switch k {
	case "zip":
		w.Zip = esSi(v) || strings.TrimSpace(v) == ""
		return true
	case "zip_max_archive":
		dst = &w.ZipLim.MaxArchive
	case "zip_max_total":
		dst = &w.ZipLim.MaxTotal
	case "zip_max_entry":
		dst = &w.ZipLim.MaxEntry
	case "zip_max_ratio":
		dst = &w.ZipLim.MaxRatio
	case "zip_max_entries":
		if n, ok := tamConfig(v); ok {
			w.ZipLim.MaxEntries = int(n)
		} else {
			w.avisoConfig(fmt.Sprintf("%s %q must be a positive number; using the default", k, v))
		}
		return true
	default:
		return false
	}
	if n, ok := tamConfig(v); ok {
		*dst = n
	} else {
		w.avisoConfig(fmt.Sprintf("%s %q must be a positive size (e.g. 32MiB); using the default", k, v))
	}
	return true
}

// olvidarZips drops the stored signature of archives under sub that are gone (or no longer
// listed: ignored, zip off), so one that comes back is read again.
func olvidarZips(tx *sql.Tx, sub string, zips []string) error {
	hay := map[string]bool{}
	for _, z := range zips {
		hay["zip:"+z] = true
	}
	rows, err := tx.Query("SELECT k FROM meta WHERE k LIKE 'zip:%'")
	if err != nil {
		return err
	}
	var fuera []string
	for rows.Next() {
		var k string
		rows.Scan(&k)
		z := strings.TrimPrefix(k, "zip:")
		if !hay[k] && (sub == "." || z == sub || strings.HasPrefix(z, sub+"/")) {
			fuera = append(fuera, k)
		}
	}
	rows.Close()
	for _, k := range fuera {
		if _, err := tx.Exec("DELETE FROM meta WHERE k=?", k); err != nil {
			return err
		}
	}
	return nil
}
