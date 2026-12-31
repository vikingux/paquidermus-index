package indice

// Embeddings (solo build vec): cliente Ollama/OpenAI, embed incremental y búsqueda híbrida (BM25 + KNN con RRF).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

// ErrSinVec: el build estático no tiene vectores.
var ErrSinVec = errors.New("embeddings need the paquidermus-vec build (this binary is static, without sqlite-vec)")

// ConfigEmb: bloque @config de .paquidermus/config.lnd (embeddings, embeddings_url, embeddings_modelo, embeddings_lote).
type ConfigEmb struct {
	Activo bool
	URL    string
	Modelo string
	Lote   int
	// APIKey: only «secret://env/VAR» (or «secret://VAR»); sent as «Authorization: Bearer». Never a plain key.
	APIKey string
	// APIKeyHeader: «authorization» (Bearer, default) or «x-api-key».
	APIKeyHeader string
	// BasicAuth: only «secret://env/VAR», env value «user:password»; sent as «Authorization: Basic».
	BasicAuth string
	// Timeout per request (0 = 120s). MaxChars: block text cut before embedding (0 = 2000).
	Timeout  time.Duration
	MaxChars int
	// PrefDoc / PrefQuery: overrides from config (nil = use the model table; "" = no prefix).
	PrefDoc, PrefQuery *string
	// Concurrency / Rate: per-endpoint limits for document requests (0 = DefaultsFor(URL)).
	Concurrency int
	Rate        float64
	// Fallback: optional secondary endpoint serving the same model (see FallbackConfig).
	Fallback FallbackConfig
}

func configEmbDefecto() ConfigEmb {
	return ConfigEmb{URL: "http://localhost:11434", Modelo: "nomic-embed-text", Lote: 0}
}

// Embebedor convierte textos en vectores.
type Embebedor interface {
	Embeber(ctx context.Context, textos []string) ([][]float32, error)
	Nombre() string
}

// ClienteHTTP habla con Ollama (/api/embed) o con un endpoint OpenAI-compatible (URL que termina en /v1).
type ClienteHTTP struct {
	URL, Modelo  string
	APIKey       string // secret:// reference, resolved per request
	APIKeyHeader string // "authorization" (default) or "x-api-key"
	BasicAuth    string // secret:// reference to «user:password», resolved per request
	Progreso     io.Writer
	EsperaCarga  time.Duration
	HTTP         *http.Client
	// Limiter: per-endpoint cap for document requests (queries bypass it: one short text, 3 s budget).
	Limiter *Limiter
	// Usage: metering log; Provider labels the events (primary | fallback).
	Usage    *UsageLog
	Provider string
}

// resolverClave: «secret://env/VAR» o «secret://VAR» → valor de la env var. Una clave en claro se rechaza.
func resolverClave(v string) (string, error) { return resolverSecreto("embeddings_api_key", v) }

func resolverSecreto(clave, v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	if !strings.HasPrefix(v, "secret://") {
		return "", fmt.Errorf("%s must be «secret://env/VAR», never the plain value", clave)
	}
	name := strings.TrimPrefix(strings.TrimPrefix(v, "secret://"), "env/")
	k := os.Getenv(name)
	if k == "" {
		return "", fmt.Errorf("%s: env var %s is empty", clave, name)
	}
	return k, nil
}

// EsOllama: la URL es la API nativa de Ollama (no un endpoint OpenAI-compatible /v1).
func (c *ClienteHTTP) EsOllama() bool { return !strings.HasSuffix(c.URL, "/v1") }

func hostDe(u string) string {
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		return p.Host
	}
	return u
}

