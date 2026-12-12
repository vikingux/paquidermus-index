package indice

// Integrity: an Ed25519-signed manifest of the sha256 of every indexed .lnd file and of every
// block in it, computed from the files on disk (the source of truth), not from the index.
//
// File (JSON): {"manifest": {…}, "public_key": "base64", "signature": "base64"}. The signature
// covers the compact JSON of «manifest», as license files do (internal/licencia).
//
// Trust model: the public key inside the file only makes the manifest tamper-evident against
// accidental or partial edits; anyone with any key can re-sign a changed manifest. Pin the signer
// («integrity_public_key: BASE64» in config.lnd, or --pub / MCP public_key) to make verification
// mean «signed by this key». The private key never lives in the workspace or the repository: a
// file outside it (base64 seed, mode 0600) or «secret://env/VAR».

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"paquidermus/internal/zipread"
	"path/filepath"
	"sort"
	"strings"

	"paquidermus/internal/atomicfs"
	"paquidermus/internal/licencia"
	"paquidermus/internal/lnd"
)

// IntegrityFormat identifies the manifest schema.
const IntegrityFormat = "paquidermus.integrity/1"

// IntegrityFile: default manifest path, relative to the workspace root.
var IntegrityFile = filepath.Join(Dir, "integrity.json")

// IntegrityBlock: one block of a file in the manifest.
type IntegrityBlock struct {
	Key    string `json:"key"` // id, or «#ord» without id (same keys as change events)
	Line   int    `json:"line"`
	SHA256 string `json:"sha256"` // of the block text as written
	Anchor string `json:"anchor"` // anchor hash (PATH#ID@HASH)
	Hidden bool   `json:"hidden,omitempty"`
}

// IntegrityEntry: one file of the manifest.
type IntegrityEntry struct {
	Path   string           `json:"path"`
	Size   int64            `json:"size"`
	SHA256 string           `json:"sha256"`
	Blocks []IntegrityBlock `json:"blocks"`
}

// Manifest: the signed part.
type Manifest struct {
	Format    string           `json:"format"`
	Created   string           `json:"created"` // RFC3339 UTC
	Generator string           `json:"generator"`
	Files     []IntegrityEntry `json:"files"`
}

// ManifestFile: the on-disk form.
type ManifestFile struct {
	Manifest  json.RawMessage `json:"manifest"`
	PublicKey string          `json:"public_key"`
	Signature string          `json:"signature"`
}

// LoadSigningKey reads an Ed25519 private key: «secret://env/VAR» or a file path, holding the base64
// seed (the format of «integrity keygen»). A file inside the workspace is
// refused so the key cannot end up indexed or committed with the memory.
func (w *Workspace) LoadSigningKey(src string) (ed25519.PrivateKey, error) {
	src = strings.TrimSpace(src)
	if src == "" {
		return nil, errors.New("no signing key: pass --key FILE|secret://env/VAR, set PAQUIDERMUS_INTEGRITY_KEY, or «integrity_key: secret://env/VAR» in config.lnd")
	}
	var raw string
	if strings.HasPrefix(src, "secret://") {
		v, err := resolverSecreto("integrity_key", src)
		if err != nil {
			return nil, err
		}
		raw = v
	} else {
		abs, err := filepath.Abs(src)
		if err != nil {
			return nil, err
		}
		if r, err := filepath.Rel(w.Raiz, abs); err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("the signing key must live outside the workspace (%s is inside it)", src)
		}
		b, err := os.ReadFile(abs)
		if err != nil {
			return nil, err
		}
		raw = string(b)
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("signing key: expected the base64 of a 32-byte Ed25519 seed")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// GenerateSigningKey writes a new key (base64 seed, 0600) to path, which must not exist and must be
// outside the workspace, and returns the base64 public key to pin.
func (w *Workspace) GenerateSigningKey(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if r, err := filepath.Rel(w.Raiz, abs); err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("the signing key must live outside the workspace (%s is inside it)", path)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	f, err := os.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(base64.StdEncoding.EncodeToString(priv.Seed()) + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return base64.StdEncoding.EncodeToString(pub), err
}

func hexSHA(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// entradaIntegridad hashes one file from disk.
func (w *Workspace) entradaIntegridad(ruta string) (IntegrityEntry, error) {
	b, err := w.LeerFuente(ruta)
	if err != nil {
		return IntegrityEntry{}, err
	}
	return entradaDe(ruta, b), nil
}

// entradaDe hashes one file's bytes, per file and per block.
func entradaDe(ruta string, b []byte) IntegrityEntry {
	e := IntegrityEntry{Path: ruta, Size: int64(len(b)), SHA256: hexSHA(b), Blocks: []IntegrityBlock{}}
	d := lnd.Parse(string(b))
	for i := range d.Bloques {
		bl := &d.Bloques[i]
		if bl.Tipo == "md" {
			continue
		}
		e.Blocks = append(e.Blocks, IntegrityBlock{Key: claveBloque(bl.ID, i), Line: bl.Linea, SHA256: hexSHA([]byte(d.Texto(bl))), Anchor: d.HashAncla(bl), Hidden: esOculto(bl.Props)})
	}
	return e
}

// manifiestoActual: every .lnd file the index covers, hashed from disk, sorted by path. With
// «zip: yes» that includes the .lnd entries of archives («a.zip!/in/x.lnd»), read once per
// archive under the zip limits; an entry the index refuses is not in the manifest either, and
// an archive that no longer reads shows its entries as removed.
func (w *Workspace) manifiestoActual() (Manifest, error) {
	m := Manifest{Format: IntegrityFormat, Created: w.Ahora().UTC().Format("2006-01-02T15:04:05Z"), Generator: "paquidermus " + Version, Files: []IntegrityEntry{}}
	files, zips, err := w.listar(".")
	if err != nil {
		return m, err
	}
	for _, f := range files {
		e, err := w.entradaIntegridad(f)
		if err != nil {
			return m, fmt.Errorf("%s: %w", f, err)
		}
		m.Files = append(m.Files, e)
	}
	for _, z := range zips {
		zipread.Open(filepath.Join(w.Raiz, filepath.FromSlash(z)), w.ZipLim, func(in string) bool { return w.internoVisible(z, in) }, func(e zipread.Entry) error {
			m.Files = append(m.Files, entradaDe(z+zipread.Sep+e.Name, e.Data))
			return nil
		})
	}
	sort.SliceStable(m.Files, func(i, j int) bool { return m.Files[i].Path < m.Files[j].Path })
	return m, nil
}

// BuildIntegrity hashes the workspace, signs the manifest and writes it to out (default
// IntegrityFile, relative to the root). It returns the manifest and the path written.
func (w *Workspace) BuildIntegrity(priv ed25519.PrivateKey, out string) (Manifest, string, error) {
	m, err := w.manifiestoActual()
	if err != nil {
		return m, "", err
	}
	body, err := json.Marshal(m)
	if err != nil {
		return m, "", err
	}
	pub := priv.Public().(ed25519.PublicKey)
	f := ManifestFile{Manifest: body, PublicKey: base64.StdEncoding.EncodeToString(pub), Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, body))}
	raw, err := json.MarshalIndent(f, "", " ")
	if err != nil {
		return m, "", err
	}
	p := w.rutaManifiesto(out)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return m, "", err
	}
	return m, p, atomicfs.WriteFile(p, append(raw, '\n'), 0o644)
}

