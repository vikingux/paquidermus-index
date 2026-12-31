package indice

import (
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"math"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode"
)

// mockEmb: bolsa de palabras con hash en 64 dimensiones y sinónimos, para simular semántica sin Ollama.
var sinonimos = map[string]string{"coche": "auto", "vehiculo": "auto", "automovil": "auto"}

func vecMock(s string) []float32 {
	v := make([]float32, 64)
	for _, t := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if c, ok := sinonimos[t]; ok {
			t = c
		}
		h := fnv.New32a()
		h.Write([]byte(t))
		v[h.Sum32()%64] += 1
	}
	var n float64
	for _, x := range v {
		n += float64(x * x)
	}
	n = math.Sqrt(n) + 1e-9
	for i := range v {
		v[i] = float32(float64(v[i]) / n)
	}
	return v
}

func servidorMock(t testing.TB, llamadas, textos *int64) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		atomic.AddInt64(llamadas, 1)
		atomic.AddInt64(textos, int64(len(in.Input)))
		var out [][]float32
		for _, s := range in.Input {
			out = append(out, vecMock(s))
		}
		if strings.HasSuffix(r.URL.Path, "/v1/embeddings") {
			var d []map[string]any
			for i, v := range out {
				d = append(d, map[string]any{"index": i, "embedding": v})
			}
			json.NewEncoder(w).Encode(map[string]any{"data": d})
			return
		}
		if r.URL.Path != "/api/embed" {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"embeddings": out})
	}))
}

func TestRRF(t *testing.T) {
	got := RRF([]string{"a", "b", "c"}, []string{"c", "a", "d"})
	if got[0] != "a" || got[1] != "c" || len(got) != 4 {
		t.Fatalf("rrf: %v", got)
	}
}

func TestClienteOpenAI(t *testing.T) {
	var ll, tx int64
	s := servidorMock(t, &ll, &tx)
	defer s.Close()
	c := &ClienteHTTP{URL: s.URL + "/v1", Modelo: "m", HTTP: s.Client()}
	vs, err := c.Embeber(context.Background(), []string{"uno", "dos"})
	if err != nil || len(vs) != 2 || len(vs[0]) != 64 {
		t.Fatal(err, len(vs))
	}
}

func TestClienteSinServidor(t *testing.T) {
	c := &ClienteHTTP{URL: "http://127.0.0.1:1", Modelo: "nomic-embed-text", HTTP: http.DefaultClient}
	_, err := c.Embeber(context.Background(), []string{"x"})
	if err == nil || !strings.Contains(err.Error(), "Ollama") {
		t.Fatalf("esperaba error amable, llegó %v", err)
	}
}

func TestEmbedEstatico(t *testing.T) {
	if VecDisponible {
		t.Skip("build vec")
	}
	w, err := Init(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	if _, err := w.Embeber(context.Background(), w.NuevoCliente(), false); !errors.Is(err, ErrSinVec) {
		t.Fatal(err)
	}
	if _, _, err := w.ConsultaHibrida(context.Background(), w.NuevoCliente(), Filtro{Texto: "x"}); !errors.Is(err, ErrSinVec) {
		t.Fatal(err)
	}
}

func TestAPIKeyBearer(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"embedding": []float32{1, 0}}}})
	}))
	defer srv.Close()
	t.Setenv("PQ_TEST_KEY", "k123")
	c := &ClienteHTTP{URL: srv.URL + "/v1", Modelo: "m", APIKey: "secret://env/PQ_TEST_KEY", HTTP: srv.Client()}
	if _, err := c.Embeber(context.Background(), []string{"hola"}); err != nil {
		t.Fatal(err)
	}
	if got != "Bearer k123" {
		t.Fatalf("auth header %q", got)
	}
	c.APIKey = "plainkey"
	if _, err := c.Embeber(context.Background(), []string{"hola"}); err == nil || strings.Contains(err.Error(), "plainkey") {
		t.Fatalf("plain key must be refused without echoing it: %v", err)
	}
	c.APIKey = ""
	got = "x"
	c.Embeber(context.Background(), []string{"hola"})
	if got != "" {
		t.Fatalf("no key must send no header, got %q", got)
	}
}