func (c *ClienteHTTP) errorRed(err error) error {
	if c.EsOllama() {
		return errTransitorio{fmt.Errorf("cannot reach the embedding server at %s (is Ollama running? «ollama serve» and «ollama pull %s»): %w", c.URL, c.Modelo, err)}
	}
	var ne interface{ Timeout() bool }
	if errors.As(err, &ne) && ne.Timeout() {
		return errTransitorio{fmt.Errorf("embedding server %s timed out after %s: try a smaller embeddings_batch or a larger embeddings_timeout (e.g. 300s)", hostDe(c.URL), c.HTTP.Timeout)}
	}
	return errTransitorio{fmt.Errorf("embedding server %s is unreachable: %w", hostDe(c.URL), errors.Unwrap(err))}
}

// URLConCredenciales: true si la URL lleva «user:pass@» (o «user@»).
func URLConCredenciales(u string) bool {
	p, err := url.Parse(strings.TrimSpace(u))
	return err == nil && p.User != nil
}

// autorizar pone las cabeceras de auth. Nunca incluye secretos en los errores.
func (c *ClienteHTTP) autorizar(rq *http.Request) error {
	if URLConCredenciales(c.URL) {
		return fmt.Errorf("embeddings_url must not contain credentials (user:pass@); use «embeddings_basic_auth: secret://env/VAR» instead")
	}
	h := strings.ToLower(strings.TrimSpace(c.APIKeyHeader))
	if h == "" {
		h = "authorization"
	}
	if h != "authorization" && h != "x-api-key" {
		return fmt.Errorf("embeddings_api_key_header must be «authorization» or «x-api-key»")
	}
	if strings.TrimSpace(c.APIKey) != "" && strings.TrimSpace(c.BasicAuth) != "" && h == "authorization" {
		return fmt.Errorf("embeddings_api_key and embeddings_basic_auth both use the Authorization header; set «embeddings_api_key_header: x-api-key» to send the key as x-api-key, or drop one of them")
	}
	clave, err := resolverClave(c.APIKey)
	if err != nil {
		return err
	}
	basic, err := resolverSecreto("embeddings_basic_auth", c.BasicAuth)
	if err != nil {
		return err
	}
	if basic != "" {
		u, p, ok := strings.Cut(basic, ":")
		if !ok || u == "" {
			return fmt.Errorf("embeddings_basic_auth: the env var must hold «user:password»")
		}
		rq.SetBasicAuth(u, p)
	}
	if clave != "" {
		if h == "x-api-key" {
			rq.Header.Set("X-Api-Key", clave)
		} else {
			rq.Header.Set("Authorization", "Bearer "+clave)
		}
	}
	return nil
}

// NuevoCliente desde la config del workspace (primary endpoint).
func (w *Workspace) NuevoCliente() *ClienteHTTP {
	u := strings.TrimRight(w.Emb.URL, "/")
	to := w.Emb.Timeout
	if to <= 0 {
		to = DefaultsFor(u).Timeout
	}
	return &ClienteHTTP{URL: u, Modelo: w.Emb.Modelo, APIKey: w.Emb.APIKey, APIKeyHeader: w.Emb.APIKeyHeader, BasicAuth: w.Emb.BasicAuth, Progreso: w.Progreso, HTTP: &http.Client{Timeout: to},
		Limiter: LimiterFor(u, w.Emb.Concurrency, w.Emb.Rate), Usage: w.Usage(), Provider: "primary"}
}

// NuevoClienteFallback: the secondary endpoint, or nil when none is configured.
func (w *Workspace) NuevoClienteFallback() *ClienteHTTP {
	f := w.Emb.Fallback
	if f.URL == "" || f.Mode == "" || f.Mode == FallbackOff {
		return nil
	}
	u := strings.TrimRight(f.URL, "/")
	m := f.Model
	if m == "" {
		m = w.Emb.Modelo
	}
	to := w.Emb.Timeout
	if to <= 0 {
		to = DefaultsFor(u).Timeout
	}
	return &ClienteHTTP{URL: u, Modelo: m, APIKey: f.APIKey, APIKeyHeader: f.APIKeyHeader, Progreso: w.Progreso, HTTP: &http.Client{Timeout: to},
		Limiter: LimiterFor(u, 0, 0), Usage: w.Usage(), Provider: "fallback"}
}

