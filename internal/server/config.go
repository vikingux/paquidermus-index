// Package server runs «paquidermus serve»: many namespaces (one workspace each) under a root,
// MCP over streamable HTTP with scoped Bearer tokens, file ingest and a watcher.
package server

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"paquidermus/internal/atomicfs"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"paquidermus/internal/indice"
	"paquidermus/internal/lnd"
)

// ConfigFile lives at the root of the data folder.
const ConfigFile = "server.lnd"

// Scopes, each including the previous one.
const (
	ScopeRead  = "read"  // MCP read tools, list and download files
	ScopeWrite = "write" // + ingest (upload) into the namespace inbox
	ScopeAdmin = "admin" // + admin MCP tools (scan, embed, index, verify)
)

var rank = map[string]int{ScopeRead: 1, ScopeWrite: 2, ScopeAdmin: 3}

// Token: one «@token NAME» block. Only the sha256 (or a secret://env ref) is stored.
type Token struct {
	Name       string
	Hash       string // sha256 hex, resolved at load
	Namespaces []string
	Scope      string
}

// Allows: the token reaches ns with at least scope.
func (t *Token) Allows(ns, scope string) bool {
	if rank[t.Scope] < rank[scope] {
		return false
	}
	for _, n := range t.Namespaces {
		if n == "*" || n == ns {
			return true
		}
	}
	return false
}

// Config: the @config server block plus the tokens.
type Config struct {
	Listen         string
	MaxUploadMB    int64
	Poll           time.Duration
	Debounce       time.Duration
	AllowedOrigins []string
	ChunkChars     int
	ChunkSolape    int // solape entre trozos del digest (0 = ChunkChars/4; -1 = sin solape)
	DigestMaxMB    int64
	EmbedWorkers   int // embedding workers shared by all namespaces (per-endpoint limits still apply)
	Tokens         []Token
	Warnings       []string
}

var reNS = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// ValidNamespace: lowercase letters, digits, «-» and «_», up to 63 chars.
func ValidNamespace(s string) bool { return reNS.MatchString(s) }

const defaultConfig = `# Paquidermus server
Settings for «paquidermus serve». Each folder under this root is a namespace (one workspace: inbox/ for dropped files, digest/ for their .lnd digests, any other .lnd files). Tokens are scoped to namespaces and to read, write (read + upload) or admin (write + admin tools). Only sha256 hashes or secret://env/VAR references live here, never a plain token.

// perfil: lnd-1.1 · ámbito: paquidermus/server

@config server
listen: :8080
max_upload_mb: 100
poll: 60s
debounce: 500ms
digest_chunk_chars: 1500
digest_chunk_solape: 375
digest_max_mb: 2
embed_workers: 2
// allowed_origin: https://app.example.com
@@

Add tokens with «paquidermus serve token new NAME --ns a,b --access read|write|admin», or by hand:

// @token agent-a
// hash: secret://env/PQ_TOKEN_AGENT_A
// namespaces: alpha, shared
// access: write
// @@
`

// LoadConfig reads root/server.lnd, creating it with defaults when missing.
func LoadConfig(root string) (*Config, error) {
	p := filepath.Join(root, ConfigFile)
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		if err := os.MkdirAll(root, 0o755); err != nil {
			return nil, err
		}
		if err := atomicfs.WriteFile(p, []byte(defaultConfig), 0o600); err != nil {
			return nil, err
		}
		b = []byte(defaultConfig)
	} else if err != nil {
		return nil, err
	}
	return ParseConfig(string(b))
}

