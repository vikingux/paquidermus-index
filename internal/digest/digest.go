// Package digest turns files dropped in a namespace inbox into .lnd blocks in digest/.
// Originals are never modified; rules come from esquema/digest-tipos.lnd (data, not code).
package digest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"paquidermus/internal/atomicfs"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"paquidermus/esquema"
	"paquidermus/internal/lnd"
	"paquidermus/internal/zipread"
)

const (
	InboxDir  = "inbox"
	DigestDir = "digest"
)

// Rule: one block of digest-tipos.lnd.
type Rule struct {
	Name     string
	Mode     string // skip | text | code | html | pdf | office | archive | email | mbox | meta
	Lang     string
	Patterns []string
}

// Options tune the digest.
type Options struct {
	ChunkChars int   // characters per chunk (default 1500)
	// ChunkSolape: caracteres de solape entre trozos consecutivos (default
	// ChunkChars/4). Medido en LoCoMo el 31-dic: con trozos sin solape el
	// acierto a nivel de turno es 50 %; con ventanas de 4 turnos y solape 2
	// sube a 74,7 % con 4,3× menos texto que la sesión entera. El solape es
	// lo que evita que el dato que cae en el corte no esté en ningún trozo.
	ChunkSolape int
	MaxBytes   int64 // text read from one file (default 2 MiB)
	// Cache: path|size|mtime -> sha256, so polling does not re-hash unchanged originals.
	Cache map[string]string
	// Agent limits the run to inbox/AGENT (and digest/AGENT): one folder per agent.
	Agent string
	// MinAge skips originals modified more recently than this, so a file that is still
	// being copied is not digested half-written (0 = no wait).
	MinAge time.Duration
	// Now is the clock (tests); default time.Now.
	Now func() time.Time
	// Zip: limits for .zip originals (zero fields: zipread.Defaults).
	Zip zipread.Limits

	rules []Rule // set by Run; Render falls back to the built-in rules
}

// Result of one run.
type Result struct {
	Written   []string `json:"written"`
	Unchanged int      `json:"unchanged"`
	Removed   []string `json:"removed"`

	Errors []string `json:"errors,omitempty"`
	// Failed: every original currently in the failed state (see StateFile).
	Failed []string `json:"failed,omitempty"`
	// Pending: originals skipped because they are still being written (MinAge).
	Pending []string `json:"pending,omitempty"`
}

func (r Result) Changed() bool { return len(r.Written)+len(r.Removed) > 0 }

// LoadRules: the namespace override (.paquidermus/digest-tipos.lnd) first, then the embedded table.
func LoadRules(nsRoot string) []Rule {
	var rs []Rule
	if b, err := os.ReadFile(filepath.Join(nsRoot, ".paquidermus", "digest-tipos.lnd")); err == nil {
		rs = append(rs, parseRules(string(b))...)
	}
	return append(rs, parseRules(esquema.DigestTipos)...)
}

func parseRules(src string) []Rule {
	var out []Rule
	for _, b := range lnd.Parse(src).Bloques {
		r := Rule{Name: b.ID, Mode: strings.TrimSpace(b.Get("mode")), Lang: strings.TrimSpace(b.Get("lang"))}
		for _, p := range b.Props {
			if p.K == "pattern" {
				r.Patterns = append(r.Patterns, strings.ToLower(strings.TrimSpace(p.V)))
			}
		}
		if r.Mode != "" && len(r.Patterns) > 0 {
			out = append(out, r)
		}
	}
	return out
}

// Match returns the first rule for a file name, or nil.
func Match(rules []Rule, name string) *Rule {
	n := strings.ToLower(name)
	for i := range rules {
		for _, p := range rules[i].Patterns {
			if ok, _ := path.Match(p, n); ok {
				return &rules[i]
			}
		}
	}
	return nil
}