// Embedder: the document embedder (primary plus optional fallback). Its Nombre() is the vector set identity.
func (w *Workspace) Embedder() *Router {
	r := &Router{Primary: w.NuevoCliente(), Fallback: w.NuevoClienteFallback(), Cfg: w.Emb.Fallback, Now: w.Ahora}
	r.Sample = func() (string, []float32, error) { return w.ProbeSample(r.Nombre()) }
	return r
}

func (c *ClienteHTTP) Nombre() string { return c.Modelo + "@" + c.URL }

func (c *ClienteHTTP) Embeber(ctx context.Context, textos []string) ([][]float32, error) {
	openai := strings.HasSuffix(c.URL, "/v1")
	url, cuerpo := c.URL+"/api/embed", map[string]any{"model": c.Modelo, "input": textos}
	if openai {
		url = c.URL + "/embeddings"
	}
	b, _ := json.Marshal(cuerpo)
	kind := kindDe(ctx)
	if c.Limiter != nil && kind != KindQuery {
		release, err := c.Limiter.Acquire(ctx)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	chars := 0
	for _, t := range textos {
		chars += len([]rune(t))
	}
	ev := UsageEvent{Provider: c.Provider, Endpoint: hostDe(c.URL), Model: c.Modelo, Kind: kind, Inputs: len(textos), Chars: chars, TokensEst: (chars + 3) / 4}
	if ev.Provider == "" {
		ev.Provider = "primary"
	}
	vs, n, tok, err := c.embeber(ctx, url, openai, b, len(textos))
	ev.Requests, ev.TokensReported, ev.OK = n, tok, err == nil
	if n > 0 {
		c.Usage.Record(ev)
	}
	return vs, err
}

// embeber does the HTTP work; it returns vectors, attempts made and the provider-reported tokens.
func (c *ClienteHTTP) embeber(ctx context.Context, url string, openai bool, b []byte, nTextos int) ([][]float32, int, int, error) {
	var rs *http.Response
	var data []byte
	espera := c.EsperaCarga
	if espera <= 0 {
		espera = 10 * time.Second
	}
	intentos := 0
	for intento := 0; ; intento++ {
		intentos = intento + 1
		rq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(b))
		if err != nil {
			return nil, intento, 0, err
		}
		rq.Header.Set("Content-Type", "application/json")
		if err := c.autorizar(rq); err != nil {
			return nil, intento, 0, err
		}
		rs, err = c.HTTP.Do(rq)
		if err != nil {
			return nil, intento + 1, 0, c.errorRed(err)
		}
		data, _ = io.ReadAll(io.LimitReader(rs.Body, 256<<20))
		rs.Body.Close()
		// 503 «model is loading» (SIE, TEI): esperar y reintentar, hasta ~3 min.
		if rs.StatusCode == 503 && intento < 18 {
			if c.Progreso != nil {
				fmt.Fprintf(c.Progreso, "embedding server %s busy or loading the model (HTTP 503), retrying in %s\n", hostDe(c.URL), espera)
			}
			select {
			case <-ctx.Done():
				return nil, intentos, 0, ctx.Err()
			case <-time.After(espera):
			}
			continue
		}
		break
	}
	if rs.StatusCode == 401 || rs.StatusCode == 403 {
		return nil, intentos, 0, fmt.Errorf("embedding server %s rejected the credentials (HTTP %d): check embeddings_basic_auth / embeddings_api_key and the env vars they point to", hostDe(c.URL), rs.StatusCode)
	}
	if rs.StatusCode != 200 {
		cuerpo := strings.TrimSpace(string(data[:min(len(data), 300)]))
		if strings.HasPrefix(cuerpo, "<") {
			cuerpo = "(HTML error page from the proxy)"
		}
		if rs.StatusCode >= 500 && !c.EsOllama() {
			return nil, intentos, 0, errTransitorio{fmt.Errorf("embedding server %s failed (HTTP %d) %s: it may be overloaded or restarting; try a smaller embeddings_batch, a lower embeddings_max_chars or a larger embeddings_timeout", hostDe(c.URL), rs.StatusCode, cuerpo)}
		}
		e := fmt.Errorf("embeddings %s: HTTP %d: %s", url, rs.StatusCode, cuerpo)
		if rs.StatusCode >= 500 {
			return nil, intentos, 0, errTransitorio{e}
		}
		return nil, intentos, 0, e
	}
	var out struct {
		Embeddings [][]float32 `json:"embeddings"`
		Data       []struct {
			Embedding []float32 `json:"embedding"`
			Index     int       `json:"index"`
		} `json:"data"`
		Usage struct {
			PromptTokens int `json:"prompt_tokens"`
		} `json:"usage"`
		PromptEvalCount int `json:"prompt_eval_count"` // Ollama
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, intentos, 0, fmt.Errorf("invalid embeddings response: %w", err)
	}
	tok := out.Usage.PromptTokens + out.PromptEvalCount
	if openai {
		v := make([][]float32, len(out.Data))
		for i, d := range out.Data {
			if d.Index >= 0 && d.Index < len(v) {
				v[d.Index] = d.Embedding
			} else {
				v[i] = d.Embedding
			}
		}
		out.Embeddings = v
	}
	if len(out.Embeddings) != nTextos {
		return nil, intentos, tok, fmt.Errorf("embeddings: asked for %d vectors, got %d", nTextos, len(out.Embeddings))
	}
	return out.Embeddings, intentos, tok, nil
}

