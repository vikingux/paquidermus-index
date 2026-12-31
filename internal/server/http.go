package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"paquidermus/internal/atomicfs"
	"path"
	"path/filepath"
	"strings"
	"time"

	"paquidermus/internal/digest"
	"paquidermus/internal/indice"
	"paquidermus/internal/lnd"
	"paquidermus/internal/mcp"
)

// Handler: the HTTP API.
//
//	GET  /healthz                     no auth
//	GET  /namespaces                  namespaces the token can read
//	POST /mcp/{ns}  (and /mcp)        MCP streamable HTTP, JSON responses
//	PUT  /ingest/{ns}/{path...}       raw body → inbox/path      (write)
//	POST /ingest/{ns}                 multipart files → inbox/   (write)
//	GET  /files/{ns}/{path...}        download, or JSON listing for folders (read)
//	GET  /status                      per readable namespace: blocks, vectors, embedding queue (read)
//	GET  /usage/{ns}?since=&until=    embeddings usage per day/provider for billing (admin)
func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"status": "ok", "version": indice.Version, "vectors": indice.VecDisponible})
	})
	m.HandleFunc("GET /namespaces", s.handleNamespaces)
	m.HandleFunc("/mcp", s.handleMCP)
	m.HandleFunc("/mcp/{ns}", s.handleMCP)
	m.HandleFunc("PUT /ingest/{ns}/{path...}", s.handlePut)
	m.HandleFunc("POST /ingest/{ns}", s.handleMultipart)
	m.HandleFunc("GET /files/{ns}/{path...}", s.handleFiles)
	m.HandleFunc("GET /status", s.handleStatus)
	m.HandleFunc("GET /usage/{ns}", s.handleUsage)
	return s.origin(m)
}

// origin rejects browser requests from origins not listed in allowed_origin (DNS-rebinding guard, MCP spec).
func (s *Server) origin(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" {
			ok := false
			for _, a := range s.Cfg.AllowedOrigins {
				if strings.EqualFold(strings.TrimRight(o, "/"), a) {
					ok = true
				}
			}
			if !ok {
				httpErr(w, 403, "origin not allowed (add allowed_origin to server.lnd)")
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", o)
			w.Header().Set("Vary", "Origin")
		}
		h.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	e.SetIndent("", " ")
	e.Encode(v)
}

func httpErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

// token authenticates the Bearer header; writes 401 and returns nil when missing or wrong.
func (s *Server) token(w http.ResponseWriter, r *http.Request) *Token {
	t := s.Cfg.Lookup(indice.BearerToken(r.Header.Get("Authorization")))
	if t == nil {
		w.Header().Set("WWW-Authenticate", `Bearer realm="paquidermus"`)
		httpErr(w, 401, "missing or invalid Bearer token")
	}
	return t
}

// allow: token + namespace scope; 403 hides whether the namespace exists.
func (s *Server) allow(w http.ResponseWriter, r *http.Request, ns, scope string) *Token {
	t := s.token(w, r)
	if t == nil {
		return nil
	}
	if !ValidNamespace(ns) || !t.Allows(ns, scope) {
		httpErr(w, 403, fmt.Sprintf("token %s has no %s access to namespace %q", t.Name, scope, ns))
		return nil
	}
	return t
}

func (s *Server) handleNamespaces(w http.ResponseWriter, r *http.Request) {
	t := s.token(w, r)
	if t == nil {
		return
	}
	type item struct {
		Name    string `json:"name"`
		Scope   string `json:"scope"`
		Vectors string `json:"vectors,omitempty"`
		Pending int    `json:"embed_pending,omitempty"`
	}
	out := []item{}
	for _, n := range s.diskNamespaces() {
		if t.Allows(n, ScopeRead) {
			it := item{Name: n, Scope: t.Scope}
			if ns := s.Existing(n); ns != nil {
				ns.ses.Mu.Lock()
				it.Vectors = ns.ses.WS.VectorsLabel()
				ns.ses.Mu.Unlock()
				if st, ok := s.Embed.Status(n); ok {
					it.Pending = st.PendingHigh + st.PendingLow + st.InFlight
				}
			}
			out = append(out, it)
		}
	}
	writeJSON(w, 200, map[string]any{"token": t.Name, "namespaces": out})
}

