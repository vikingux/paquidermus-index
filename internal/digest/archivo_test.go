package digest

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paquidermus/internal/lnd"
	"paquidermus/internal/zipread"
)

func zipBytes(t *testing.T, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, c := range files {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(c))
	}
	zw.Close()
	return buf.String()
}

func TestDigestZip(t *testing.T) {
	ns := t.TempDir()
	docx := zipBytes(t, map[string]string{"word/document.xml": `<w:document xmlns:w="x"><w:body><w:p><w:r><w:t>Contract with the okapi</w:t></w:r></w:p></w:body></w:document>`})
	bombDocx := zipBytes(t, map[string]string{"word/document.xml": "<w:t>" + strings.Repeat("a", 4<<20) + "</w:t>"})
	zipFile(t, filepath.Join(ns, InboxDir, "lote.zip"), map[string]string{
		"notas/a.txt":      "The quokka shipment arrived.",
		"contrato.docx":    docx,
		"bomba.docx":       bombDocx,
		"datos.csv":        "a,b\n1,2\n",
		"../fuera.txt":     "escaped",
		"otro/interno.zip": zipBytes(t, map[string]string{"x.txt": "deep"}),
		".oculto/s.txt":    "hidden capybara",
		"__MACOSX/._a.txt": "junk",
		"tmp/borrador.tmp": "skipped by rule",
		"z.bin":            "\x00\x01binary",
	})
	r, err := Run(ns, Options{ChunkChars: 500})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Written) != 1 || len(r.Errors) != 0 {
		t.Fatalf("written %v errors %v", r.Written, r.Errors)
	}
	src := readDigest(t, ns, "lote.zip")
	for _, want := range []string{"origen: inbox/lote.zip!/notas/a.txt", "quokka", "okapi", "digest: office", "origen: inbox/lote.zip!/datos.csv", "../fuera.txt: path traversal", "otro/interno.zip: nested archive", "digest: archive", "bomba.docx", "office text not extracted"} {
		if !strings.Contains(src, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, no := range []string{"capybara", "escaped", "junk", "deep", "skipped by rule"} {
		if strings.Contains(src, no) {
			t.Errorf("must not contain %q", no)
		}
	}
	d := lnd.Parse(src)
	ids := map[string]bool{}
	for _, b := range d.Bloques {
		if b.ID != "" && ids[b.ID] {
			t.Errorf("duplicate id %s", b.ID)
		}
		ids[b.ID] = true
	}
	// idempotent, and the limits come from Options
	if r, _ := Run(ns, Options{}); r.Unchanged != 1 {
		t.Fatalf("second run: %+v", r)
	}
	os.Remove(filepath.Join(ns, DigestDir, "lote.zip.lnd"))
	Run(ns, Options{Zip: zipread.Limits{MaxEntries: 3}})
	if src := readDigest(t, ns, "lote.zip"); !strings.Contains(src, "zip limit exceeded") || strings.Contains(src, "quokka") {
		t.Fatalf("entry limit not applied:\n%s", src)
	}
}

func TestDigestZipRoto(t *testing.T) {
	ns := t.TempDir()
	os.MkdirAll(filepath.Join(ns, InboxDir), 0o755)
	os.WriteFile(filepath.Join(ns, InboxDir, "roto.zip"), []byte("PK not really"), 0o644)
	r, _ := Run(ns, Options{})
	if len(r.Errors) != 1 || !strings.Contains(r.Errors[0], "not a readable zip") {
		t.Fatalf("%+v", r)
	}
}