// ResumenEmb del comando embed.
type ResumenEmb struct {
	Total    int           `json:"total"`
	Nuevos   int           `json:"embedded"`
	Iguales  int           `json:"unchanged"`
	Borrados int           `json:"removed"`
	Dim      int           `json:"dim"`
	Modelo   string        `json:"model"`
	Duracion time.Duration `json:"duration_ns"`
}

func (r ResumenEmb) String() string {
	return fmt.Sprintf("embeddings: %d blocks · %d embedded · %d unchanged · %d removed · dim %d · %s", r.Total, r.Nuevos, r.Iguales, r.Borrados, r.Dim, r.Modelo)
}

type pendienteEmb struct{ clave, hash, texto string }

// textoEmb: lo que se embebe de un bloque (tipo, id, título y texto, recortado).
func textoEmb(pref string, maxc int, tipo, id, titulo, texto string) string {
	if maxc <= 0 {
		maxc = 2000
	}
	s := "@" + tipo + " " + id + " " + titulo + "\n" + texto
	if r := []rune(s); len(r) > maxc {
		s = string(r[:maxc])
	}
	return pref + s
}

// RRFK: the Reciprocal Rank Fusion constant (Cormack et al. 2009), shared by hybrid search and recall.
const RRFK = 60

// RRF fusiona listas ordenadas (k=60).
func RRF(listas ...[]string) []string {
	ks, _ := rrfK(RRFK, listas...)
	return ks
}

// rrfK: keys by descending sum of 1/(k+rank) over the lists (rank from 1), ties by key; and the scores.
func rrfK(k int, listas ...[]string) ([]string, map[string]float64) {
	// Aritmética exacta (plan, patron Koji): la puntuación RRF es una suma de
	// fracciones 1/(k+rank) y se compara como fracción exacta, no como float64.
	// Con float dos bloques con los mismos rangos en distinto orden podían
	// ordenarse por redondeo; el empate se rompe SIEMPRE por clave.
	rat := map[string]*big.Rat{}
	for _, l := range listas {
		for i, c := range l {
			d := big.NewRat(1, int64(k+i+1))
			if r, ok := rat[c]; ok {
				r.Add(r, d)
			} else {
				rat[c] = d
			}
		}
	}
	p := make(map[string]float64, len(rat))
	for c, r := range rat {
		f, _ := r.Float64()
		p[c] = f
	}
	ks := make([]string, 0, len(rat))
	for c := range rat {
		ks = append(ks, c)
	}
	sort.SliceStable(ks, func(i, j int) bool {
		if c := rat[ks[i]].Cmp(rat[ks[j]]); c != 0 {
			return c > 0
		}
		return ks[i] < ks[j]
	})
	return ks, p
}