// ParseConfig parses the server.lnd text.
func ParseConfig(src string) (*Config, error) {
	c := &Config{Listen: ":8080", MaxUploadMB: 100, Poll: 60 * time.Second, Debounce: 500 * time.Millisecond, ChunkChars: 1500, DigestMaxMB: 2, EmbedWorkers: 2}
	warn := func(f string, a ...any) { c.Warnings = append(c.Warnings, fmt.Sprintf(f, a...)) }
	dur := func(k, v string, d *time.Duration) {
		x, err := time.ParseDuration(strings.TrimSpace(v))
		if err != nil || x < 0 {
			warn("%s %q is not a duration; using %s", k, v, *d)
			return
		}
		*d = x
	}
	for _, bl := range lnd.Parse(src).Bloques {
		switch bl.Tipo {
		case "config":
			for _, p := range bl.Props {
				v := strings.TrimSpace(p.V)
				switch p.K {
				case "listen":
					c.Listen = v
				case "max_upload_mb":
					fmt.Sscan(v, &c.MaxUploadMB)
				case "poll":
					dur(p.K, v, &c.Poll)
				case "debounce":
					dur(p.K, v, &c.Debounce)
				case "allowed_origin":
					c.AllowedOrigins = append(c.AllowedOrigins, strings.TrimRight(v, "/"))
				case "digest_chunk_chars":
					fmt.Sscan(v, &c.ChunkChars)
				case "digest_chunk_solape":
					if _, err := fmt.Sscan(v, &c.ChunkSolape); err != nil {
						warn("digest_chunk_solape %q must be a number; using 375", v)
					}
				case "digest_max_mb":
					fmt.Sscan(v, &c.DigestMaxMB)
				case "embed_workers":
					if _, err := fmt.Sscan(v, &c.EmbedWorkers); err != nil || c.EmbedWorkers < 1 {
						warn("embed_workers %q must be a number ≥ 1; using 2", v)
						c.EmbedWorkers = 2
					}
				default:
					warn("unknown server key %q is ignored", p.K)
				}
			}
		case "token":
			acc := bl.Get("access")
			if acc == "" {
				acc = bl.Get("scope")
			}
			t := Token{Name: bl.ID, Scope: strings.ToLower(strings.TrimSpace(acc))}
			if t.Scope == "" {
				t.Scope = ScopeRead
			}
			if rank[t.Scope] == 0 {
				warn("token %s: unknown access %q (read, write or admin), token disabled", t.Name, t.Scope)
				continue
			}
			for _, n := range strings.FieldsFunc(bl.Get("namespaces"), func(r rune) bool { return r == ',' || r == ' ' }) {
				if n == "*" || ValidNamespace(n) {
					t.Namespaces = append(t.Namespaces, n)
				} else {
					warn("token %s: invalid namespace %q ignored", t.Name, n)
				}
			}
			h, err := indice.HashConfig("token "+t.Name, bl.Get("hash"))
			if err != nil {
				warn("token %s disabled: %v", t.Name, err)
				continue
			}
			t.Hash = h
			c.Tokens = append(c.Tokens, t)
		}
	}
	return c, nil
}

// Lookup returns the token matching a presented Bearer value, or nil.
func (c *Config) Lookup(presented string) *Token {
	if presented == "" {
		return nil
	}
	var found *Token
	for i := range c.Tokens {
		if indice.TokenMatches(presented, c.Tokens[i].Hash) {
			found = &c.Tokens[i] // keep looping: constant work per request
		}
	}
	return found
}

// NewToken appends a «@token» block to root/server.lnd and returns the plain token (shown once).
func NewToken(root, name string, namespaces []string, scope string) (string, error) {
	if !reNS.MatchString(name) {
		return "", fmt.Errorf("token name %q: use lowercase letters, digits, - and _", name)
	}
	if rank[scope] == 0 {
		return "", fmt.Errorf("access must be read, write or admin")
	}
	if len(namespaces) == 0 {
		return "", fmt.Errorf("give at least one namespace with --ns (or * for all)")
	}
	for _, n := range namespaces {
		if n != "*" && !ValidNamespace(n) {
			return "", fmt.Errorf("invalid namespace %q", n)
		}
	}
	c, err := LoadConfig(root)
	if err != nil {
		return "", err
	}
	for _, t := range c.Tokens {
		if t.Name == name {
			return "", fmt.Errorf("token %s already exists: remove its block from %s first", name, ConfigFile)
		}
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := "pq_" + hex.EncodeToString(b)
	blk := fmt.Sprintf("\n@token %s\nhash: sha256:%s\nnamespaces: %s\naccess: %s\n@@\n", name, indice.HashToken(tok), strings.Join(namespaces, ", "), scope)
	f, err := os.OpenFile(filepath.Join(root, ConfigFile), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.WriteString(blk); err != nil {
		return "", err
	}
	for _, n := range namespaces {
		if n != "*" {
			if _, err := EnsureNamespace(root, n); err != nil {
				return "", err
			}
		}
	}
	return tok, nil
}
