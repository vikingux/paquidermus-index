package indice

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fake reranker: scores a text by how often it contains "tapir".
func fakeRerank(t *testing.T, cohere bool) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Query     string   `json:"query"`
			Texts     []string `json:"texts"`
			Documents []string `json:"documents"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		docs := in.Texts
		path := "/rerank"
		if cohere {
			docs, path = in.Documents, "/v1/rerank"
		}
		if r.URL.Path != path || in.Query == "" || len(docs) == 0 {
			http.Error(w, "bad request", 400)
			return
		}
		type p struct {
			Index int     `json:"index"`
			Score float64 `json:"score,omitempty"`
			Rel   float64 `json:"relevance_score,omitempty"`
		}
		var out []p
		for i, d := range docs {
			s := float64(strings.Count(d, "tapir"))
			if cohere {
				out = append(out, p{Index: i, Rel: s})
			} else {
				out = append(out, p{Index: i, Score: s})
			}
		}
		if cohere {
			json.NewEncoder(w).Encode(map[string]any{"results": out})
		} else {
			json.NewEncoder(w).Encode(out)
		}
	}))
}

func TestRerankReordersAndFallsBack(t *testing.T) {
	raiz := t.TempDir()
	escribir(t, raiz, "a.lnd", "# A\n\n@nota n-1\ntitulo: animals list\n\nanimals: llama\n@@\n\n@nota n-2\ntitulo: animals tapir\n\nanimals: tapir tapir tapir\n@@\n\n@nota n-3\ntitulo: animals more\n\nanimals: tapir\n@@\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	w.Scan(".", false)
	for _, cohere := range []bool{false, true} {
		srv := fakeRerank(t, cohere)
		u := srv.URL
		if cohere {
			u += "/v1"
		}
		w.Rerank = ConfigRerank{Activo: true, URL: u, Top: 10}
		res, mode, err := w.Search(context.Background(), nil, Filtro{Texto: "animals", Max: 2}, true, false)
		srv.Close()
		if err != nil || !strings.HasSuffix(mode, ModeRerankSuffix) {
			t.Fatalf("cohere=%v mode %q err %v", cohere, mode, err)
		}
		if len(res) != 2 || res[0].ID != "n-2" || res[1].ID != "n-3" {
			t.Fatalf("cohere=%v order: %+v", cohere, res)
		}
	}
	w.Rerank = ConfigRerank{Activo: true, URL: "http://127.0.0.1:1"} // nothing listens
	res, mode, err := w.Search(context.Background(), nil, Filtro{Texto: "animals", Max: 3}, true, false)
	if err != nil || strings.HasSuffix(mode, ModeRerankSuffix) || len(res) != 3 {
		t.Fatalf("a dead reranker must not fail the search: %q %v %d", mode, err, len(res))
	}
}