func claveRes(r Resultado) string { return fmt.Sprintf("%s:%d", r.Ruta, r.Linea) }

// ConsultaHibrida: BM25 (FTS5) + KNN (sqlite-vec) fusionados con RRF; respeta los filtros.
func (w *Workspace) ConsultaHibrida(ctx context.Context, e Embebedor, f Filtro) ([]Resultado, string, error) {
	if !VecDisponible {
		return nil, "", ErrSinVec
	}
	if f.Max <= 0 {
		f.Max = 20
	}
	max := f.Max
	g := f
	g.Max = max * 3
	lex, _, err := w.Consulta(g)
	if err != nil {
		return nil, "", err
	}
	sem, err := w.semantico(ctx, e, f, max*5)
	if err != nil {
		return nil, "", err
	}
	por := map[string]Resultado{}
	var l1, l2 []string
	for _, r := range lex {
		por[claveRes(r)] = r
		l1 = append(l1, claveRes(r))
	}
	for _, r := range sem {
		if _, ok := por[claveRes(r)]; !ok {
			por[claveRes(r)] = r
		}
		l2 = append(l2, claveRes(r))
	}
	var out []Resultado
	for _, k := range RRF(l1, l2) {
		if len(out) >= max {
			break
		}
		out = append(out, por[k])
	}
	return out, ModeHybrid, nil
}

// semantico: the vector lane shared by hybrid search and recall. It embeds the query with e,
// takes the k nearest blocks (sqlite-vec) and passes them through the same filters (hidden too).
func (w *Workspace) semantico(ctx context.Context, e Embebedor, f Filtro, k int) ([]Resultado, error) {
	if !VecDisponible {
		return nil, ErrSinVec
	}
	if m, d := w.ModeloVectores(); m != "" && m != e.Nombre() {
		return nil, fmt.Errorf("vectors are from %s (dim %s) but config asks for %s: run «paquidermus embed --regenerate»", m, d, e.Nombre())
	}
	pf := w.Prefijos(e.Nombre())
	if m, _ := w.ModeloVectores(); m != "" && w.prefijosGuardados() != pf.huella() {
		return nil, fmt.Errorf("vectors were embedded with other prefixes than the current ones (%s): run «paquidermus embed --regenerate»", pf)
	}
	vs, err := e.Embeber(WithEmbedKind(ctx, KindQuery), []string{pf.Query + f.Texto})
	if err != nil {
		return nil, err
	}
	ns, err := w.knn(vs[0], k)
	if err != nil {
		return nil, err
	}
	// candidatos semánticos pasan por los mismos filtros
	return w.porNs(ns, f)
}

// porNs: bloques por n en el orden dado, aplicando los filtros (sin texto).
func (w *Workspace) porNs(ns []int64, f Filtro) ([]Resultado, error) {
	if len(ns) == 0 {
		return nil, nil
	}
	g := f
	g.Texto, g.Max = "", len(ns)
	ph := make([]string, len(ns))
	for i := range ns {
		ph[i] = fmt.Sprint(ns[i])
	}
	res, err := w.consultaExtra(g, "b.n IN ("+strings.Join(ph, ",")+")")
	if err != nil {
		return nil, err
	}
	orden := map[int64]int{}
	for i, n := range ns {
		orden[n] = i
	}
	sort.SliceStable(res, func(i, j int) bool { return orden[res[i].n] < orden[res[j].n] })
	return res, nil
}
