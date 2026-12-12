package digest

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paquidermus/internal/lnd"
)

func zipFile(t *testing.T, p string, files map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, c := range files {
		w, _ := zw.Create(n)
		w.Write([]byte(c))
	}
	zw.Close()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readDigest(t *testing.T, ns, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(ns, DigestDir, rel+".lnd"))
	if err != nil {
		t.Fatal(err)
	}
	if d := lnd.Parse(string(b)); len(d.Diags) != 0 {
		t.Fatalf("%s: diags %v", rel, d.Diags)
	}
	return string(b)
}

func TestOfficeFormats(t *testing.T) {
	ns := t.TempDir()
	in := filepath.Join(ns, InboxDir)
	zipFile(t, filepath.Join(in, "a.docx"), map[string]string{"word/document.xml": `<w:document xmlns:w="x"><w:body><w:p><w:r><w:t>Contract with the tapir</w:t></w:r></w:p><w:p><w:r><w:t>Second</w:t></w:r><w:r><w:tab/><w:t>paragraph</w:t></w:r></w:p></w:body></w:document>`})
	zipFile(t, filepath.Join(in, "b.xlsx"), map[string]string{
		"xl/sharedStrings.xml":     `<sst><si><t>Item</t></si><si><t>Llama wool</t></si></sst>`,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData><row><c t="s"><v>0</v></c><c><v>Qty</v></c></row><row><c t="s"><v>1</v></c><c><v>42</v></c></row></sheetData></worksheet>`})
	zipFile(t, filepath.Join(in, "c.pptx"), map[string]string{
		"ppt/slides/slide2.xml":  `<p:sld><a:p><a:r><a:t>Second slide</a:t></a:r></a:p></p:sld>`,
		"ppt/slides/slide10.xml": `<p:sld><a:p><a:r><a:t>Tenth slide</a:t></a:r></a:p></p:sld>`,
		"ppt/slides/slide1.xml":  `<p:sld><a:p><a:r><a:t>Kinkajou pitch</a:t></a:r></a:p></p:sld>`})
	zipFile(t, filepath.Join(in, "d.odt"), map[string]string{"content.xml": `<office:document-content><office:body><office:text><text:h>Title</text:h><text:p>Hello <text:span>capybara</text:span>.</text:p></office:text></office:body></office:document-content>`})
	zipFile(t, filepath.Join(in, "e.ods"), map[string]string{"content.xml": `<c><table:table><table:table-row><table:table-cell><text:p>x1</text:p></table:table-cell><table:table-cell><text:p>x2</text:p></table:table-cell></table:table-row></table:table></c>`})
	os.WriteFile(filepath.Join(in, "broken.docx"), []byte("not a zip"), 0o644)

	r, err := Run(ns, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Written) != 5 || len(r.Failed) != 1 || r.Failed[0] != "broken.docx" {
		t.Fatalf("written %v failed %v errors %v", r.Written, r.Failed, r.Errors)
	}
	for rel, want := range map[string][]string{
		"a.docx": {"Contract with the tapir", "Second\tparagraph", "digest: office"},
		"b.xlsx": {"Item\tQty", "Llama wool\t42"},
		"d.odt":  {"Hello capybara."},
		"e.ods":  {"x1\tx2"},
	} {
		src := readDigest(t, ns, rel)
		for _, w := range want {
			if !strings.Contains(src, w) {
				t.Errorf("%s: missing %q in\n%s", rel, w, src)
			}
		}
	}
	p := readDigest(t, ns, "c.pptx")
	if i, j := strings.Index(p, "Kinkajou pitch"), strings.Index(p, "Tenth slide"); i < 0 || j < i || strings.Index(p, "Second slide") > j {
		t.Fatalf("slides out of order:\n%s", p)
	}
}

func TestLedgerProvenanceAndIdempotence(t *testing.T) {
	ns := t.TempDir()
	in := filepath.Join(ns, InboxDir)
	os.MkdirAll(in, 0o755)
	orig := filepath.Join(in, "note.md")
	os.WriteFile(orig, []byte("# hi\n\nabout a tapir"), 0o444)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(orig, old, old)
	before, _ := os.Stat(orig)

	r, _ := Run(ns, Options{})
	src := readDigest(t, ns, "note.md")
	for _, k := range []string{"origen: inbox/note.md", "sha256: ", "modificado: ", "procesado: "} {
		if !strings.Contains(src, k) {
			t.Fatalf("provenance %q missing:\n%s", k, src)
		}
	}
	l := LoadState(ns)
	e := l.Files["note.md"]
	if len(r.Written) != 1 || e.State != StateProcessed || e.SHA256 == "" || e.Digest != "digest/note.md.lnd" {
		t.Fatalf("ledger: %+v result %+v", e, r)
	}
	st1, _ := os.Stat(filepath.Join(ns, DigestDir, "note.md.lnd"))

	r, _ = Run(ns, Options{})
	st2, _ := os.Stat(filepath.Join(ns, DigestDir, "note.md.lnd"))
	if len(r.Written) != 0 || r.Unchanged != 1 || !st2.ModTime().Equal(st1.ModTime()) {
		t.Fatalf("second run must not rewrite: %+v", r)
	}
	if l2 := LoadState(ns); l2.Files["note.md"] != e {
		t.Fatalf("ledger changed on an idle run: %+v vs %+v", l2.Files["note.md"], e)
	}
	after, _ := os.Stat(orig)
	b, _ := os.ReadFile(orig)
	if string(b) != "# hi\n\nabout a tapir" || !after.ModTime().Equal(before.ModTime()) || after.Mode() != before.Mode() {
		t.Fatal("original was modified")
	}

	os.Remove(orig)
	r, _ = Run(ns, Options{})
	if len(r.Removed) != 1 || len(LoadState(ns).Files) != 0 {
		t.Fatalf("deleted original must leave digest and ledger: %+v", r)
	}
}

func TestFailedBackoffAndRecovery(t *testing.T) {
	ns := t.TempDir()
	in := filepath.Join(ns, InboxDir)
	bad := filepath.Join(in, "x.docx")
	os.MkdirAll(in, 0o755)
	os.WriteFile(bad, []byte("junk"), 0o644)
	now := time.Now()
	clock := func() time.Time { return now }

	r, _ := Run(ns, Options{Now: clock})
	if len(r.Errors) != 1 || len(r.Failed) != 1 {
		t.Fatalf("first run: %+v", r)
	}
	now = now.Add(time.Minute)
	r, _ = Run(ns, Options{Now: clock})
	if len(r.Errors) != 0 || len(r.Failed) != 1 || LoadState(ns).Files["x.docx"].Attempts != 1 {
		t.Fatalf("same content within the backoff must not retry: %+v", r)
	}
	now = now.Add(RetryAfter)
	r, _ = Run(ns, Options{Now: clock})
	if len(r.Errors) != 1 || LoadState(ns).Files["x.docx"].Attempts != 2 {
		t.Fatalf("retry after the backoff: %+v", r)
	}
	zipFile(t, bad, map[string]string{"word/document.xml": `<d><p><t>fixed now</t></p></d>`})
	r, _ = Run(ns, Options{Now: clock})
	if len(r.Failed) != 0 || len(r.Written) != 1 || LoadState(ns).Files["x.docx"].State != StateProcessed {
		t.Fatalf("a changed original is retried at once: %+v", r)
	}
}

func TestAgentFoldersAndMinAge(t *testing.T) {
	ns := t.TempDir()
	for _, f := range []string{"alice/a.txt", "bob/b.txt", "top.txt"} {
		p := filepath.Join(ns, InboxDir, f)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("text of "+f), 0o644)
	}
	if _, err := Run(ns, Options{}); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(ns, InboxDir, "bob/b.txt"))
	os.WriteFile(filepath.Join(ns, InboxDir, "alice/new.txt"), []byte("new"), 0o644)

	r, err := Run(ns, Options{Agent: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Written) != 1 || r.Written[0] != "digest/alice/new.txt.lnd" || len(r.Removed) != 0 {
		t.Fatalf("an agent run must stay in its folder: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(ns, DigestDir, "bob/b.txt.lnd")); err != nil {
		t.Fatal("bob's digest was touched by alice's run")
	}
	if _, ok := LoadState(ns).Files["bob/b.txt"]; !ok {
		t.Fatal("bob's ledger entry was dropped by alice's run")
	}
	if _, err := Run(ns, Options{Agent: "../x"}); err == nil {
		t.Fatal("agent path escape accepted")
	}

	old := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(ns, InboxDir, "alice/a.txt"), old, old)
	os.Chtimes(filepath.Join(ns, InboxDir, "alice/new.txt"), old, old)
	os.WriteFile(filepath.Join(ns, InboxDir, "alice/wip.txt"), []byte("still copying"), 0o644)
	r, _ = Run(ns, Options{Agent: "alice", MinAge: time.Minute})
	if len(r.Pending) != 1 || r.Pending[0] != "alice/wip.txt" {
		t.Fatalf("recent file must wait: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(ns, DigestDir, "alice/wip.txt.lnd")); err == nil {
		t.Fatal("half-written file was digested")
	}
}
