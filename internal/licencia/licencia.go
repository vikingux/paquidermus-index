// Package licencia checks a Paquidermus server license offline with Ed25519.
//
// A license file is JSON: {"license": {claims}, "signature": "base64"}. The
// signature covers the compact JSON of the "license" value (whitespace is not
// significant; any other change breaks it).
// The vendor public key is embedded at build time with
//
//	-ldflags "-X paquidermus/internal/licencia.publicKeyB64=BASE64"
//
// The private key never enters the repository or the image.
package licencia

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// Format identifies the license schema.
const Format = "paquidermus.license/1"

// publicKeyB64 is set at build time (see the package doc). Empty in dev builds.
var publicKeyB64 = ""

// Claims are the signed fields.
type Claims struct {
	Format   string         `json:"format"`
	ID       string         `json:"id"`
	Customer string         `json:"customer"`
	Issued   string         `json:"issued"`  // YYYY-MM-DD
	Expires  string         `json:"expires"` // YYYY-MM-DD, valid through the end of that day (UTC)
	Features []string       `json:"features"`
	Limits   map[string]int `json:"limits,omitempty"` // e.g. namespaces, tokens; 0 or absent = no limit
}

// File is the on-disk form.
type File struct {
	License   json.RawMessage `json:"license"`
	Signature string          `json:"signature"`
}

// Error is a license problem that must stop the server; Msg is user-facing.
type Error struct{ Msg string }

func (e *Error) Error() string { return "license: " + e.Msg }

func bad(f string, a ...any) error { return &Error{fmt.Sprintf(f, a...)} }

// EmbeddedKey returns the build's vendor public key, or nil in a dev build.
func EmbeddedKey() (ed25519.PublicKey, error) {
	if publicKeyB64 == "" {
		return nil, nil
	}
	return ParsePublicKey(publicKeyB64)
}

// ParsePublicKey decodes a base64 Ed25519 public key.
func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("invalid Ed25519 public key")
	}
	return ed25519.PublicKey(b), nil
}

// Sign builds a license file for claims (vendor side).
func Sign(priv ed25519.PrivateKey, c Claims) ([]byte, error) {
	c.Format = Format
	if err := c.check(); err != nil {
		return nil, err
	}
	sort.Strings(c.Features)
	body, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	f := File{License: body, Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, body))}
	out, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func (c Claims) check() error {
	if c.Customer == "" || c.ID == "" {
		return bad("id and customer are required")
	}
	if _, err := time.Parse("2006-01-02", c.Expires); err != nil {
		return bad("expires must be YYYY-MM-DD, got %q", c.Expires)
	}
	if c.Issued != "" {
		if _, err := time.Parse("2006-01-02", c.Issued); err != nil {
			return bad("issued must be YYYY-MM-DD, got %q", c.Issued)
		}
	}
	return nil
}

// Verify checks signature, format and expiry against now. No network.
func Verify(raw []byte, pub ed25519.PublicKey, now time.Time) (Claims, error) {
	var f File
	if err := json.Unmarshal(raw, &f); err != nil || len(f.License) == 0 || f.Signature == "" {
		return Claims{}, bad("not a license file (expected JSON with «license» and «signature»)")
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, f.License); err != nil {
		return Claims{}, bad("unreadable claims: %v", err)
	}
	sig, err := base64.StdEncoding.DecodeString(f.Signature)
	if err != nil || !ed25519.Verify(pub, compact.Bytes(), sig) {
		return Claims{}, bad("invalid signature: the file was altered or was not issued for this build")
	}
	var c Claims
	if err := json.Unmarshal(f.License, &c); err != nil {
		return Claims{}, bad("unreadable claims: %v", err)
	}
	if c.Format != Format {
		return Claims{}, bad("unsupported format %q (want %s)", c.Format, Format)
	}
	if err := c.check(); err != nil {
		return Claims{}, err
	}
	exp, _ := time.Parse("2006-01-02", c.Expires)
	if !now.UTC().Before(exp.AddDate(0, 0, 1)) {
		return c, bad("expired on %s for %s (license %s): ask for a renewal", c.Expires, c.Customer, c.ID)
	}
	return c, nil
}

// Has reports whether the license grants feature f.
func (c Claims) Has(f string) bool {
	for _, x := range c.Features {
		if x == f {
			return true
		}
	}
	return false
}

// Limit returns a limit (0 = unlimited).
func (c Claims) Limit(k string) int { return c.Limits[k] }

// Source says where the license comes from, in order: explicit file, env
// PAQUIDERMUS_LICENSE (the JSON itself), env PAQUIDERMUS_LICENSE_FILE, then
// ROOT/license.json.
func Load(explicit, root string) ([]byte, string, error) {
	if explicit != "" {
		b, err := os.ReadFile(explicit)
		return b, explicit, err
	}
	if v := os.Getenv("PAQUIDERMUS_LICENSE"); strings.TrimSpace(v) != "" {
		return []byte(v), "env PAQUIDERMUS_LICENSE", nil
	}
	p := os.Getenv("PAQUIDERMUS_LICENSE_FILE")
	if p == "" {
		p = root + string(os.PathSeparator) + "license.json"
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, p, bad("no license found (looked at %s; set --license, PAQUIDERMUS_LICENSE or PAQUIDERMUS_LICENSE_FILE)", p)
	}
	return b, p, err
}

// Check is what «serve» calls: dev builds (no embedded key) pass with ok=false
// and a warning; licensed builds need a valid license granting «server».
func Check(explicit, root string, now time.Time) (c Claims, licensed bool, err error) {
	pub, err := EmbeddedKey()
	if err != nil {
		return c, false, bad("this build has a broken vendor key: %v", err)
	}
	if pub == nil {
		return c, false, nil
	}
	return CheckWith(pub, explicit, root, now)
}

// CheckWith is Check with an explicit key (tests, vendor verify).
func CheckWith(pub ed25519.PublicKey, explicit, root string, now time.Time) (Claims, bool, error) {
	raw, src, err := Load(explicit, root)
	if err != nil {
		var le *Error
		if errors.As(err, &le) {
			return Claims{}, true, err
		}
		return Claims{}, true, bad("cannot read %s: %v", src, err)
	}
	c, err := Verify(raw, pub, now)
	if err != nil {
		return c, true, err
	}
	if !c.Has("server") {
		return c, true, bad("license %s does not include the «server» feature", c.ID)
	}
	return c, true, nil
}
