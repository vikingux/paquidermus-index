package indice

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Citations export: every anchor written in a .lnd file, resolved against the index, for
// offline readers (the .lnd viewer). Each entry is exactly a Resolution, the same value
// `paquidermus resolve --json` prints; the envelope only adds where it came from.

// CitationsSchema identifies the sidecar format; it changes only on an incompatible change.
const CitationsSchema = "paquidermus.citations/1"

// CitationsSuffix: «name.lnd» → «name.citations.json», in the same folder.
const CitationsSuffix = ".citations.json"

// CitationPos: 1-based line and column (column counted in Unicode code points) of a
// citation in the source file. Positions[i] belongs to Citations[i].
type CitationPos struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

// CitationsFile is the sidecar envelope. No timestamps unless AsOf is given, so the same
// file and index give byte-identical output.
type CitationsFile struct {
	Schema       string        `json:"schema"`
	Source       string        `json:"source"` // workspace-relative, «/» separators
	SourceSHA256 string        `json:"source_sha256"`
	Generator    string        `json:"generator"`
	AsOf         string        `json:"as_of,omitempty"`
	Citations    []Resolution  `json:"citations"`
	Positions    []CitationPos `json:"positions"`
}

// SidecarPath: workspace-relative sidecar path for a source path.
func SidecarPath(ruta string) string {
	return strings.TrimSuffix(ruta, path.Ext(ruta)) + CitationsSuffix
}

// Candidate «PATH#ID@HEX»: PATH and ID stop at whitespace, quotes, brackets and list
// separators (anchors percent-encode those). A hash of the wrong length is still taken, so
// it resolves «invalid» instead of being skipped silently.
const sepCita = "\\s`\"'()\\[\\]<>«»,;|*#@"

var reCandidata = regexp.MustCompile(`[^` + sepCita + `]+#[^` + sepCita + `]+@[0-9a-fA-F]+`)

type citaEnTexto struct {
	texto string
	pos   CitationPos
}

// Candidate 1.4 citation «doc · @type id · h:HEX» in running text (doc without spaces); as the
// whole value of a «cita:» line «· h:» may be missing (an address, resolved but not verified).
var reCita14Texto = regexp.MustCompile(`[^\s` + "`" + `"'()\[\]<>«»,;|*#@·]+\s*·\s*@[^\s·@#]+\s+[^\s·@#]+\s*·\s*h:[0-9a-fA-F]+`)
var reCitaProp = regexp.MustCompile(`^(\s*(?:cita|citation|cite)\s*:\s*)(\S.*·.*\S)\s*$`)

// findCitations: anchors written in src, in file order (line, then column): PATH#ID@HASH and
// the 1.4 draft form «doc · @type id · h:HASH».
func findCitations(src string) []citaEnTexto {
	var out []citaEnTexto
	for i, ln := range strings.Split(src, "\n") {
		ln = strings.TrimSuffix(ln, "\r")
		if m := reCitaProp.FindStringSubmatchIndex(ln); m != nil && reCita14.MatchString(ln[m[4]:m[5]]) {
			out = append(out, citaEnTexto{ln[m[4]:m[5]], CitationPos{i + 1, utf8.RuneCountInString(ln[:m[4]]) + 1}})
			continue
		}
		var de14 []citaEnTexto
		for _, m := range reCita14Texto.FindAllStringIndex(ln, -1) {
			if m[1] < len(ln) && esHexOPalabra(ln[m[1]]) {
				continue
			}
			de14 = append(de14, citaEnTexto{ln[m[0]:m[1]], CitationPos{i + 1, utf8.RuneCountInString(ln[:m[0]]) + 1}})
		}
		for _, m := range reCandidata.FindAllStringIndex(ln, -1) {
			if m[1] < len(ln) {
				if c := ln[m[1]]; c == '_' || c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
					continue // «@cafe12x…»: not a hash
				}
			}
			out = append(out, citaEnTexto{ln[m[0]:m[1]], CitationPos{i + 1, utf8.RuneCountInString(ln[:m[0]]) + 1}})
		}
		if len(de14) > 0 {
			out = append(out, de14...)
			sort.SliceStable(out, func(a, b int) bool {
				return out[a].pos.Line < out[b].pos.Line || out[a].pos.Line == out[b].pos.Line && out[a].pos.Column < out[b].pos.Column
			})
		}
	}
	return out
}

func esHexOPalabra(c byte) bool {
	return c == '_' || c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// resolverDesde: a 1.4 citation names its doc relative to the citing file (5.3); fall back to
// the workspace root when that path is not indexed.
func (w *Workspace) resolverDesde(c, desde string) Resolution {
	r := w.Resolve(c, false)
	a, err := ParseAnchor(c)
	if err != nil || a.Type == "" || r.Status != AnchorMissing || strings.HasPrefix(a.Path, "/") {
		return r
	}
	if rel := path.Join(path.Dir(desde), a.Path); rel != a.Path {
		if r2 := w.Resolve(strings.Replace(c, a.Path, rel, 1), false); r2.Status != AnchorMissing {
			r2.Anchor = c
			return r2
		}
	}
	return r
}

// Citations resolves every citation in one workspace-relative file. Read-only: the file
// is never written.
func (w *Workspace) Citations(ruta, asOf string) (CitationsFile, error) {
	b, err := w.LeerFuente(ruta)
	if err != nil {
		return CitationsFile{}, err
	}
	s := sha256.Sum256(b)
	f := CitationsFile{Schema: CitationsSchema, Source: ruta, SourceSHA256: hex.EncodeToString(s[:]),
		Generator: "paquidermus " + Version, AsOf: asOf, Citations: []Resolution{}, Positions: []CitationPos{}}
	for _, c := range findCitations(string(b)) {
		f.Citations = append(f.Citations, w.resolverDesde(c.texto, ruta))
		f.Positions = append(f.Positions, c.pos)
	}
	return f, nil
}

// IndexedLND: indexed .lnd files under sub («.» = all), workspace-relative and sorted.
func (w *Workspace) IndexedLND(sub string) ([]string, error) {
	rows, err := w.DB.Query("SELECT ruta FROM archivo")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sub = strings.TrimSuffix(path.Clean(filepath.ToSlash(sub)), "/")
	var out []string
	for rows.Next() {
		var r string
		if rows.Scan(&r) != nil || !w.esLND(path.Base(r)) {
			continue
		}
		if sub == "." || r == sub || strings.HasPrefix(r, sub+"/") {
			out = append(out, r)
		}
	}
	sort.Strings(out)
	return out, rows.Err()
}
