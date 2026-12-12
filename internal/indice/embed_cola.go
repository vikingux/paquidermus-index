package indice

// Background-embedding building blocks shared by the CLI and «serve»: endpoint defaults,
// per-endpoint limiter, transient-error classification, plan/job types and the fallback router.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

// ModeHybridPartial: hybrid search while only part of the blocks have vectors (the rest are found by keyword).
const ModeHybridPartial = "hybrid-partial"

// EndpointDefaults: per endpoint kind. Data, not code paths: change the table to change defaults.
type EndpointDefaults struct {
	Kind        string
	Batch       int           // texts per request
	Concurrency int           // max requests in flight per endpoint (whole process)
	Rate        float64       // max requests per second per endpoint (0 = no limit)
	Timeout     time.Duration // per request
}

var endpointDefaults = map[string]EndpointDefaults{
	// Local Ollama (/api/embed): fast, several requests at once are fine.
	"ollama": {Kind: "ollama", Batch: 32, Concurrency: 2, Rate: 0, Timeout: 120 * time.Second},
	// OpenAI-compatible (/v1): often a remote CPU box (SIE, TEI) that falls over under parallel load.
	"openai": {Kind: "openai", Batch: 8, Concurrency: 1, Rate: 0, Timeout: 120 * time.Second},
}

// DefaultsFor returns the defaults for an embeddings URL.
func DefaultsFor(u string) EndpointDefaults {
	if strings.HasSuffix(strings.TrimRight(u, "/"), "/v1") {
		return endpointDefaults["openai"]
	}
	return endpointDefaults["ollama"]
}

// LoteDefecto: default batch for a URL (32 Ollama, 8 for /v1).
func LoteDefecto(u string) int { return DefaultsFor(u).Batch }

// Batch: configured batch or the endpoint default.
func (c ConfigEmb) Batch() int {
	if c.Lote > 0 {
		return c.Lote
	}
	return LoteDefecto(c.URL)
}

// ---- limiter ----

// Limiter caps in-flight requests and requests per second for one endpoint.
type Limiter struct {
	mu       sync.Mutex
	max      int
	inflight int
	interval time.Duration
	next     time.Time
	wake     chan struct{}
}

var (
	limitersMu sync.Mutex
	limiters   = map[string]*Limiter{}
)

// LimiterFor returns the process-wide limiter of an endpoint URL. When namespaces disagree the most
// restrictive setting wins (lowest concurrency, lowest rate).
func LimiterFor(url string, concurrency int, rate float64) *Limiter {
	url = strings.TrimRight(url, "/")
	d := DefaultsFor(url)
	if concurrency <= 0 {
		concurrency = d.Concurrency
	}
	if rate <= 0 {
		rate = d.Rate
	}
	var iv time.Duration
	if rate > 0 {
		iv = time.Duration(float64(time.Second) / rate)
	}
	limitersMu.Lock()
	defer limitersMu.Unlock()
	l := limiters[url]
	if l == nil {
		l = &Limiter{max: concurrency, interval: iv, wake: make(chan struct{})}
		limiters[url] = l
		return l
	}
	l.mu.Lock()
	if concurrency < l.max {
		l.max = concurrency
	}
	if iv > l.interval {
		l.interval = iv
	}
	l.mu.Unlock()
	return l
}

// Acquire waits for a free slot and for the rate budget; call the returned func when the request ends.
func (l *Limiter) Acquire(ctx context.Context) (func(), error) {
	for {
		l.mu.Lock()
		if l.inflight < l.max {
			l.inflight++
			var wait time.Duration
			if l.interval > 0 {
				now := time.Now()
				if l.next.After(now) {
					wait = l.next.Sub(now)
				} else {
					l.next = now
				}
				l.next = l.next.Add(l.interval)
			}
			l.mu.Unlock()
			if wait > 0 {
				select {
				case <-ctx.Done():
					l.release()
					return nil, ctx.Err()
				case <-time.After(wait):
				}
			}
			var once sync.Once
			return func() { once.Do(l.release) }, nil
		}
		ch := l.wake
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ch:
		}
	}
}

func (l *Limiter) release() {
	l.mu.Lock()
	l.inflight--
	close(l.wake)
	l.wake = make(chan struct{})
	l.mu.Unlock()
}

// InFlight: requests running now (for status).
func (l *Limiter) InFlight() (int, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inflight, l.max
}

// ---- errors and kinds ----

type errTransitorio struct{ err error }

func (e errTransitorio) Error() string { return e.err.Error() }
func (e errTransitorio) Unwrap() error { return e.err }