// NamespaceStatus: one entry of GET /status.
type NamespaceStatus struct {
	Name    string           `json:"name"`
	Blocks  int              `json:"blocks"`
	Vectors *indice.Coverage `json:"vectors,omitempty"`
	Queue   *QueueStatus     `json:"embed_queue,omitempty"`
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	t := s.token(w, r)
	if t == nil {
		return
	}
	out := []NamespaceStatus{}
	for _, name := range s.diskNamespaces() {
		if !t.Allows(name, ScopeRead) {
			continue
		}
		n := s.Existing(name)
		if n == nil {
			continue
		}
		n.ses.Mu.Lock()
		cov := n.ses.WS.Coverage()
		active := n.ses.WS.Emb.Activo
		n.ses.Mu.Unlock()
		st := NamespaceStatus{Name: name, Blocks: cov.Total}
		if indice.VecDisponible && (active || cov.Model != "") {
			st.Vectors = &cov
		}
		if q, ok := s.Embed.Status(name); ok {
			st.Queue = &q
		}
		out = append(out, st)
	}
	writeJSON(w, 200, map[string]any{"version": indice.Version, "vectors": indice.VecDisponible, "embed_workers": s.Cfg.EmbedWorkers, "namespaces": out})
}

// handleUsage: embeddings metering of one namespace (admin scope), for billing.
func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	if s.allow(w, r, ns, ScopeAdmin) == nil {
		return
	}
	since, until := r.URL.Query().Get("since"), r.URL.Query().Get("until")
	for _, d := range []string{since, until} {
		if d != "" {
			if _, err := time.Parse("2006-01-02", d); err != nil {
				httpErr(w, 400, "since/until must be YYYY-MM-DD")
				return
			}
		}
	}
	n, err := s.Open(ns)
	if err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	rep, err := indice.ReadUsage(n.Dir, since, until)
	if err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"namespace": ns, "since": since, "until": until, "usage": rep})
}

// handleMCP: streamable HTTP transport (spec 2025-06-18) without server-initiated streams:
// POST one JSON-RPC message (or a batch) → application/json; notifications → 202; GET → 405.
func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		httpErr(w, 405, "use POST (this server does not open SSE streams)")
		return
	}
	t := s.token(w, r)
	if t == nil {
		return
	}
	ns := r.PathValue("ns")
	if ns == "" {
		if len(t.Namespaces) != 1 || t.Namespaces[0] == "*" {
			httpErr(w, 400, "this token reaches several namespaces: use /mcp/<namespace>")
			return
		}
		ns = t.Namespaces[0]
	}
	if !ValidNamespace(ns) || !t.Allows(ns, ScopeRead) {
		httpErr(w, 403, fmt.Sprintf("token %s has no read access to namespace %q", t.Name, ns))
		return
	}
	n, err := s.Open(ns)
	if err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		httpErr(w, 413, "request too large")
		return
	}
	az := mcp.Authz{
		HTTP: true,
		Read: func(map[string]any) error { return nil }, // checked above
		Write: func(map[string]any) error {
			if !t.Allows(ns, ScopeAdmin) {
				return fmt.Errorf("admin scope required (token %s is %s)", t.Name, t.Scope)
			}
			return nil
		},
	}
	body = bytes.TrimSpace(body)
	if len(body) > 0 && body[0] == '[' {
		var msgs []json.RawMessage
		if json.Unmarshal(body, &msgs) != nil {
			httpErr(w, 400, "invalid JSON batch")
			return
		}
		var out []any
		for _, m := range msgs {
			if resp := n.ses.Handle(m, az); resp != nil {
				out = append(out, resp)
			}
		}
		if len(out) == 0 {
			w.WriteHeader(202)
			return
		}
		writeJSON(w, 200, out)
		return
	}
	resp := n.ses.Handle(body, az)
	if resp == nil {
		w.WriteHeader(202)
		return
	}
	writeJSON(w, 200, resp)
}

// SavedFile: one ingested original.
type SavedFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Mime   string `json:"mime"`
	Status string `json:"status"` // saved | unchanged | renamed | replaced
	Digest string `json:"digest,omitempty"`
}

var errBadPath = errors.New("invalid path: use relative names without «..» or hidden (dot) parts")

