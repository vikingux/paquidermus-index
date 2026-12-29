package indice

// Admin operations shared by the CLI and MCP: schema update, token, search mode selection.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"paquidermus/internal/atomicfs"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"paquidermus/internal/lnd"
)

// ReadSource reads a local path or an https URL (http is refused).
func ReadSource(s string) (string, error) {
	if strings.HasPrefix(s, "http://") {
		return "", fmt.Errorf("https only")
	}
	if strings.HasPrefix(s, "https://") {
		c := http.Client{Timeout: 20 * time.Second}
		r, err := c.Get(s)
		if err != nil {
			return "", err
		}
		defer r.Body.Close()
		if r.StatusCode != 200 {
			return "", fmt.Errorf("%s: HTTP %d", s, r.StatusCode)
		}
		b, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		return string(b), err
	}
	b, err := os.ReadFile(s)
	return string(b), err
}

// SchemaUpdate validates src, writes it as the workspace schema layer and reopens (re-derives). Returns definitions and the reopened workspace.
func SchemaUpdate(raiz, src, nombre string) (int, *Workspace, error) {
	d := lnd.Parse(src)
	n := 0
	for _, b := range d.Bloques {
		if b.Canon == "type" || b.Canon == "field" || b.Canon == "schema" {
			n++
		}
	}
	if n == 0 {
		return 0, nil, fmt.Errorf("%s has no @esquema, @tipo or @campo blocks", nombre)
	}
	for _, x := range d.Diags {
		if x.Nivel == "error" {
			return 0, nil, fmt.Errorf("%s:%d %s %s", nombre, x.Linea, x.Codigo, x.Msg)
		}
	}
	if err := atomicfs.WriteFile(filepath.Join(raiz, Dir, "esquema.lnd"), []byte(src), 0o644); err != nil {
		return 0, nil, err
	}
	w, err := Abrir(raiz)
	return n, w, err
}

// ---- MCP token ----

// ErrNoToken: mutating tools are disabled until a token is configured.
var ErrNoToken = errors.New("mutating tools are disabled: no mcp_token in .paquidermus/config.lnd (run «paquidermus token new»)")

// ErrBadToken: missing or wrong token.
var ErrBadToken = errors.New("unauthorized: missing or invalid token")

// Auth levels for mcp_auth_read / mcp_auth_write.
const (
	AuthNone  = "none"
	AuthToken = "token"
)

// nivelAuth parses a level; anything unknown falls back to the safe «token» with a warning.
func nivelAuth(k, v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == AuthNone || v == AuthToken {
		return v
	}
	fmt.Fprintf(os.Stderr, "warning: %s: unknown value %q, using «token»\n", k, v)
	return AuthToken
}

// ErrReadDisabled: mcp_auth_read is token but no token is configured.
var ErrReadDisabled = errors.New("read tools are disabled: mcp_auth_read is «token» but neither mcp_token_read nor mcp_token is configured (run «paquidermus token new --read»)")

// tokenHash returns the expected sha256 (hex) of the write token.
func (w *Workspace) tokenHash() (string, error) { return hashConfig("mcp_token", w.MCPToken) }

// hashConfig: «sha256:HEX» or «secret://env/VAR» / «secret://VAR» (env var holding the plain token).
func hashConfig(key, v string) (string, error) {
	v = strings.TrimSpace(v)
	switch {
	case v == "":
		return "", ErrNoToken
	case strings.HasPrefix(v, "sha256:"):
		h := strings.ToLower(strings.TrimPrefix(v, "sha256:"))
		if len(h) != 64 {
			return "", fmt.Errorf("%s: sha256 must be 64 hex chars", key)
		}
		return h, nil
	case strings.HasPrefix(v, "secret://"):
		name := strings.TrimPrefix(strings.TrimPrefix(v, "secret://"), "env/")
		plain := os.Getenv(name)
		if plain == "" {
			return "", fmt.Errorf("%s: env var %s is empty", key, name)
		}
		return HashToken(plain), nil
	}
	return "", fmt.Errorf("%s must be «sha256:HEX» or «secret://env/VAR», never the plain token", key)
}