// IsTransient: network error, timeout or 5xx — the endpoint is down or overloaded (not a config error).
func IsTransient(err error) bool {
	var t errTransitorio
	return errors.As(err, &t)
}

type claveKind struct{}

// Embedding kinds, used for the limiter and for metering.
const (
	KindDocument = "document"
	KindQuery    = "query"
	KindProbe    = "probe"
)

// WithEmbedKind marks a context: document requests go through the endpoint limiter, queries do not.
func WithEmbedKind(ctx context.Context, kind string) context.Context {
	return context.WithValue(ctx, claveKind{}, kind)
}

func kindDe(ctx context.Context) string {
	if k, ok := ctx.Value(claveKind{}).(string); ok {
		return k
	}
	return KindQuery
}

// ---- plan ----

// EmbedJob: one block that needs a vector. High: new or changed after the last (re)generation started.
type EmbedJob struct {
	Clave, Hash, Texto string
	High               bool
}

// EmbedPlan: what a namespace still needs. Derived from the DB each time (idempotent, resumable).
type EmbedPlan struct {
	Model   string
	Gen     string
	Pref    Prefijos
	Jobs    []EmbedJob
	Total   int // blocks that can have a vector
	Covered int // blocks whose vector matches the current block hash
	Removed int // stale vectors deleted by this plan
}

// Coverage: vectors that match the current blocks.
type Coverage struct {
	Embedded int    `json:"embedded"`
	Total    int    `json:"total"`
	Model    string `json:"model,omitempty"`
}

func (c Coverage) String() string { return fmt.Sprintf("%d/%d", c.Embedded, c.Total) }

// ErrStalePlan: the vector set was regenerated (or the model changed) after the plan was made.
var ErrStalePlan = errors.New("embedding plan is stale (vectors were regenerated): plan again")

// ErrNoReference: no stored vector to compare a fallback provider against.
var ErrNoReference = errors.New("no stored vector yet to verify the fallback provider against")

// ---- fallback router ----

// Fallback modes.
const (
	FallbackOff    = "off"
	FallbackAuto   = "auto"   // only when the primary fails «after» times in a row (circuit breaker)
	FallbackAlways = "always" // this namespace always uses the fallback (e.g. a paying customer)
)

// FallbackConfig: «embeddings_fallback*» keys. The fallback must serve the SAME model (same weights and
// dimension) under its own name: one vector set per namespace. It is verified against a stored vector.
type FallbackConfig struct {
	Mode         string
	URL          string
	Model        string // provider's name for the same model (default: embeddings_model)
	APIKey       string // secret://env/VAR
	APIKeyHeader string
	After        int           // consecutive transient primary failures before switching (default 3)
	Cooldown     time.Duration // how long to stay on the fallback before trying the primary again (default 5m)
	MinSim       float64       // cosine between fallback and stored vector for the same text (default 0.98)
	Backfill     bool          // auto mode: also use it for regenerate/backfill jobs (default no: only new or changed blocks)
}

// Router sends document batches to the primary, or to the fallback per FallbackConfig.
type Router struct {
	Primary  *ClienteHTTP
	Fallback *ClienteHTTP
	Cfg      FallbackConfig
	// Sample returns a stored (text, vector) pair to verify the fallback (the server wraps it with the namespace lock).
	Sample func() (string, []float32, error)
	Now    func() time.Time

	mu        sync.Mutex
	fails     int
	downUntil time.Time
	compat    int8 // 0 unknown, 1 ok, -1 incompatible
	compatErr error
}

// Nombre: the vector set identity is always the primary's (fallback vectors join the same set).
func (r *Router) Nombre() string { return r.Primary.Nombre() }

// Embeber implements Embebedor (document kind, high priority).
func (r *Router) Embeber(ctx context.Context, textos []string) ([][]float32, error) {
	v, _, err := r.Embed(ctx, textos, true)
	return v, err
}

func (r *Router) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// RouterState for status output.
type RouterState struct {
	Mode       string `json:"mode"`
	OnFallback bool   `json:"on_fallback"`
	Failures   int    `json:"primary_failures"`
	Compatible string `json:"fallback_compatible,omitempty"` // unknown | yes | no: reason
}

// State: current circuit-breaker state.
func (r *Router) State() RouterState {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := RouterState{Mode: r.Cfg.Mode, Failures: r.fails, OnFallback: r.Cfg.Mode == FallbackAlways || r.now().Before(r.downUntil)}
	if r.Fallback == nil || r.Cfg.Mode == "" || r.Cfg.Mode == FallbackOff {
		st.Mode, st.OnFallback = FallbackOff, false
		return st
	}
	switch r.compat {
	case 1:
		st.Compatible = "yes"
	case -1:
		st.Compatible = "no: " + r.compatErr.Error()
	default:
		st.Compatible = "unknown"
	}
	return st
}