// cleanRel validates an upload or download path inside a namespace.
func cleanRel(p string) (string, error) {
	p = strings.TrimPrefix(filepath.ToSlash(p), "/")
	if p == "" {
		return "", nil
	}
	if len(p) > 512 || strings.ContainsAny(p, "\x00\\") {
		return "", errBadPath
	}
	c := path.Clean(p)
	for _, part := range strings.Split(c, "/") {
		if part == "" || part == ".." || strings.HasPrefix(part, ".") {
			return "", errBadPath
		}
	}
	return c, nil
}

// save streams body into inbox/rel through a temp file; same content → unchanged, other content →
// a «-2» name unless overwrite.
func (s *Server) save(n *Namespace, rel string, body io.Reader, overwrite bool) (SavedFile, error) {
	tmpDir := filepath.Join(n.Dir, indice.Dir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return SavedFile{}, err
	}
	f, err := os.CreateTemp(tmpDir, "up-*")
	if err != nil {
		return SavedFile{}, err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(f, h), body)
	f.Close()
	if err != nil {
		return SavedFile{}, err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	sf := SavedFile{Size: size, SHA256: sum, Status: "saved"}
	dst := filepath.Join(n.Dir, digest.InboxDir, filepath.FromSlash(rel))
	if old, err := os.Stat(dst); err == nil {
		if old.IsDir() {
			return sf, fmt.Errorf("%s is a folder", rel)
		}
		if sameFile(dst, sum) {
			sf.Status, sf.Path = "unchanged", digest.InboxDir+"/"+rel
			return s.describe(n, sf, dst), nil
		}
		if overwrite {
			sf.Status = "replaced"
		} else {
			ext := path.Ext(rel)
			base := strings.TrimSuffix(rel, ext)
			for i := 2; ; i++ {
				cand := fmt.Sprintf("%s-%d%s", base, i, ext)
				p := filepath.Join(n.Dir, digest.InboxDir, filepath.FromSlash(cand))
				if _, err := os.Stat(p); os.IsNotExist(err) {
					rel, dst, sf.Status = cand, p, "renamed"
					break
				} else if sameFile(p, sum) {
					sf.Status, sf.Path = "unchanged", digest.InboxDir+"/"+cand
					return s.describe(n, sf, p), nil
				}
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return sf, err
	}
	// Puerta P0: un .lnd con errores bloqueantes no entra en el índice. Se
	// valida el fichero ya escrito en tmp (antes del rename) para no dejar
	// nunca una versión a medias en inbox/.
	if err := p0Gate(rel, f.Name()); err != nil {
		return sf, err
	}
	if err := atomicfs.Rename(f.Name(), dst); err != nil {
		return sf, err
	}
	os.Chmod(dst, 0o644)
	sf.Path = digest.InboxDir + "/" + rel
	return s.describe(n, sf, dst), nil
}

// p0Gate aplica la puerta P0 a los .lnd: si el documento tiene errores
// bloqueantes (nivel "error": bloque sin cerrar, id duplicado, referencia rota,
// secreto en claro...), la ingesta se rechaza y no llega al índice. Los avisos
// (nivel "aviso"/"info") no bloquean: esa es la deuda que el trinquete
// .lnd-baseline maneja en el validador, no aquí.
func p0Gate(rel, tmpPath string) error {
	if !strings.EqualFold(path.Ext(rel), ".lnd") {
		return nil
	}
	b, err := os.ReadFile(tmpPath)
	if err != nil {
		return err
	}
	res := lnd.Validate(string(b), lnd.ValidateOpts{})
	var malos []string
	for _, d := range res.Diagnosticos {
		if d.Nivel == "error" {
			malos = append(malos, fmt.Sprintf("%s línea %d: %s %s", d.Codigo, d.Linea, d.Codigo, d.Mensaje))
			if len(malos) >= 5 {
				break
			}
		}
	}
	if len(malos) > 0 {
		return fmt.Errorf("P0: %s no entra en el índice: %s", rel, strings.Join(malos, "; "))
	}
	return nil
}

func (s *Server) describe(n *Namespace, sf SavedFile, p string) SavedFile {
	head := make([]byte, 512)
	if f, err := os.Open(p); err == nil {
		k, _ := io.ReadFull(f, head)
		head = head[:k]
		f.Close()
	}
	sf.Mime = digest.Mime(p, head)
	rel := strings.TrimPrefix(sf.Path, digest.InboxDir+"/")
	if r := digest.Match(digest.LoadRules(n.Dir), path.Base(rel)); r == nil || r.Mode != "skip" {
		sf.Digest = digest.DigestDir + "/" + rel + ".lnd"
	}
	return sf
}

func sameFile(p, sum string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)) == sum
}

func (s *Server) maxUpload() int64 { return s.Cfg.MaxUploadMB << 20 }

func (s *Server) ingestDone(w http.ResponseWriter, n *Namespace, files []SavedFile) {
	pr, err := s.Process(n)
	if err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 201, map[string]any{"namespace": n.Name, "files": files, "digest": pr.Digest, "indexed": pr.Scan.String()})
}