func (w *Workspace) rutaManifiesto(p string) string {
	if p == "" {
		p = IntegrityFile
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(w.Raiz, p)
	}
	return p
}

// Integrity verification states.
const (
	IntegrityOK        = "ok"
	IntegrityModified  = "modified" // signature fine, content differs
	IntegrityBadSig    = "bad_signature"
	IntegrityUntrusted = "untrusted_key" // valid signature by another key than the pinned one
)

// IntegrityChange: one difference between the manifest and the disk.
type IntegrityChange struct {
	Change string `json:"change"` // added | removed | modified
	Path   string `json:"path"`
	Block  string `json:"block,omitempty"` // block key; "(hidden)" when hidden and not included
	Line   int    `json:"line,omitempty"`
}

// IntegrityReport: result of a verification.
type IntegrityReport struct {
	Status    string            `json:"status"`
	Trust     string            `json:"trust"` // pinned | self-signed (tamper-evident only)
	PublicKey string            `json:"public_key"`
	Created   string            `json:"created,omitempty"`
	Files     int               `json:"files"`
	Blocks    int               `json:"blocks"`
	Changes   []IntegrityChange `json:"changes"`
	Error     string            `json:"error,omitempty"`
}

// Trust labels.
const (
	TrustPinned = "pinned"
	TrustSelf   = "self-signed (tamper-evident only)"
)

// ManifiestoDentro: path rel (relative to the root) only if it stays inside the workspace.
func (w *Workspace) ManifiestoDentro(rel string) (string, error) {
	if rel == "" {
		rel = IntegrityFile
	}
	if filepath.IsAbs(rel) {
		return "", errors.New("manifest path must be relative to the workspace")
	}
	p := filepath.Join(w.Raiz, filepath.Clean(filepath.FromSlash(rel)))
	if r, err := filepath.Rel(w.Raiz, p); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", errors.New("manifest path must stay inside the workspace")
	}
	return p, nil
}

