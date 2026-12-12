package indice

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

// ConfigRerank: optional local cross-encoder reranking of search results
// («rerank*» keys in config.lnd). Off by default; a failing endpoint never
// fails a search, it only keeps the original order.
//
//	rerank: yes
//	rerank_url: http://localhost:8081            # TEI: POST /rerank {query, texts}
//	rerank_url: http://localhost:8081/v1         # Cohere/Jina-compatible: POST /v1/rerank
//	rerank_model: hindsight-ai/hs-rerank-1
//	rerank_api_key: secret://env/RERANK_KEY      # optional, only from env
//	rerank_top: 30                               # candidates sent (default 30)
//	rerank_timeout: 5s
type ConfigRerank struct {
	Activo  bool
	URL     string
	Modelo  string
	APIKey  string
	Top     int
	Timeout time.Duration
}

// ModeRerankSuffix is appended to the search mode when reranking applied.
const ModeRerankSuffix = "+rerank"

func (c ConfigRerank) cohere() bool { return strings.HasSuffix(strings.TrimRight(c.URL, "/"), "/v1") }

// Reordenar asks the reranker for scores of docs against query and returns the
// permutation (best first). Pure HTTP to a local endpoint; no paid service.
func (c ConfigRerank) Reordenar(ctx context.Context, query string, docs []string) ([]int, error) {
	if c.URL == "" {
		return nil, fmt.Errorf("rerank_url is empty")
	}
	key, err := resolverSecreto("rerank_api_key", c.APIKey)
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(c.URL, "/")
	var body any
	var u string
	if c.cohere() {
		u = base + "/rerank"
		body = map[string]any{"model": c.Modelo, "query": query, "documents": docs, "top_n": len(docs)}
	} else {
		u = base + "/rerank"
		body = map[string]any{"query": query, "texts": docs, "truncate": true}
	}
	b, _ := json.Marshal(body)
	to := c.Timeout
	if to <= 0 {
		to = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, to)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("reranker %s: HTTP %d", hostDe(c.URL), resp.StatusCode)
	}
	type par struct {
		Index int     `json:"index"`
		Score float64 `json:"score"`
		Rel   float64 `json:"relevance_score"`
	}
	var ps []par
	if c.cohere() {
		var x struct {
			Results []par `json:"results"`
		}
		err = json.Unmarshal(raw, &x)
		ps = x.Results
		for i := range ps {
			ps[i].Score = ps[i].Rel
		}
	} else {
		err = json.Unmarshal(raw, &ps)
	}
	if err != nil {
		return nil, fmt.Errorf("reranker %s: unreadable answer: %v", hostDe(c.URL), err)
	}
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].Score > ps[j].Score })
	seen := make([]bool, len(docs))
	var out []int
	for _, p := range ps {
		if p.Index >= 0 && p.Index < len(docs) && !seen[p.Index] {
			seen[p.Index] = true
			out = append(out, p.Index)
		}
	}
	for i := range docs { // anything the reranker omitted keeps its order at the end
		if !seen[i] {
			out = append(out, i)
		}
	}
	return out, nil
}

// rerankear reorders the first Top results in place; on any error the order is kept.
func (w *Workspace) rerankear(ctx context.Context, query string, res []Resultado) bool {
	c := w.Rerank
	if !c.Activo || strings.TrimSpace(query) == "" || len(res) < 2 {
		return false
	}
	top := c.Top
	if top <= 0 {
		top = 30
	}
	if top > len(res) {
		top = len(res)
	}
	docs := make([]string, top)
	for i := 0; i < top; i++ {
		t := res[i].Texto
		if t == "" {
			t = res[i].Extracto
		}
		docs[i] = strings.TrimSpace(res[i].Titulo + "\n" + t)
	}
	ord, err := c.Reordenar(ctx, query, docs)
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: rerank skipped: "+err.Error())
		return false
	}
	head := make([]Resultado, top)
	for i, k := range ord {
		head[i] = res[k]
	}
	copy(res, head)
	return true
}

// Search runs the search (see buscar) and, when «rerank: yes», reorders the
// best candidates with the local reranker before trimming to f.Max.
func (w *Workspace) Search(ctx context.Context, e Embebedor, f Filtro, keyword, hybrid bool) ([]Resultado, string, error) {
	if !w.Rerank.Activo || strings.TrimSpace(f.Texto) == "" {
		return w.buscar(ctx, e, f, keyword, hybrid)
	}
	max := f.Max
	top := w.Rerank.Top
	if top <= 0 {
		top = 30
	}
	if max > 0 && max < top {
		f.Max = top
	}
	res, mode, err := w.buscar(ctx, e, f, keyword, hybrid)
	if err == nil && w.rerankear(ctx, f.Texto, res) {
		mode += ModeRerankSuffix
	}
	if max > 0 && len(res) > max {
		res = res[:max]
	}
	return res, mode, err
}