// compatible verifies once that the fallback returns the same vectors as the stored set.
func (r *Router) compatible(ctx context.Context) error {
	r.mu.Lock()
	switch r.compat {
	case 1:
		r.mu.Unlock()
		return nil
	case -1:
		err := r.compatErr
		r.mu.Unlock()
		return err
	}
	r.mu.Unlock()
	if r.Sample == nil {
		return ErrNoReference
	}
	txt, ref, err := r.Sample()
	if err != nil {
		return err // ErrNoReference: try again later, not cached
	}
	vs, err := r.Fallback.Embeber(WithEmbedKind(ctx, KindProbe), []string{txt})
	if err != nil {
		return fmt.Errorf("fallback probe: %w", err)
	}
	min := r.Cfg.MinSim
	if min <= 0 {
		min = 0.98
	}
	var bad error
	if len(vs[0]) != len(ref) {
		bad = fmt.Errorf("fallback returns dimension %d, stored vectors have %d (different model)", len(vs[0]), len(ref))
	} else if c := Cosine(vs[0], ref); c < min {
		bad = fmt.Errorf("fallback vector differs from the stored one (cosine %.3f < %.2f): not the same model", c, min)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if bad != nil {
		r.compat, r.compatErr = -1, bad
		return bad
	}
	r.compat = 1
	return nil
}

// Embed returns vectors and the provider used ("primary" or "fallback").
// Rules: off → primary only. always → fallback (primary for the first batch of an empty set, so there is a
// reference). auto → primary; after «After» consecutive transient failures the breaker opens for «Cooldown»
// and high-priority jobs (and backfill if Backfill) go to the fallback. The fallback is used only after it
// passed the compatibility probe; config errors (401, 4xx) never switch.
func (r *Router) Embed(ctx context.Context, textos []string, high bool) ([][]float32, string, error) {
	ctx = WithEmbedKind(ctx, KindDocument)
	mode := r.Cfg.Mode
	if r.Fallback == nil {
		mode = FallbackOff
	}
	eligible := high || r.Cfg.Backfill || mode == FallbackAlways
	useFB := false
	if mode == FallbackAlways {
		useFB = true
	} else if mode == FallbackAuto && eligible {
		r.mu.Lock()
		useFB = r.now().Before(r.downUntil)
		r.mu.Unlock()
	}
	if useFB {
		err := r.compatible(ctx)
		if err == nil {
			v, err := r.Fallback.Embeber(ctx, textos)
			return v, "fallback", err
		}
		if mode == FallbackAuto {
			return nil, "fallback", fmt.Errorf("primary embeddings endpoint is down and the fallback cannot be used: %w", err)
		}
		// always + no reference yet or incompatible: primary keeps the set consistent
	}
	v, err := r.Primary.Embeber(ctx, textos)
	r.mu.Lock()
	if err == nil {
		r.fails, r.downUntil = 0, time.Time{}
		r.mu.Unlock()
		return v, "primary", nil
	}
	open := false
	if IsTransient(err) {
		r.fails++
		after := r.Cfg.After
		if after <= 0 {
			after = 3
		}
		if mode == FallbackAuto && r.fails >= after {
			cd := r.Cfg.Cooldown
			if cd <= 0 {
				cd = 5 * time.Minute
			}
			r.downUntil = r.now().Add(cd)
			open = true
		}
	}
	r.mu.Unlock()
	if open && eligible {
		if cerr := r.compatible(ctx); cerr == nil {
			v, ferr := r.Fallback.Embeber(ctx, textos)
			return v, "fallback", ferr
		}
	}
	return nil, "primary", err
}

// Cosine similarity.
func Cosine(a, b []float32) float64 {
	var ab, aa, bb float64
	for i := range a {
		ab += float64(a[i]) * float64(b[i])
		aa += float64(a[i]) * float64(a[i])
		bb += float64(b[i]) * float64(b[i])
	}
	if aa == 0 || bb == 0 {
		return 0
	}
	return ab / math.Sqrt(aa*bb)
}

// embedBatch: Router batches carry priority; a plain Embebedor is called as a document request.
func embedBatch(ctx context.Context, e Embebedor, txts []string, high bool) ([][]float32, error) {
	if r, ok := e.(*Router); ok {
		v, _, err := r.Embed(ctx, txts, high)
		return v, err
	}
	return e.Embeber(WithEmbedKind(ctx, KindDocument), txts)
}
