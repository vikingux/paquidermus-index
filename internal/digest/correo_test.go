package digest

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"paquidermus/internal/lnd"
	"paquidermus/internal/zipread"
)

func validarLND(t *testing.T, src string) {
	t.Helper()
	v := os.Getenv("LND_CHECK")
	if _, err := os.Stat(v); err != nil {
		return
	}
	p := filepath.Join(t.TempDir(), "d.lnd")
	os.WriteFile(p, []byte(src), 0o644)
	if o, err := exec.Command("python3", v, "--estricto", p).CombinedOutput(); err != nil || !strings.Contains(string(o), " 0 errores") {
		t.Fatalf("--estricto: %v\n%s\n%s", err, o, src)
	}
}

func idsUnicos(t *testing.T, src string) {
	t.Helper()
	seen := map[string]bool{}
	for _, b := range lnd.Parse(src).Bloques {
		if b.ID != "" && seen[b.ID] {
			t.Errorf("duplicate id %s", b.ID)
		}
		seen[b.ID] = true
	}
}

func b64(s string) string {
	e := base64.StdEncoding.EncodeToString([]byte(s))
	var out []string
	for len(e) > 20 {
		out = append(out, e[:20])
		e = e[20:]
	}
	return strings.Join(append(out, e), "\r\n")
}

