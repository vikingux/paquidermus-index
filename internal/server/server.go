package server

import (
	"context"
	"fmt"
	"io"
	"os"
	"paquidermus/internal/atomicfs"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"paquidermus/internal/digest"
	"paquidermus/internal/indice"
	"paquidermus/internal/mcp"
)

// TemplateFile: optional config.lnd copied into every new namespace (e.g. shared embeddings settings).
const TemplateFile = "config.template.lnd"

const vfsDoc = `---
name: paquidermus-namespace
description: One Paquidermus namespace. Dropped files and their .lnd digests, indexed for search.
---

# Virtual Filesystem

| Path | Description |
|---|---|
| ` + "`/inbox/`" + ` | Originals as dropped (upload with PUT /ingest/<ns>/<path>). Never modified by the server. |
| ` + "`/digest/`" + ` | One .lnd per original: a ` + "`@fuente`" + ` block (mime, size, sha256) and ` + "`@nota`" + ` text chunks. Rebuilt when the original changes. |
| ` + "`/*.lnd`" + ` | Any other .lnd file placed here is indexed as is. |

Search with the MCP tools at /mcp/<ns> (context, search, get, changes). Read a file with GET /files/<ns>/<path>.
`

// EnsureNamespace creates root/name with inbox/, digest/, VFS.md and an initialized workspace.
func EnsureNamespace(root, name string) (string, error) {
	if !ValidNamespace(name) {
		return "", fmt.Errorf("invalid namespace %q", name)
	}
	dir := filepath.Join(root, name)
	for _, d := range []string{digest.InboxDir, digest.DigestDir, indice.Dir} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			return "", err
		}
	}
	cfg := filepath.Join(dir, indice.Dir, "config.lnd")
	if _, err := os.Stat(cfg); os.IsNotExist(err) {
		if b, err := os.ReadFile(filepath.Join(root, TemplateFile)); err == nil {
			atomicfs.WriteFile(cfg, b, 0o644)
		}
	}
	vfs := filepath.Join(dir, "VFS.md")
	if _, err := os.Stat(vfs); os.IsNotExist(err) {
		atomicfs.WriteFile(vfs, []byte(vfsDoc), 0o644)
	}
	w, err := indice.Init(dir)
	if err != nil {
		return "", err
	}
	return dir, w.Cerrar()
}

// Namespace: an open workspace and its MCP session (Session.Mu serializes all DB work).
type Namespace struct {
	Name, Dir string
	ses       *mcp.Session
	cache     map[string]string
}

// Server state.
type Server struct {
	Root string
	Cfg  *Config
	Log  io.Writer
	mu   sync.Mutex
	ns   map[string]*Namespace
	// Embed: the shared embedding queue (vec build).
	Embed *EmbedQueue
}

// New loads root/server.lnd and opens every namespace folder plus the ones named by tokens.
func New(root string) (*Server, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	cfg, err := LoadConfig(root)
	if err != nil {
		return nil, err
	}
	s := &Server{Root: root, Cfg: cfg, Log: os.Stderr, ns: map[string]*Namespace{}}
	s.Embed = newEmbedQueue(s, cfg.EmbedWorkers)
	s.Embed.start()
	for _, w := range cfg.Warnings {
		s.logf("warning: %s", w)
	}
	for _, t := range cfg.Tokens {
		for _, n := range t.Namespaces {
			if n != "*" {
				if _, err := EnsureNamespace(root, n); err != nil {
					return nil, err
				}
			}
		}
	}
	for _, n := range s.diskNamespaces() {
		if _, err := s.Open(n); err != nil {
			s.logf("namespace %s: %v", n, err)
		}
	}
	return s, nil
}

