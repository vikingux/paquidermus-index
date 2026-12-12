//go:build vec

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"paquidermus/internal/indice"
)

// embedMock: OpenAI-compatible /v1 endpoint. Document texts (they start with «@») take `delay`;
// query embeddings answer at once. It records, per request, the namespace of the texts (ids «<ns>-n<i>»).
type embedMock struct {
	delay    time.Duration
	mu       sync.Mutex
	order    []string // namespace of each document request, in arrival order
	ids      []string // every document id embedded
	inflight atomic.Int32
	peak     atomic.Int32
	srv      *httptest.Server
}

var idRe = regexp.MustCompile(`@nota ([a-z]+)-(n\d+)`)

func newEmbedMock(t *testing.T, delay time.Duration) *embedMock {
	m := &embedMock{delay: delay}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Input []string `json:"input"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		doc := len(in.Input) > 0 && strings.HasPrefix(in.Input[0], "@")
		if doc {
			c := m.inflight.Add(1)
			for {
				p := m.peak.Load()
				if c <= p || m.peak.CompareAndSwap(p, c) {
					break
				}
			}
			m.mu.Lock()
			if g := idRe.FindStringSubmatch(in.Input[0]); g != nil {
				m.order = append(m.order, g[1])
			}
			for _, s := range in.Input {
				if g := idRe.FindStringSubmatch(s); g != nil {
					m.ids = append(m.ids, g[1]+"-"+g[2])
				}
			}
			m.mu.Unlock()
			time.Sleep(m.delay)
			m.inflight.Add(-1)
		}
		var d []map[string]any
		for i, s := range in.Input {
			v := make([]float32, 8)
			for j, c := range strings.ToLower(s) {
				v[(j+int(c))%8] += 1
			}
			d = append(d, map[string]any{"index": i, "embedding": v})
		}
		json.NewEncoder(w).Encode(map[string]any{"data": d, "usage": map[string]any{"prompt_tokens": 3 * len(in.Input)}})
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *embedMock) snapshot() ([]string, []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.order...), append([]string(nil), m.ids...)
}

// embedEnv: a server whose namespaces embed against m, with n blocks each, `workers` workers.
func embedEnv(t *testing.T, m *embedMock, workers, batch int, extra string, blocks map[string]int) *env {
	t.Helper()
	e := setup(t)
	tpl := fmt.Sprintf("# Config\n\n@config paquidermus\nextension: .lnd\nembeddings: yes\nembeddings_url: %s/v1\nembeddings_model: m\nembeddings_batch: %d\n%s@@\n", m.srv.URL, batch, extra)
	os.WriteFile(filepath.Join(e.root, TemplateFile), []byte(tpl), 0o644)
	for ns := range blocks { // setup() may have created the namespace already: set its config too
		os.MkdirAll(filepath.Join(e.root, ns, indice.Dir), 0o755)
		os.WriteFile(filepath.Join(e.root, ns, indice.Dir, "config.lnd"), []byte(tpl), 0o644)
	}
	for ns, n := range blocks {
		writeBlocks(t, e.root, ns, "notes.lnd", 0, n)
	}
	// setup() already opened namespaces with the default config: start a fresh server on the same root,
	// with embed_workers set in server.lnd (New opens the namespaces on disk and queues their backfill)
	e.ts.Close()
	e.s.Close()
	setServerKey(t, e.root, fmt.Sprintf("embed_workers: %d", workers))
	s, err := New(e.root)
	if err != nil {
		t.Fatal(err)
	}
	s.Log = io.Discard
	e.s = s
	e.ts = httptest.NewServer(s.Handler())
	t.Cleanup(func() { e.ts.Close(); s.Close() })
	return e
}

func setServerKey(t *testing.T, root, line string) {
	t.Helper()
	p := filepath.Join(root, ConfigFile)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, "@config server\n") {
		src = "@config server\n@@\n\n" + src
	}
	src = strings.Replace(src, "@config server\n", "@config server\n"+line+"\n", 1)
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeBlocks(t *testing.T, root, ns, file string, from, n int) {
	t.Helper()
	var b strings.Builder
	b.WriteString("# Notes\n\n")
	for i := from; i < from+n; i++ {
		fmt.Fprintf(&b, "@nota %s-n%d\ntitulo: Note %d about the wombat ledger\n@@\n\n", ns, i, i)
	}
	p := filepath.Join(root, ns, "inbox", file)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func waitIdle(t *testing.T, s *Server, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !s.Embed.Idle() {
		if time.Now().After(deadline) {
			t.Fatal("embed queue did not drain")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestQueueQueriesNeverWait(t *testing.T) {
	m := newEmbedMock(t, 300*time.Millisecond)
	e := embedEnv(t, m, 2, 2, "", map[string]int{"alpha": 12})
	t0 := time.Now()
	if _, err := e.s.Open("alpha"); err != nil {
		t.Fatal(err)
	}
	r := e.tok["reader-a"]
	modes := map[string]bool{}
	worst := time.Duration(0)
	for time.Since(t0) < 10*time.Second {
		q0 := time.Now()
		txt, isErr, _ := e.tool("alpha", r, "search", map[string]any{"text": "wombat ledger"})
		worst = max(worst, time.Since(q0))
		if isErr {
			t.Fatal(txt)
		}
		var out struct{ Mode, Vectors string }
		json.Unmarshal([]byte(txt), &out)
		modes[out.Mode] = true
		if out.Mode == indice.ModeHybridPartial && !regexp.MustCompile(`^([1-9]|1[01])/12$`).MatchString(out.Vectors) {
			t.Fatalf("partial vectors label %q", out.Vectors)
		}
		if out.Mode == indice.ModeHybrid {
			if out.Vectors != "12/12" {
				t.Fatalf("hybrid with %q", out.Vectors)
			}
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Logf("worst search latency while embedding: %s (one document batch takes %s)", worst, m.delay)
	if !modes[indice.ModeHybridPartial] || !modes[indice.ModeHybrid] {
		t.Fatalf("modes seen: %v", modes)
	}
	if worst > 250*time.Millisecond {
		t.Fatalf("a search waited %s for the embedder", worst)
	}
	// /v1 default: one request in flight per endpoint even with 2 workers
	if m.peak.Load() != 1 {
		t.Fatalf("peak in flight %d, want 1", m.peak.Load())
	}
	// /status and /namespaces expose coverage and queue
	code, out := e.do("GET", "/status", r, nil, "")
	if code != 200 || !regexp.MustCompile(`"embedded":\s*12`).MatchString(out) || !strings.Contains(out, `"embed_queue"`) || !regexp.MustCompile(`"embed_workers":\s*2`).MatchString(out) {
		t.Fatalf("/status: %d %s", code, out)
	}
	if _, out := e.do("GET", "/namespaces", r, nil, ""); !regexp.MustCompile(`"vectors":\s*"12/12"`).MatchString(out) {
		t.Fatalf("/namespaces: %s", out)
	}
	if txt, _, _ := e.tool("alpha", r, "stats", nil); !strings.Contains(txt, `"embeddings"`) || !regexp.MustCompile(`"stored_since_start":\s*12`).MatchString(txt) {
		t.Fatalf("stats: %s", txt)
	}
	// usage: admin only, counts the 6 document batches
	if c, _ := e.do("GET", "/usage/alpha", r, nil, ""); c != 403 {
		t.Fatalf("reader on /usage: %d", c)
	}
	if c, _ := e.do("GET", "/usage/alpha?since=yesterday", e.tok["admin-a"], nil, ""); c != 400 {
		t.Fatalf("bad date: %d", c)
	}
	c, out := e.do("GET", "/usage/alpha", e.tok["admin-a"], nil, "")
	var u struct {
		Usage indice.UsageReport `json:"usage"`
	}
	json.Unmarshal([]byte(out), &u)
	docs := 0
	for _, row := range u.Usage.Rows {
		if row.Kind == indice.KindDocument {
			docs += row.Requests
		}
	}
	if c != 200 || docs != 6 || u.Usage.Totals.TokensReported == 0 {
		t.Fatalf("/usage: %d docs=%d %s", c, docs, out)
	}
}

func TestQueueFairnessAndPriority(t *testing.T) {
	m := newEmbedMock(t, 60*time.Millisecond)
	e := embedEnv(t, m, 1, 1, "", map[string]int{"alpha": 8, "beta": 8})
	e.s.Open("alpha")
	e.s.Open("beta")
	// mid-backfill, a new block arrives in alpha: it goes before the rest of alpha's backfill
	time.Sleep(150 * time.Millisecond)
	writeBlocks(t, e.root, "alpha", "urgent.lnd", 100, 1)
	n, _ := e.s.Open("alpha")
	e.s.Process(n)
	waitIdle(t, e.s, 10*time.Second)
	order, ids := m.snapshot()
	if len(ids) != 17 {
		t.Fatalf("embedded %d texts, want 17 (no duplicates): %v", len(ids), ids)
	}
	// fairness: with one worker the namespaces alternate (never 3 batches of one in a row while the other waits)
	run := 1
	for i := 1; i < len(order); i++ {
		if order[i] == order[i-1] {
			run++
		} else {
			run = 1
		}
		if run > 2 && i < 12 {
			t.Fatalf("unfair order: %v", order)
		}
	}
	pos := -1
	for i, id := range ids {
		if id == "alpha-n100" {
			pos = i
		}
	}
	if pos < 0 || pos > 8 {
		t.Fatalf("new block embedded at position %d of %v; want it before the backfill tail", pos, ids)
	}
}

func TestQueueEndpointLimits(t *testing.T) {
	m := newEmbedMock(t, 80*time.Millisecond)
	e := embedEnv(t, m, 4, 1, "embeddings_concurrency: 2\n", map[string]int{"alpha": 4, "beta": 4})
	e.s.Open("alpha")
	e.s.Open("beta")
	waitIdle(t, e.s, 10*time.Second)
	if p := m.peak.Load(); p > 2 {
		t.Fatalf("peak in flight %d with embeddings_concurrency 2", p)
	}
}

func TestQueueResumesAfterRestart(t *testing.T) {
	m := newEmbedMock(t, 80*time.Millisecond)
	e := embedEnv(t, m, 1, 2, "", map[string]int{"alpha": 10})
	e.s.Open("alpha")
	time.Sleep(200 * time.Millisecond)
	e.ts.Close()
	e.s.Close() // stop mid-backfill
	_, before := m.snapshot()
	if len(before) == 0 || len(before) >= 10 {
		t.Fatalf("test needs a partial run, got %d", len(before))
	}
	s2, err := New(e.root)
	if err != nil {
		t.Fatal(err)
	}
	s2.Log = io.Discard
	t.Cleanup(s2.Close)
	n, _ := s2.Open("alpha")
	waitIdle(t, s2, 10*time.Second)
	_, all := m.snapshot()
	n.ses.Mu.Lock()
	cov := n.ses.WS.Coverage()
	n.ses.Mu.Unlock()
	if cov.Embedded != 10 {
		t.Fatalf("after restart: %+v", cov)
	}
	// idempotent: at most the batch that was in flight at shutdown is embedded twice
	if len(all) > 10+2 {
		t.Fatalf("embedded %d texts for 10 blocks", len(all))
	}
}

func TestQueueBackoffOnFailure(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if fail.Load() { // 500, not 503: the client already waits on 503 «model loading» by itself
			w.WriteHeader(500)
			return
		}
		var in struct{ Input []string }
		json.NewDecoder(r.Body).Decode(&in)
		var d []map[string]any
		for i := range in.Input {
			d = append(d, map[string]any{"index": i, "embedding": []float32{1, float32(i), 0}})
		}
		json.NewEncoder(w).Encode(map[string]any{"data": d})
	}))
	t.Cleanup(srv.Close)
	m := &embedMock{srv: srv}
	e := embedEnv(t, m, 1, 4, "", map[string]int{"alpha": 3})
	e.s.Open("alpha")
	var st QueueStatus
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if st, _ = e.s.Embed.Status("alpha"); st.LastError != "" {
			break
		}
	}
	if st.LastError == "" || st.PendingLow != 3 || st.RetryIn == "" {
		t.Fatalf("status while down: %+v", st)
	}
	c1 := calls.Load()
	time.Sleep(time.Second)
	if c := calls.Load(); c != c1 {
		t.Fatalf("no backoff: %d more calls during the retry wait", c-c1)
	}
	fail.Store(false)
	waitIdle(t, e.s, 10*time.Second)
	if st, _ := e.s.Embed.Status("alpha"); st.Stored != 3 || st.LastError != "" {
		t.Fatalf("after recovery: %+v", st)
	}
	_ = context.Background
}