func eml(subject, body string, adj map[string]string) string {
	var b strings.Builder
	b.WriteString("From: Desk <desk@example.invalid>\r\nTo: Ops <ops@example.invalid>\r\nSubject: " + subject + "\r\nDate: Mon, 02 Nov 2026 10:00:00 +0000\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"XX\"\r\n\r\npreamble\r\n")
	b.WriteString("--XX\r\nContent-Type: multipart/alternative; boundary=\"YY\"\r\n\r\n--YY\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n" + body + "\r\n--YY\r\nContent-Type: text/html\r\n\r\n<p>html twin</p>\r\n--YY--\r\n")
	for n, c := range adj {
		b.WriteString("--XX\r\nContent-Type: application/octet-stream; name=\"" + n + "\"\r\nContent-Disposition: attachment; filename=\"" + n + "\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64(c) + "\r\n")
	}
	b.WriteString("--XX--\r\n")
	return b.String()
}

func TestDigestEml(t *testing.T) {
	ns := t.TempDir()
	in := filepath.Join(ns, InboxDir)
	os.MkdirAll(in, 0o755)
	docx := zipBytes(t, map[string]string{"word/document.xml": `<w:document xmlns:w="x"><w:body><w:p><w:r><w:t>Okapi contract</w:t></w:r></w:p></w:body></w:document>`})
	msg := eml("=?utf-8?q?Env=C3=ADo_del_quokka?=", "The quokka shipment =\r\narrived caf=C3=A9.", map[string]string{
		"notes.txt":      "Capybara pallet count: 12",
		"contract.docx":  docx,
		"../../evil.txt": "traversal name",
		"bundle.zip":     zipBytes(t, map[string]string{"x.txt": "deep"}),
		"page.html":      "<html><head><title>T</title><script>steal()</script></head><body><h2>Tapir</h2><img src=\"http://198.51.100.1/x.png\"></body></html>",
		"draft.tmp":      "skipped by rule",
		"../notes.txt":   "Second notes file",
	})
	os.WriteFile(filepath.Join(in, "aviso.eml"), []byte(msg), 0o644)
	r, err := Run(ns, Options{ChunkChars: 500})
	if err != nil || len(r.Written) != 1 || len(r.Errors) != 0 {
		t.Fatalf("%v %+v", err, r)
	}
	src := readDigest(t, ns, "aviso.eml")
	for _, want := range []string{"digest: email", "titulo: Envío del quokka", "from: Desk <desk@example.invalid>", "sent: 2026-11-02 10:00", "attachments: 5", "quokka shipment arrived café.", "origen: inbox/aviso.eml!/notes.txt", "Capybara pallet", "digest: office", "Okapi contract", "bundle.zip: nested archive", "draft.tmp: skipped by digest rule", "## Tapir", "digest: html", "origen: inbox/aviso.eml!/evil.txt", "Second notes file", "inbox/aviso.eml!/notes-2.txt"} {
		if !strings.Contains(src, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, no := range []string{"html twin", "steal()", "198.51.100.1", "deep", "../", "f-f-"} {
		if strings.Contains(src, no) {
			t.Errorf("must not contain %q", no)
		}
	}
	idsUnicos(t, src)
	validarLND(t, src)

	// limits: a part larger than MaxEntry is refused, not read
	os.Remove(filepath.Join(ns, DigestDir, "aviso.eml.lnd"))
	Run(ns, Options{Zip: zipread.Limits{MaxEntry: 64}})
	if src := readDigest(t, ns, "aviso.eml"); !strings.Contains(src, "contract.docx: part larger than 64 bytes") || strings.Contains(src, "Okapi contract") {
		t.Fatalf("MaxEntry not applied:\n%s", src)
	}
	// a file that is not a message fails (logged by the caller), nothing is written
	os.WriteFile(filepath.Join(in, "roto.eml"), []byte("\x00\x01 not a message"), 0o644)
	r, _ = Run(ns, Options{})
	if len(r.Failed) != 1 || len(r.Errors) != 1 {
		t.Fatalf("broken eml: %+v", r)
	}
	if strings.Contains(r.Errors[0], "not a message") {
		t.Fatalf("the error quotes the original: %s", r.Errors[0])
	}
}

func TestDigestMbox(t *testing.T) {
	ns := t.TempDir()
	in := filepath.Join(ns, InboxDir)
	os.MkdirAll(in, 0o755)
	m1 := "From: a@example.invalid\nSubject: First vessel\n\nThe tapir left port.\n>From here on, quoted.\n"
	m2 := "From: b@example.invalid\nSubject: Second\nContent-Type: text/html; charset=iso-8859-1\n\n<p>Ni\xf1o <b>okapi</b></p><style>p{}</style>\n"
	box := "From a@example.invalid Mon Nov  2 10:00:00 2026\n" + m1 + "\nFrom b@example.invalid Mon Nov  2 11:00:00 2026\n" + m2
	os.WriteFile(filepath.Join(in, "buzon.mbox"), []byte(box), 0o644)
	r, err := Run(ns, Options{})
	if err != nil || len(r.Written) != 1 {
		t.Fatalf("%v %+v", err, r)
	}
	src := readDigest(t, ns, "buzon.mbox")
	for _, want := range []string{"digest: mbox", "messages: 2", "titulo: First vessel", "tapir left port", "\nFrom here on, quoted.", "Niño okapi", "contenedor: @("} {
		if !strings.Contains(src, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(src, "p{}") {
		t.Error("style kept")
	}
	idsUnicos(t, src)
	validarLND(t, src)
	os.Remove(filepath.Join(ns, DigestDir, "buzon.mbox.lnd"))
	Run(ns, Options{Zip: zipread.Limits{MaxEntries: 1}})
	if src := readDigest(t, ns, "buzon.mbox"); !strings.Contains(src, "messages: 1") || strings.Contains(src, "okapi") {
		t.Fatalf("message limit:\n%s", src)
	}
}

func TestHTMLTexto(t *testing.T) {
	in := `<!DOCTYPE html><html><head><title>Fleet &amp; port</title><style>.a{}</style><script>alert("x<b>")</script><link href="https://198.51.100.2/c.css"></head>
<body><!-- secret comment --><h1>Main</h1><p>Line one
continues&nbsp;here &lt;ok&gt;</p><ul><li>alpha</li><li>beta</li></ul><iframe src="http://198.51.100.3/"></iframe>
<table><tr><td>a</td><td>b</td></tr></table><a href="http://198.51.100.4/" onclick="x()">link text</a><pre>  keep
  lines</pre><noscript>no</noscript><img src="x" alt='a>b'>end</body></html>`
	got := HTMLTexto(in)
	for _, want := range []string{"# Fleet & port", "# Main", "Line one continues here <ok>", "- alpha\n", "- beta", "a | b", "link text", "keep\nlines", "end"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for _, no := range []string{"alert", ".a{}", "secret comment", "198.51.100", "onclick", "no\n", "a>b"} {
		if strings.Contains(got, no) {
			t.Errorf("must not contain %q:\n%s", no, got)
		}
	}
}

func TestDigestHTMLOriginal(t *testing.T) {
	ns := t.TempDir()
	in := filepath.Join(ns, InboxDir)
	os.MkdirAll(in, 0o755)
	os.WriteFile(filepath.Join(in, "pagina.html"), []byte("<html><body><h1>Tapir log</h1><script>fetch('http://198.51.100.9/')</script><p>Arrived &amp; unloaded.</p></body></html>"), 0o644)
	os.WriteFile(filepath.Join(in, "mapa.svg"), []byte("<svg><text>kept as code</text></svg>"), 0o644)
	if _, err := Run(ns, Options{}); err != nil {
		t.Fatal(err)
	}
	src := readDigest(t, ns, "pagina.html")
	if !strings.Contains(src, "digest: html") || !strings.Contains(src, "# Tapir log") || !strings.Contains(src, "Arrived & unloaded.") || strings.Contains(src, "fetch") {
		t.Fatalf("html original:\n%s", src)
	}
	validarLND(t, src)
	if svg := readDigest(t, ns, "mapa.svg"); !strings.Contains(svg, "digest: code") {
		t.Fatalf("svg stays code:\n%s", svg)
	}
}