// Run digests nsRoot/inbox into nsRoot/digest: new or changed originals are (re)written,
// digests whose original is gone are removed. Idempotent: an unchanged sha256 is skipped.
func Run(nsRoot string, o Options) (Result, error) {
	if o.ChunkChars <= 0 {
		o.ChunkChars = 1500
	}
	// por defecto, solape de 1/4 del trozo (375 con 1500); un 0 explícito lo apaga
	if o.ChunkSolape == 0 {
		o.ChunkSolape = o.ChunkChars / 4
	}
	if o.ChunkSolape < 0 {
		o.ChunkSolape = 0
	}
	if o.ChunkSolape >= o.ChunkChars {
		o.ChunkSolape = o.ChunkChars / 2
	}
	if o.MaxBytes <= 0 {
		o.MaxBytes = 2 << 20
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Agent != "" && (strings.ContainsAny(o.Agent, `/\`) || strings.HasPrefix(o.Agent, ".")) {
		return Result{}, fmt.Errorf("invalid agent name %q", o.Agent)
	}
	rules := LoadRules(nsRoot)
	o.rules = rules
	inbox := filepath.Join(nsRoot, InboxDir, o.Agent)
	out := filepath.Join(nsRoot, DigestDir, o.Agent)
	res := Result{Written: []string{}, Removed: []string{}}
	want := map[string]bool{}
	led := LoadState(nsRoot)
	seen := map[string]bool{}
	stamp := func() string { return o.Now().UTC().Format(time.RFC3339) }
	err := filepath.WalkDir(inbox, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p != inbox && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(filepath.Join(nsRoot, InboxDir), p)
		rel = filepath.ToSlash(rel)
		r := Match(rules, d.Name())
		if r != nil && r.Mode == "skip" {
			return nil
		}
		dst := filepath.Join(nsRoot, DigestDir, filepath.FromSlash(rel)+".lnd")
		want[dst] = true
		seen[rel] = true
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if o.MinAge > 0 && o.Now().Sub(info.ModTime()) < o.MinAge {
			res.Pending = append(res.Pending, rel)
			return nil
		}
		key := fmt.Sprintf("%s|%d|%d", rel, info.Size(), info.ModTime().UnixNano())
		sum, ok := o.Cache[key]
		if !ok {
			sum, err = fileSHA(p)
			if err == nil && o.Cache != nil {
				o.Cache[key] = sum
			}
		}
		prev, hadPrev := led.Files[rel]
		fail := func(msg string) {
			n := 1
			if hadPrev && prev.State == StateFailed && prev.SHA256 == sum {
				n = prev.Attempts + 1
			}
			led.Files[rel] = Entry{State: StateFailed, SHA256: sum, At: stamp(), Attempts: n, Error: msg}
			res.Errors = append(res.Errors, rel+": "+msg)
		}
		if err != nil {
			fail(err.Error())
			return nil
		}
		if old, err := os.ReadFile(dst); err == nil && bytes.Contains(old, []byte("\nsha256: "+sum+"\n")) {
			res.Unchanged++
			if !hadPrev || prev.State != StateProcessed || prev.SHA256 != sum {
				led.Files[rel] = Entry{State: StateProcessed, SHA256: sum, At: stamp(), Digest: DigestDir + "/" + rel + ".lnd"}
			}
			return nil
		}
		if hadPrev && prev.State == StateFailed && prev.SHA256 == sum {
			if t, err := time.Parse(time.RFC3339, prev.At); err == nil && o.Now().Sub(t) < RetryAfter {
				return nil // same content failed recently: do not retry on every poll
			}
		}
		txt, err := Render(p, rel, sum, r, o)
		if err != nil {
			fail(err.Error())
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := atomicfs.WriteFile(dst, []byte(txt), 0o644); err != nil {
			return err
		}
		led.Files[rel] = Entry{State: StateProcessed, SHA256: sum, At: stamp(), Digest: DigestDir + "/" + rel + ".lnd"}
		res.Written = append(res.Written, DigestDir+"/"+rel+".lnd")
		return nil
	})
	if err != nil {
		return res, err
	}
	filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && strings.HasSuffix(p, ".lnd") && !want[p] {
			if os.Remove(p) == nil {
				rel, _ := filepath.Rel(nsRoot, p)
				res.Removed = append(res.Removed, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	scope := ""
	if o.Agent != "" {
		scope = o.Agent + "/"
	}
	for k := range led.Files { // originals that are gone leave the ledger
		if strings.HasPrefix(k, scope) && !seen[k] {
			delete(led.Files, k)
		}
	}
	if err := led.save(nsRoot); err != nil {
		res.Errors = append(res.Errors, "state: "+err.Error())
	}
	res.Failed = led.Failed()
	sort.Strings(res.Written)
	sort.Strings(res.Pending)
	return res, nil
}

func fileSHA(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Mime: by extension, else sniffed from the first 512 bytes.
func Mime(p string, head []byte) string {
	if m := mime.TypeByExtension(strings.ToLower(filepath.Ext(p))); m != "" {
		return m
	}
	return http.DetectContentType(head)
}

var reSlug = regexp.MustCompile(`[^a-z0-9]+`)

// BlockID: stable id from the inbox path («f-» + slug).
func BlockID(rel string) string {
	s := strings.Trim(reSlug.ReplaceAllString(strings.ToLower(rel), "-"), "-")
	if len(s) > 80 {
		h := sha256.Sum256([]byte(rel))
		s = s[:70] + "-" + hex.EncodeToString(h[:])[:8]
	}
	if s == "" {
		s = "file"
	}
	return "f-" + s
}

// Render builds the .lnd digest of one original.
func Render(p, rel, sum string, r *Rule, o Options) (string, error) {
	st, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	f.Close()
	mode, lang, note, label := "meta", "", "", ""
	if r != nil {
		mode, lang = r.Mode, r.Lang
	} else if looksText(head) {
		mode = "text"
	}
	if mode == "archive" {
		if o.rules == nil {
			o.rules = parseRules(esquema.DigestTipos)
		}
		return renderArchivo(p, rel, sum, st, head, o)
	}
	if mode == "email" || mode == "mbox" {
		if o.rules == nil {
			o.rules = parseRules(esquema.DigestTipos)
		}
		return renderCorreo(p, rel, sum, st, head, mode == "mbox", o)
	}
	var body string
	truncated := false
	switch mode {
	case "html":
		// the markup is read up to MaxBytes, then reduced to text
		body, truncated, err = readText(p, o.MaxBytes)
		if err != nil {
			return "", err
		}
		body = HTMLTexto(strings.ToValidUTF8(body, "�"))
		mode = "text"
	case "text", "code":
		body, truncated, err = readText(p, o.MaxBytes)
		if err != nil {
			return "", err
		}
		if !utf8.ValidString(body) {
			body = strings.ToValidUTF8(body, "�")
		}
	case "office":
		body, err = officeText(p)
		if err != nil {
			return "", err
		}
		if len(body) > int(o.MaxBytes) {
			body, truncated = body[:o.MaxBytes], true
		}
		mode = "text"
		if strings.TrimSpace(body) == "" {
			mode, note = "meta", "the document has no text: metadata only"
		}
	case "pdf":
		body, note = pdfText(p)
		if len(body) > int(o.MaxBytes) {
			body, truncated = body[:o.MaxBytes], true
		}
		mode = "text"
		if note != "" {
			mode = "meta"
		}
	}
	label = mode
	if r != nil && (r.Mode == "pdf" || r.Mode == "office" || r.Mode == "html") && mode == "text" {
		label = r.Mode
	}
	if truncated {
		note = fmt.Sprintf("only the first %d bytes were digested", o.MaxBytes)
	}
	var chunks []string
	switch mode {
	case "text":
		chunks = chunkText(body, o.ChunkChars, o.ChunkSolape)
	case "code":
		chunks = chunkCode(body, lang, o.ChunkChars)
	}
	name := path.Base(rel)
	id := BlockID(rel)
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", oneLine(name))
	fmt.Fprintf(&b, "Digest of %s/%s, generated by paquidermus. Do not edit: it is rebuilt when the original changes.\n\n", InboxDir, oneLine(rel))
	fmt.Fprintf(&b, "// perfil: lnd-1.1 · ámbito: paquidermus/digest · fecha: %s\n\n---\n\n", time.Now().UTC().Format("2006-01-02"))
	fmt.Fprintf(&b, "@fuente %s\ntitulo: %s\norigen: %s/%s\nmime: %s\nsize: %d\nsha256: %s\nmodificado: %s\nprocesado: %s\ndigest: %s\nchunks: %d\n", id, oneLine(name), InboxDir, oneLine(rel), Mime(p, head), st.Size(), sum, st.ModTime().UTC().Format("2006-01-02"), time.Now().UTC().Format("2006-01-02"), label, len(chunks))
	if note != "" {
		fmt.Fprintf(&b, "note: %s\n", oneLine(note))
	}
	b.WriteString("@@\n")
	for i, c := range chunks {
		fmt.Fprintf(&b, "\n@nota %s-%d\ntitulo: %s (%d/%d)\nfuente: @(%s)\n\n%s\n@@\n", id, i+1, oneLine(name), i+1, len(chunks), id, escape(c))
	}
	return b.String(), nil
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func looksText(head []byte) bool {
	if len(head) == 0 || bytes.IndexByte(head, 0) >= 0 {
		return false
	}
	return strings.HasPrefix(http.DetectContentType(head), "text/") || utf8.Valid(head)
}

func readText(p string, max int64) (string, bool, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return "", false, err
	}
	if int64(len(b)) > max {
		return string(b[:max]), true, nil
	}
	return string(b), false, nil
}

// pdfText runs pdftotext if installed; note explains why there is no text.
func pdfText(p string) (string, string) {
	bin, err := exec.LookPath("pdftotext")
	if err != nil {
		return "", "pdftotext is not installed: metadata only"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "-layout", "-enc", "UTF-8", p, "-").Output()
	if err != nil {
		return "", "pdftotext failed: " + err.Error()
	}
	s := strings.TrimSpace(string(out))
	if s == "" {
		return "", "the PDF has no text layer (scanned?): metadata only"
	}
	return s, ""
}

// chunkText: paragraphs packed up to max chars; a longer paragraph is cut by lines.
//
// solape > 0 repite el final del trozo anterior al principio del siguiente, de
// modo que un dato que cae justo en el corte está en los dos. Medido en LoCoMo
// (31-dic): sin solape, el turno exacto se acierta el 50 %; con ventanas de 4
// turnos y solape 2, el 74,7 %, con 4,3× menos texto que la sesión entera.
func chunkText(s string, max int, solape int) []string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\f", "\n")
	var out []string
	var cur strings.Builder
	flush := func() {
		if t := strings.TrimSpace(cur.String()); t != "" {
			out = append(out, t)
			if solape > 0 {
				// arrastrar la cola del trozo al siguiente
				cur.Reset()
				if len(t) > solape {
					cur.WriteString(t[len(t)-solape:])
					cur.WriteString("\n\n")
				}
				return
			}
		}
		cur.Reset()
	}
	for _, para := range regexp.MustCompile(`\n\s*\n`).Split(s, -1) {
		para = strings.TrimRight(para, " \t\n")
		if strings.TrimSpace(para) == "" {
			continue
		}
		if cur.Len() > 0 && cur.Len()+len(para)+2 > max {
			flush()
		}
		if len(para) > max {
			for _, l := range strings.Split(para, "\n") {
				if cur.Len() > 0 && cur.Len()+len(l)+1 > max {
					flush()
				}
				cur.WriteString(l + "\n")
			}
			continue
		}
		if cur.Len() > 0 {
			cur.WriteString("\n\n")
		}
		cur.WriteString(para)
	}
	flush()
	return out
}

// chunkCode: line windows up to max chars, each fenced with lang.
func chunkCode(s, lang string, max int) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if strings.TrimSpace(cur.String()) != "" {
			out = append(out, "```"+lang+"\n"+strings.TrimRight(cur.String(), "\n")+"\n```")
		}
		cur.Reset()
	}
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if cur.Len() > 0 && cur.Len()+len(l)+1 > max {
			flush()
		}
		cur.WriteString(l + "\n")
	}
	flush()
	return out
}

var reNeedsEsc = regexp.MustCompile(`^\.*(@|＠|---|::|：：|//)`)

// escape keeps body lines from being read as LND syntax (block open/close, separators,
// comments, multiline markers); the parser removes the leading dot.
func escape(s string) string {
	ls := strings.Split(s, "\n")
	for i, l := range ls {
		t := strings.TrimLeft(l, " \t")
		if reNeedsEsc.MatchString(t) {
			ls[i] = "." + t
		}
	}
	return strings.Join(ls, "\n")
}