func TestBasicAuthEmbeddings(t *testing.T) {
	var auth, xkey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, xkey = r.Header.Get("Authorization"), r.Header.Get("X-Api-Key")
		json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"embedding": []float32{1, 0}}}})
	}))
	defer srv.Close()
	t.Setenv("PQ_BASIC", "ana:s3cr3t")
	t.Setenv("PQ_KEY", "k123")
	t.Setenv("PQ_BAD", "nocolon")
	ctx := context.Background()
	c := &ClienteHTTP{URL: srv.URL + "/v1", Modelo: "m", BasicAuth: "secret://env/PQ_BASIC", HTTP: srv.Client()}
	// basic only
	if _, err := c.Embeber(ctx, []string{"x"}); err != nil || auth != "Basic YW5hOnMzY3IzdA==" || xkey != "" {
		t.Fatalf("basic: %v %q %q", err, auth, xkey)
	}
	// plain value refused, not echoed
	c.BasicAuth = "ana:s3cr3t"
	if _, err := c.Embeber(ctx, []string{"x"}); err == nil || strings.Contains(err.Error(), "s3cr3t") {
		t.Fatalf("plain basic must be refused: %v", err)
	}
	// env value without «:» refused, not echoed
	c.BasicAuth = "secret://env/PQ_BAD"
	if _, err := c.Embeber(ctx, []string{"x"}); err == nil || strings.Contains(err.Error(), "nocolon") {
		t.Fatalf("bad basic format: %v", err)
	}
	// both on Authorization → clear error
	c.BasicAuth, c.APIKey = "secret://env/PQ_BASIC", "secret://env/PQ_KEY"
	if _, err := c.Embeber(ctx, []string{"x"}); err == nil || !strings.Contains(err.Error(), "x-api-key") {
		t.Fatalf("conflict must fail: %v", err)
	}
	// key as x-api-key + basic in Authorization
	c.APIKeyHeader = "x-api-key"
	if _, err := c.Embeber(ctx, []string{"x"}); err != nil || auth != "Basic YW5hOnMzY3IzdA==" || xkey != "k123" {
		t.Fatalf("x-api-key + basic: %v %q %q", err, auth, xkey)
	}
	// x-api-key alone
	c.BasicAuth = ""
	if _, err := c.Embeber(ctx, []string{"x"}); err != nil || auth != "" || xkey != "k123" {
		t.Fatalf("x-api-key only: %v %q %q", err, auth, xkey)
	}
	c.APIKeyHeader = "cookie"
	if _, err := c.Embeber(ctx, []string{"x"}); err == nil {
		t.Fatal("unknown header must fail")
	}
	// credentials in URL refused, pointing to embeddings_basic_auth, not echoed
	c.APIKeyHeader, c.APIKey = "", ""
	c.URL = strings.Replace(srv.URL, "http://", "http://ana:s3cr3t@", 1) + "/v1"
	if _, err := c.Embeber(ctx, []string{"x"}); err == nil || !strings.Contains(err.Error(), "embeddings_basic_auth") || strings.Contains(err.Error(), "s3cr3t") {
		t.Fatalf("url creds: %v", err)
	}
}

func TestConfigBasicAuth(t *testing.T) {
	raiz := t.TempDir()
	os.MkdirAll(filepath.Join(raiz, Dir), 0o755)
	os.WriteFile(filepath.Join(raiz, Dir, "config.lnd"), []byte("@config c\nembeddings_basic_auth: secret://env/SIE_BASIC\nembeddings_api_key_header: X-API-Key\n@@\n"), 0o644)
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	w.leerConfig()
	c := w.NuevoCliente()
	if c.BasicAuth != "secret://env/SIE_BASIC" || c.APIKeyHeader != "x-api-key" {
		t.Fatalf("%+v", c)
	}
}