func (s *Server) handlePut(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	if s.allow(w, r, ns, ScopeWrite) == nil {
		return
	}
	rel, err := cleanRel(r.PathValue("path"))
	if err != nil || rel == "" {
		httpErr(w, 400, errBadPath.Error())
		return
	}
	n, err := s.Open(ns)
	if err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	sf, err := s.save(n, rel, http.MaxBytesReader(w, r.Body, s.maxUpload()), r.URL.Query().Get("overwrite") == "1")
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			httpErr(w, 413, fmt.Sprintf("file larger than max_upload_mb (%d MB)", s.Cfg.MaxUploadMB))
			return
		}
		httpErr(w, 400, err.Error())
		return
	}
	s.ingestDone(w, n, []SavedFile{sf})
}

func (s *Server) handleMultipart(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	if s.allow(w, r, ns, ScopeWrite) == nil {
		return
	}
	n, err := s.Open(ns)
	if err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.maxUpload())
	mr, err := r.MultipartReader()
	if err != nil {
		httpErr(w, 400, "expected multipart/form-data with file parts")
		return
	}
	dir, overwrite := "", r.URL.Query().Get("overwrite") == "1"
	if d := r.URL.Query().Get("dir"); d != "" {
		if dir, err = cleanRel(d); err != nil {
			httpErr(w, 400, err.Error())
			return
		}
	}
	var files []SavedFile
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			httpErr(w, 400, "multipart: "+err.Error())
			return
		}
		if part.FileName() == "" {
			part.Close()
			continue
		}
		sf, err := s.savePart(n, dir, part, overwrite)
		part.Close()
		if err != nil {
			httpErr(w, 400, err.Error())
			return
		}
		files = append(files, sf)
	}
	if len(files) == 0 {
		httpErr(w, 400, "no file parts")
		return
	}
	s.ingestDone(w, n, files)
}

func (s *Server) savePart(n *Namespace, dir string, part *multipart.Part, overwrite bool) (SavedFile, error) {
	name, err := cleanRel(path.Base(filepath.ToSlash(part.FileName())))
	if err != nil || name == "" {
		return SavedFile{}, errBadPath
	}
	if dir != "" {
		name = dir + "/" + name
	}
	return s.save(n, name, part, overwrite)
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	if s.allow(w, r, ns, ScopeRead) == nil {
		return
	}
	rel, err := cleanRel(r.PathValue("path"))
	if err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	if s.Existing(ns) == nil {
		httpErr(w, 404, "no such namespace")
		return
	}
	p := filepath.Join(s.Root, ns, filepath.FromSlash(rel))
	st, err := os.Stat(p)
	if err != nil {
		httpErr(w, 404, "not found")
		return
	}
	if st.IsDir() {
		type ent struct {
			Name  string `json:"name"`
			Dir   bool   `json:"dir,omitempty"`
			Size  int64  `json:"size"`
			MTime string `json:"mtime"`
		}
		es, _ := os.ReadDir(p)
		out := []ent{}
		for _, e := range es {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			if i, err := e.Info(); err == nil {
				out = append(out, ent{e.Name(), e.IsDir(), i.Size(), i.ModTime().UTC().Format(time.RFC3339)})
			}
		}
		writeJSON(w, 200, map[string]any{"namespace": ns, "path": rel, "entries": out})
		return
	}
	f, err := os.Open(p)
	if err != nil {
		httpErr(w, 404, "not found")
		return
	}
	defer f.Close()
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	if strings.HasSuffix(p, ".lnd") || strings.HasSuffix(p, ".md") {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
}