func (s *Server) logf(f string, a ...any) {
	fmt.Fprintf(s.Log, "%s %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(f, a...))
}

func (s *Server) diskNamespaces() []string {
	es, _ := os.ReadDir(s.Root)
	var out []string
	for _, e := range es {
		if e.IsDir() && ValidNamespace(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// Open returns the namespace, opening (and creating) it on first use; it is processed once.
func (s *Server) Open(name string) (*Namespace, error) {
	s.mu.Lock()
	n, ok := s.ns[name]
	s.mu.Unlock()
	if ok {
		return n, nil
	}
	dir, err := EnsureNamespace(s.Root, name)
	if err != nil {
		return nil, err
	}
	w, err := indice.Abrir(dir)
	if err != nil {
		return nil, err
	}
	n = &Namespace{Name: name, Dir: dir, ses: &mcp.Session{WS: w, NoRefresh: true}, cache: map[string]string{}}
	n.ses.EmbedHook = func(ws *indice.Workspace, regenerate bool) (string, error) {
		msg, err := s.Embed.planLocked(n, regenerate)
		if err == nil && msg == "" {
			msg = "nothing to embed: vectors " + ws.VectorsLabel()
		}
		return msg + " (runs in the background; see stats or GET /status)", err
	}
	n.ses.StatsHook = func(ws *indice.Workspace) any {
		st, _ := s.Embed.Status(n.Name)
		return map[string]any{"vectors": ws.VectorsLabel(), "queue": st}
	}
	s.mu.Lock()
	if old, ok := s.ns[name]; ok { // lost a race
		s.mu.Unlock()
		w.Cerrar()
		return old, nil
	}
	s.ns[name] = n
	s.mu.Unlock()
	if pr, err := s.Process(n); err != nil || !pr.changed() {
		s.Embed.Kick(n) // resume after a restart: whatever has no current vector is queued again
	}
	return n, nil
}

// Existing returns an already known namespace (no creation).
func (s *Server) Existing(name string) *Namespace {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ns[name]
}

// Names: open namespaces, sorted.
func (s *Server) Names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for k := range s.ns {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ProcessResult: what one digest + scan pass did.
type ProcessResult struct {
	Digest digest.Result  `json:"digest"`
	Scan   indice.Resumen `json:"scan"`
}

func (pr ProcessResult) changed() bool {
	return pr.Digest.Changed() || pr.Scan.Nuevos+pr.Scan.Cambiados+pr.Scan.Borrados > 0
}

// Process digests the inbox and rescans the namespace; embeddings run in the background.
func (s *Server) Process(n *Namespace) (ProcessResult, error) {
	n.ses.Mu.Lock()
	var pr ProcessResult
	var err error
	pr.Digest, err = digest.Run(n.Dir, digest.Options{ChunkChars: s.Cfg.ChunkChars, ChunkSolape: s.Cfg.ChunkSolape, MaxBytes: s.Cfg.DigestMaxMB << 20, Cache: n.cache})
	if err == nil {
		pr.Scan, err = n.ses.WS.Scan(".", false)
	}
	n.ses.Mu.Unlock()
	for _, e := range pr.Digest.Errors {
		s.logf("%s digest: %s", n.Name, e)
	}
	if err != nil {
		s.logf("%s: %v", n.Name, err)
		return pr, err
	}
	if pr.changed() {
		s.logf("%s: digest +%d -%d · %s", n.Name, len(pr.Digest.Written), len(pr.Digest.Removed), pr.Scan)
		s.kickEmbed(n)
	}
	return pr, nil
}

// kickEmbed queues the namespace's pending blocks (vec build, «embeddings: yes»); never blocks on the endpoint.
func (s *Server) kickEmbed(n *Namespace) { s.Embed.Kick(n) }

// Watch reprocesses a namespace after file events (debounced) and on every poll tick.
func (s *Server) Watch(ctx context.Context) error {
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer fw.Close()
	add := func(dir string) {
		filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			if p != s.Root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			fw.Add(p)
			return nil
		})
	}
	add(s.Root)
	timers := map[string]*time.Timer{}
	fire := make(chan string, 64)
	var tick <-chan time.Time
	if s.Cfg.Poll > 0 {
		t := time.NewTicker(s.Cfg.Poll)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-fw.Events:
			if !ok {
				return nil
			}
			rel, err := filepath.Rel(s.Root, ev.Name)
			if err != nil || strings.HasPrefix(rel, "..") {
				continue
			}
			parts := strings.Split(filepath.ToSlash(rel), "/")
			name := parts[0]
			if !ValidNamespace(name) {
				continue
			}
			hidden := false
			for _, p := range parts[1:] {
				if strings.HasPrefix(p, ".") {
					hidden = true
				}
			}
			if hidden {
				continue
			}
			if ev.Op&fsnotify.Create != 0 {
				if st, err := os.Stat(ev.Name); err == nil && st.IsDir() {
					add(ev.Name)
				}
			}
			if t := timers[name]; t != nil {
				t.Stop()
			}
			timers[name] = time.AfterFunc(s.Cfg.Debounce, func() { fire <- name })
		case err := <-fw.Errors:
			s.logf("watch: %v", err)
		case name := <-fire:
			if n, err := s.Open(name); err == nil {
				s.Process(n)
			}
		case <-tick:
			for _, name := range s.diskNamespaces() {
				if n, err := s.Open(name); err == nil {
					s.Process(n)
				}
			}
		}
	}
}

// Close stops the embedding workers and closes every workspace.
func (s *Server) Close() {
	s.Embed.stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range s.ns {
		n.ses.Mu.Lock()
		n.ses.WS.Cerrar()
		n.ses.Mu.Unlock()
	}
}