func TestConfigFueraDeBloqueYTimeout(t *testing.T) {
	raiz := t.TempDir()
	os.MkdirAll(filepath.Join(raiz, Dir), 0o755)
	os.WriteFile(filepath.Join(raiz, Dir, "config.lnd"), []byte("# c\n\n@config c\nembeddings_timeout: 300s\nembeddings_max_chars: 500\nembedings_url: typo\n@@\n\nembeddings_model: BAAI/bge-m3\n"), 0o644)
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	w.AvisosConfig = nil
	w.leerConfig()
	todo := strings.Join(w.AvisosConfig, "\n")
	if !strings.Contains(todo, `"embeddings_model" is outside any @config block`) || !strings.Contains(todo, `unknown config key "embedings_url"`) {
		t.Fatalf("warnings: %s", todo)
	}
	if w.Emb.Modelo == "BAAI/bge-m3" || w.Emb.Timeout != 300*time.Second || w.Emb.MaxChars != 500 {
		t.Fatalf("%+v", w.Emb)
	}
	if c := w.NuevoCliente(); c.HTTP.Timeout != 300*time.Second {
		t.Fatal(c.HTTP.Timeout)
	}
	// the default template has no key outside @config and parses clean
	r2 := t.TempDir()
	w2, _ := Init(r2)
	defer w2.Cerrar()
	w2.AvisosConfig = nil
	w2.leerConfig()
	if len(w2.AvisosConfig) != 0 {
		t.Fatalf("template warnings: %v", w2.AvisosConfig)
	}
	if LoteDefecto("https://h/v1") != 8 || LoteDefecto("http://localhost:11434") != 32 {
		t.Fatal("batch defaults")
	}
	if n := len([]rune(textoEmb("", 0, "nota", "x", "t", strings.Repeat("a", 9000)))); n != 2000 {
		t.Fatalf("default max chars: %d", n)
	}
}

func TestErroresEmbeddings(t *testing.T) {
	lento := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) }))
	defer lento.Close()
	c := &ClienteHTTP{URL: lento.URL + "/v1", Modelo: "BAAI/bge-m3", HTTP: &http.Client{Timeout: 50 * time.Millisecond}}
	_, err := c.Embeber(context.Background(), []string{"x"})
	if err == nil || strings.Contains(err.Error(), "Ollama") || !strings.Contains(err.Error(), "timed out") || !strings.Contains(err.Error(), "embeddings_batch") {
		t.Fatalf("remote timeout: %v", err)
	}
	c.URL = "http://127.0.0.1:1"
	if _, err := c.Embeber(context.Background(), []string{"x"}); err == nil || !strings.Contains(err.Error(), "Ollama") {
		t.Fatalf("ollama hint: %v", err)
	}
	c.URL = "http://127.0.0.1:1/v1"
	if _, err := c.Embeber(context.Background(), []string{"x"}); err == nil || strings.Contains(err.Error(), "Ollama") || !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("remote unreachable: %v", err)
	}
	no := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer no.Close()
	c.URL, c.HTTP = no.URL+"/v1", no.Client()
	if _, err := c.Embeber(context.Background(), []string{"x"}); err == nil || !strings.Contains(err.Error(), "rejected the credentials") {
		t.Fatalf("401: %v", err)
	}
}

// TestRRFExacto: la puntuación RRF es una suma de fracciones y se compara como
// fracción exacta, no como float64. Con float, dos bloques con los mismos
// rangos en distinto orden podian salir intercambiados por redondeo; aqui se
// fija el orden por clave y se comprueba contra la suma racional.
func TestRRFExacto(t *testing.T) {
	// a: rango 1 y rango 3 -> 1/61 + 1/63 ; b: rango 3 y rango 1 -> igual.
	// Con float64 las dos sumas pueden diferir en el ultimo bit; el orden tiene
	// que ser el del empate por clave (a antes que b) siempre.
	ks, p := rrfK(60, []string{"a", "x", "b"}, []string{"b", "y", "a"})
	if p["a"] != p["b"] {
		t.Fatalf("misma suma racional con distinto float: a=%v b=%v", p["a"], p["b"])
	}
	if ks[0] != "a" || ks[1] != "b" {
		t.Fatalf("empate no roto por clave: %v", ks[:2])
	}
	// La suma exacta de 1/61+1/63 no es exactamente representable en float64:
	// se compara la fracción, no el float.
	exacto := new(big.Rat).Add(big.NewRat(1, 61), big.NewRat(1, 63))
	if f, _ := exacto.Float64(); f != p["a"] {
		t.Fatalf("score float = %v, exacto = %v", p["a"], f)
	}
}
