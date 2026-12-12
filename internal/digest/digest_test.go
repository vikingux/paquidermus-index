package digest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"paquidermus/internal/lnd"
)

// minimal one-page PDF with a text layer (pdftotext rebuilds the missing xref)
const tinyPDF = "%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 300 100]/Contents 4 0 R/Resources<</Font<</F1 5 0 R>>>>>>endobj\n4 0 obj<</Length 44>>stream\nBT /F1 12 Tf 20 50 Td (tapir invoice) Tj ET\nendstream endobj\n5 0 obj<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n"

func TestRunModes(t *testing.T) {
	ns := t.TempDir()
	in := filepath.Join(ns, InboxDir)
	os.MkdirAll(in, 0o755)
	long := strings.Repeat("Paragraph about llamas and their wool.\n\n", 200)
	files := map[string]string{
		"long.md":        long,
		"notes":          "plain text without extension mentions a kinkajou",
		"blob.bin":       "\x00\x01\x02binary",
		"doc.pdf":        tinyPDF,
		".hidden.txt":    "never",
		"up.txt.PARTIAL": "in progress",
	}
	for k, v := range files {
		os.WriteFile(filepath.Join(in, k), []byte(v), 0o644)
	}
	r, err := Run(ns, Options{ChunkChars: 500, Cache: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Written) != 4 {
		t.Fatalf("written: %v", r.Written)
	}
	src, _ := os.ReadFile(filepath.Join(ns, DigestDir, "long.md.lnd"))
	d := lnd.Parse(string(src))
	if len(d.Bloques) < 10 || len(d.Diags) != 0 {
		t.Fatalf("long.md: %d blocks, diags %v", len(d.Bloques), d.Diags)
	}
	for _, b := range d.Bloques[1:] {
		if n := len(strings.Join(b.Cuerpo, "\n")); n > 520 {
			t.Fatalf("chunk too big: %d", n)
		}
	}
	notes, _ := os.ReadFile(filepath.Join(ns, DigestDir, "notes.lnd"))
	if !strings.Contains(string(notes), "kinkajou") || !strings.Contains(string(notes), "digest: text") {
		t.Fatalf("sniffed text:\n%s", notes)
	}
	blob, _ := os.ReadFile(filepath.Join(ns, DigestDir, "blob.bin.lnd"))
	if !strings.Contains(string(blob), "digest: meta") {
		t.Fatalf("binary:\n%s", blob)
	}
	pdf, _ := os.ReadFile(filepath.Join(ns, DigestDir, "doc.pdf.lnd"))
	if _, err := exec.LookPath("pdftotext"); err == nil {
		if !strings.Contains(string(pdf), "tapir invoice") {
			t.Fatalf("pdf:\n%s", pdf)
		}
	} else if !strings.Contains(string(pdf), "pdftotext is not installed") {
		t.Fatalf("pdf without poppler:\n%s", pdf)
	}
	// second run: nothing to do
	r, _ = Run(ns, Options{ChunkChars: 500})
	if r.Changed() || r.Unchanged != 4 {
		t.Fatalf("idempotent: %+v", r)
	}
	// namespace override: .bin as text
	os.MkdirAll(filepath.Join(ns, ".paquidermus"), 0o755)
	os.WriteFile(filepath.Join(ns, ".paquidermus", "digest-tipos.lnd"), []byte("# o\n\n@nota x\nmode: skip\npattern: *.bin\n@@\n"), 0o644)
	r, _ = Run(ns, Options{})
	if len(r.Removed) != 1 || r.Removed[0] != "digest/blob.bin.lnd" {
		t.Fatalf("override: %+v", r)
	}
}