// HashToken: sha256 hex of a token.
func HashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func igual(presented, want string) bool {
	got := HashToken(strings.TrimSpace(presented))
	return presented != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// AuthorizeWrite: admin tools. «none» allows everything; «token» needs the write token (disabled without one).
func (w *Workspace) AuthorizeWrite(presented string) error {
	if w.MCPAuthWrite == AuthNone {
		return nil
	}
	return w.Authorize(presented)
}

// AuthorizeRead: read tools and the automatic refresh. «none» is open; «token» accepts the read token or the write token.
func (w *Workspace) AuthorizeRead(presented string) error {
	if w.MCPAuthRead != AuthToken {
		return nil
	}
	wr, errW := w.tokenHash()
	rd, errR := hashConfig("mcp_token_read", w.MCPTokenRead)
	if errW != nil && errR != nil {
		if errW == ErrNoToken && errR == ErrNoToken {
			return ErrReadDisabled
		}
		if errR != ErrNoToken {
			return errR
		}
		return errW
	}
	ok := false
	if errW == nil && igual(presented, wr) {
		ok = true
	}
	if errR == nil && igual(presented, rd) {
		ok = true
	}
	if !ok {
		return ErrBadToken
	}
	return nil
}

// StartupWarnings: printed by the MCP server on start.
func (w *Workspace) StartupWarnings() []string {
	var out []string
	if w.MCPAuthWrite == AuthNone {
		out = append(out, "warning: mcp_auth_write is «none»: any MCP client can run admin tools (scan, embed, schema_update, index, verify)")
	}
	if w.MCPToken != "" && !strings.HasPrefix(w.MCPToken, "vault://") {
		out = append(out, "warning: LND-DEP-001: «mcp_token:» is deprecated in lnd-1.2; migrate to an encrypted @baul block with handle_id: vault://...")
	}
	return out
}

// Authorize checks a presented token in constant time. Usable by stdio (param/env) and a future HTTP transport (Authorization: Bearer).
func (w *Workspace) Authorize(presented string) error {
	want, err := w.tokenHash()
	if err != nil {
		return err
	}
	if !igual(presented, want) {
		return ErrBadToken
	}
	return nil
}

// BearerToken extracts the token from an «Authorization: Bearer X» header value.
func BearerToken(h string) string {
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// NewToken generates the write token, stores only its sha256 in config.lnd and returns the plain token (shown once).
func (w *Workspace) NewToken() (string, error) { return w.newToken("mcp_token") }

// NewReadToken: same for the read-only token (mcp_token_read).
func (w *Workspace) NewReadToken() (string, error) { return w.newToken("mcp_token_read") }

func (w *Workspace) newToken(key string) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := "pqd_" + hex.EncodeToString(b)
	p := filepath.Join(w.Raiz, Dir, "config.lnd")
	src, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	s := regexp.MustCompile(`(?m)^`+key+`:.*\n`).ReplaceAllString(string(src), "")
	line := key + ": sha256:" + HashToken(tok) + "\n"
	i := -1
	if m := regexp.MustCompile(`(?m)^@config\b`).FindStringIndex(s); m != nil {
		i = m[0]
	}
	if i < 0 {
		s += "\n@config paquidermus\n" + line + "@@\n"
	} else {
		j := strings.Index(s[i:], "\n")
		s = s[:i+j+1] + line + s[i+j+1:]
	}
	if err := atomicfs.WriteFile(p, []byte(s), 0o600); err != nil {
		return "", err
	}
	if key == "mcp_token" {
		w.MCPToken = "sha256:" + HashToken(tok)
	} else {
		w.MCPTokenRead = "sha256:" + HashToken(tok)
	}
	return tok, nil
}

// ---- search mode ----

// Search modes reported in output and the MCP «mode» field.
const (
	ModeHybrid     = "hybrid"
	ModeKeyword    = "keyword"
	ModeKeywordAny = "keyword-any" // no result matched all words; any word
	ModeFilters    = "filters"
)

// VectorsLabel: «embedded/total» for search and context output ("" when vectors are not in use).
func (w *Workspace) VectorsLabel() string {
	if !VecDisponible {
		return ""
	}
	c := w.Coverage()
	if !w.Emb.Activo && c.Model == "" {
		return ""
	}
	return c.String()
}

// Search: hybrid when vectors exist for the configured model and the endpoint answers; otherwise silent keyword fallback.
// keyword forces BM25; hybrid forces hybrid (error if unavailable).
func (w *Workspace) buscar(ctx context.Context, e Embebedor, f Filtro, keyword, hybrid bool) ([]Resultado, string, error) {
	if !keyword && strings.TrimSpace(f.Texto) != "" && VecDisponible && e != nil {
		m, _ := w.ModeloVectores()
		cov := w.Coverage()
		if m != "" && m == e.Nombre() && cov.Embedded > 0 || hybrid {
			c, cancel := context.WithTimeout(ctx, 3*time.Second)
			res, mode, err := w.ConsultaHibrida(c, e, f)
			cancel()
			if err == nil && mode == ModeHybrid && cov.Embedded < cov.Total {
				mode = ModeHybridPartial // blocks without a vector yet are still found by keyword
			}
			if err == nil || hybrid {
				w.anclar(res)
				return res, mode, err
			}
		}
	}
	if hybrid && !VecDisponible {
		return nil, "", ErrSinVec
	}
	res, modo, err := w.Consulta(f)
	w.anclar(res)
	switch modo {
	case "OR":
		modo = ModeKeywordAny
	case "filtros":
		modo = ModeFilters
	default:
		modo = ModeKeyword
	}
	return res, modo, err
}

// HashConfig exposes the token-config parser («sha256:HEX» or «secret://env/VAR») to the server.
func HashConfig(key, v string) (string, error) { return hashConfig(key, v) }

// TokenMatches: constant-time check of a presented token against a sha256 hex.
func TokenMatches(presented, wantHex string) bool { return igual(presented, wantHex) }