// VerifyIntegrity checks the manifest at path (as given; see ManifiestoDentro for untrusted input):
// signature, pinned key (pin: base64, else config integrity_public_key, else self-signed) and every
// file and block against the disk. Hidden blocks are reported as "(hidden)" unless includeHidden.
func (w *Workspace) VerifyIntegrity(path, pin string, includeHidden bool) (IntegrityReport, error) {
	rep := IntegrityReport{Changes: []IntegrityChange{}}
	raw, err := os.ReadFile(w.rutaManifiesto(path))
	if err != nil {
		return rep, err
	}
	var f ManifestFile
	if err := json.Unmarshal(raw, &f); err != nil || len(f.Manifest) == 0 || f.Signature == "" {
		return rep, errors.New("not an integrity manifest (expected JSON with «manifest», «public_key», «signature»)")
	}
	rep.PublicKey = f.PublicKey
	pub, err := licencia.ParsePublicKey(f.PublicKey)
	if err != nil {
		rep.Status, rep.Error = IntegrityBadSig, "manifest public key: "+err.Error()
		return rep, nil
	}
	rep.Trust = TrustSelf
	if pin == "" {
		pin = w.IntegrityPub
	}
	if pin != "" {
		pp, err := licencia.ParsePublicKey(pin)
		if err != nil {
			return rep, fmt.Errorf("pinned public key: %w", err)
		}
		rep.Trust = TrustPinned
		if !pp.Equal(pub) {
			rep.Status, rep.Error = IntegrityUntrusted, "signed by a key that is not the pinned one"
			return rep, nil
		}
	}
	var compact bytes.Buffer
	sig, err := base64.StdEncoding.DecodeString(f.Signature)
	if err != nil || json.Compact(&compact, f.Manifest) != nil || !ed25519.Verify(pub, compact.Bytes(), sig) {
		rep.Status, rep.Error = IntegrityBadSig, "invalid signature: the manifest was altered"
		return rep, nil
	}
	var m Manifest
	if err := json.Unmarshal(f.Manifest, &m); err != nil || m.Format != IntegrityFormat {
		return rep, fmt.Errorf("unsupported manifest format %q (want %s)", m.Format, IntegrityFormat)
	}
	rep.Created = m.Created
	cur, err := w.manifiestoActual()
	if err != nil {
		return rep, err
	}
	nombre := func(b IntegrityBlock) string {
		if b.Hidden && !includeHidden {
			return "(hidden)"
		}
		return b.Key
	}
	viejo := map[string]IntegrityEntry{}
	for _, e := range m.Files {
		viejo[e.Path] = e
		rep.Files++
		rep.Blocks += len(e.Blocks)
	}
	nuevo := map[string]IntegrityEntry{}
	for _, e := range cur.Files {
		nuevo[e.Path] = e
	}
	for _, p := range ordenadas(nuevo) {
		e := nuevo[p]
		o, ok := viejo[p]
		if !ok {
			rep.Changes = append(rep.Changes, IntegrityChange{Change: "added", Path: p})
			continue
		}
		if o.SHA256 == e.SHA256 {
			continue
		}
		rep.Changes = append(rep.Changes, IntegrityChange{Change: "modified", Path: p})
		ob, nb := map[string]IntegrityBlock{}, map[string]IntegrityBlock{}
		for _, b := range o.Blocks {
			ob[b.Key] = b
		}
		for _, b := range e.Blocks {
			nb[b.Key] = b
		}
		for _, k := range ordenadas(nb) {
			b := nb[k]
			if x, ok := ob[k]; !ok {
				rep.Changes = append(rep.Changes, IntegrityChange{Change: "added", Path: p, Block: nombre(b), Line: b.Line})
			} else if x.SHA256 != b.SHA256 {
				h := b
				h.Hidden = b.Hidden || x.Hidden
				rep.Changes = append(rep.Changes, IntegrityChange{Change: "modified", Path: p, Block: nombre(h), Line: b.Line})
			}
		}
		for _, k := range ordenadas(ob) {
			if _, ok := nb[k]; !ok {
				rep.Changes = append(rep.Changes, IntegrityChange{Change: "removed", Path: p, Block: nombre(ob[k]), Line: ob[k].Line})
			}
		}
	}
	for _, p := range ordenadas(viejo) {
		if _, ok := nuevo[p]; !ok {
			rep.Changes = append(rep.Changes, IntegrityChange{Change: "removed", Path: p})
		}
	}
	sort.SliceStable(rep.Changes, func(i, j int) bool { return rep.Changes[i].Path < rep.Changes[j].Path })
	rep.Status = IntegrityOK
	if len(rep.Changes) > 0 {
		rep.Status = IntegrityModified
	}
	return rep, nil
}

// Text renders a report.
func (r IntegrityReport) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "integrity: %s · trust: %s · key %s", r.Status, r.Trust, r.PublicKey)
	if r.Created != "" {
		fmt.Fprintf(&b, " · signed %s · %d files · %d blocks", r.Created, r.Files, r.Blocks)
	}
	b.WriteString("\n")
	if r.Error != "" {
		fmt.Fprintf(&b, "error: %s\n", r.Error)
	}
	for _, c := range r.Changes {
		if c.Block == "" {
			fmt.Fprintf(&b, "  %-8s %s\n", c.Change, c.Path)
		} else {
			fmt.Fprintf(&b, "  %-8s %s#%s (line %d)\n", c.Change, c.Path, c.Block, c.Line)
		}
	}
	return b.String()
}
