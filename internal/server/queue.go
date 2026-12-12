package server

// Server-wide embedding queue: one worker pool for every namespace.
//
//   - Non-blocking: the endpoint call runs without the namespace lock; the lock is held only to plan
//     (read pending blocks) and to store one batch (one short transaction). Queries never wait for it.
//   - Priority: new or changed blocks (High) before backfill (first embed or --regenerate).
//   - Fairness: round-robin between namespaces within a priority class, one batch in flight per namespace.
//   - Limits: per-endpoint concurrency and rate are enforced by indice.Limiter (shared by all namespaces).
//   - Persistence: nothing extra is stored. The queue is derived from the index (blocks without a current
//     vector, plus the emb_backfill marks), so a restart resumes where it stopped, and replays are idempotent.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"paquidermus/internal/indice"
)

type nsQueue struct {
	n        *Namespace
	router   *indice.Router
	batch    int
	plan     indice.EmbedPlan // Jobs emptied; model, generation, prefixes
	high     []indice.EmbedJob
	low      []indice.EmbedJob
	inflight map[string]bool // clave+hash
	busy     bool
	failures int
	retryAt  time.Time
	lastErr  string
	done     int
	byProv   map[string]int
}

// EmbedQueue: see the package comment above.
type EmbedQueue struct {
	s       *Server
	workers int
	mu      sync.Mutex
	wake    chan struct{}
	ns      map[string]*nsQueue
	order   []string
	rr      int
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	// Backoff after a failed batch: base · 2^(failures-1), capped.
	BackoffBase, BackoffMax time.Duration
}

func newEmbedQueue(s *Server, workers int) *EmbedQueue {
	if workers <= 0 {
		workers = 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	q := &EmbedQueue{s: s, workers: workers, wake: make(chan struct{}), ns: map[string]*nsQueue{}, ctx: ctx, cancel: cancel,
		BackoffBase: 5 * time.Second, BackoffMax: 5 * time.Minute}
	return q
}

func (q *EmbedQueue) start() {
	for i := 0; i < q.workers; i++ {
		q.wg.Add(1)
		go q.worker()
	}
}

func (q *EmbedQueue) stop() {
	q.cancel()
	q.wg.Wait()
}

func (q *EmbedQueue) signal() {
	close(q.wake)
	q.wake = make(chan struct{})
}

func jobKey(j indice.EmbedJob) string { return j.Clave + "\x00" + j.Hash }

// entry returns (creating) the queue entry of a namespace. Call with q.mu held.
func (q *EmbedQueue) entry(n *Namespace) *nsQueue {
	nq := q.ns[n.Name]
	if nq == nil {
		r := n.ses.WS.Embedder()
		r.Sample = func() (string, []float32, error) { // the probe reads the index: take the lock
			n.ses.Mu.Lock()
			defer n.ses.Mu.Unlock()
			return n.ses.WS.ProbeSample(r.Nombre())
		}
		nq = &nsQueue{n: n, router: r, batch: n.ses.WS.Emb.Batch(), inflight: map[string]bool{}, byProv: map[string]int{}}
		q.ns[n.Name] = nq
		q.order = append(q.order, n.Name)
	}
	return nq
}

// Kick re-plans a namespace (after a scan, at open, after a stale plan). Takes the namespace lock briefly.
func (q *EmbedQueue) Kick(n *Namespace) {
	if !indice.VecDisponible || !n.ses.WS.Emb.Activo {
		return
	}
	n.ses.Mu.Lock()
	msg, err := q.planLocked(n, false)
	n.ses.Mu.Unlock()
	if err != nil {
		q.s.logf("%s embed: %v", n.Name, err)
	} else if msg != "" {
		q.s.logf("%s embed: %s", n.Name, msg)
	}
}

// planLocked plans with the namespace lock already held (also used by the MCP «embed» tool).
func (q *EmbedQueue) planLocked(n *Namespace, regenerate bool) (string, error) {
	q.mu.Lock()
	nq := q.entry(n)
	model := nq.router.Nombre()
	q.mu.Unlock()
	p, err := n.ses.WS.PlanEmbed(model, regenerate)
	q.mu.Lock()
	defer q.mu.Unlock()
	if err != nil {
		nq.lastErr = err.Error()
		nq.high, nq.low = nil, nil
		return "", err
	}
	jobs := p.Jobs
	p.Jobs = nil
	nq.plan = p
	nq.high, nq.low = nil, nil
	for _, j := range jobs {
		if nq.inflight[jobKey(j)] {
			continue
		}
		if j.High {
			nq.high = append(nq.high, j)
		} else {
			nq.low = append(nq.low, j)
		}
	}
	if regenerate {
		nq.failures, nq.retryAt, nq.lastErr = 0, time.Time{}, ""
	}
	q.signal()
	if len(nq.high)+len(nq.low) == 0 {
		return "", nil
	}
	return fmt.Sprintf("queued %d new/changed + %d backfill blocks (vectors %d/%d)", len(nq.high), len(nq.low), p.Covered, p.Total), nil
}

type batchWork struct {
	nq   *nsQueue
	plan indice.EmbedPlan
	jobs []indice.EmbedJob
	high bool
}

// next blocks until a batch is ready: high class first, round-robin across namespaces.
func (q *EmbedQueue) next() (batchWork, bool) {
	for {
		q.mu.Lock()
		now := time.Now()
		var earliest time.Time
		for class := 0; class < 2; class++ {
			for i := range q.order {
				idx := (q.rr + i) % len(q.order)
				nq := q.ns[q.order[idx]]
				list := &nq.high
				if class == 1 {
					list = &nq.low
				}
				if len(*list) == 0 || nq.busy {
					continue
				}
				if now.Before(nq.retryAt) {
					if earliest.IsZero() || nq.retryAt.Before(earliest) {
						earliest = nq.retryAt
					}
					continue
				}
				k := min(max(nq.batch, 1), len(*list))
				jobs := append([]indice.EmbedJob(nil), (*list)[:k]...)
				*list = (*list)[k:]
				for _, j := range jobs {
					nq.inflight[jobKey(j)] = true
				}
				nq.busy = true
				q.rr = idx + 1
				w := batchWork{nq: nq, plan: nq.plan, jobs: jobs, high: class == 0}
				q.mu.Unlock()
				return w, true
			}
		}
		ch := q.wake
		q.mu.Unlock()
		var tc <-chan time.Time
		if !earliest.IsZero() {
			t := time.NewTimer(time.Until(earliest) + time.Millisecond)
			defer t.Stop()
			tc = t.C
		}
		select {
		case <-q.ctx.Done():
			return batchWork{}, false
		case <-ch:
		case <-tc:
		}
	}
}

func (q *EmbedQueue) worker() {
	defer q.wg.Done()
	for {
		w, ok := q.next()
		if !ok {
			return
		}
		txts := make([]string, len(w.jobs))
		for i, j := range w.jobs {
			txts[i] = j.Texto
		}
		vs, prov, err := w.nq.router.Embed(q.ctx, txts, w.high)
		stored := 0
		if err == nil {
			n := w.nq.n
			n.ses.Mu.Lock()
			stored, err = n.ses.WS.StoreEmbeddings(w.plan, w.jobs, vs)
			n.ses.Mu.Unlock()
		}
		q.finish(w, stored, prov, err)
	}
}

func (q *EmbedQueue) finish(w batchWork, stored int, prov string, err error) {
	nq := w.nq
	stale := errors.Is(err, indice.ErrStalePlan)
	q.mu.Lock()
	for _, j := range w.jobs {
		delete(nq.inflight, jobKey(j))
	}
	nq.busy = false
	switch {
	case err == nil:
		nq.failures, nq.lastErr = 0, ""
		nq.done += stored
		nq.byProv[prov] += stored
	case stale || q.ctx.Err() != nil:
		// regenerated meanwhile (a fresh plan is coming), or shutting down: drop the batch
	default:
		// put the batch back in front of its class and back off
		if w.high {
			nq.high = append(append([]indice.EmbedJob(nil), w.jobs...), nq.high...)
		} else {
			nq.low = append(append([]indice.EmbedJob(nil), w.jobs...), nq.low...)
		}
		nq.failures++
		d := q.BackoffBase << min(nq.failures-1, 16)
		if d > q.BackoffMax || d <= 0 {
			d = q.BackoffMax
		}
		nq.retryAt = time.Now().Add(d)
		nq.lastErr = err.Error()
	}
	idle := len(nq.high)+len(nq.low) == 0
	q.signal()
	q.mu.Unlock()
	if err != nil && !stale && q.ctx.Err() == nil {
		q.s.logf("%s embed: %v (retry in %s)", nq.n.Name, err, time.Until(nq.retryAt).Round(time.Second))
	}
	if stale && q.ctx.Err() == nil {
		go q.Kick(nq.n)
	}
	if err == nil && idle && stored > 0 {
		q.s.logf("%s embed: queue empty (%d stored this run: %v)", nq.n.Name, nq.done, nq.byProv)
	}
}

// QueueStatus of one namespace.
type QueueStatus struct {
	PendingHigh int                `json:"pending_new_or_changed"`
	PendingLow  int                `json:"pending_backfill"`
	InFlight    int                `json:"in_flight"`
	Stored      int                `json:"stored_since_start"`
	ByProvider  map[string]int     `json:"stored_by_provider,omitempty"`
	LastError   string             `json:"last_error,omitempty"`
	RetryIn     string             `json:"retry_in,omitempty"`
	Fallback    indice.RouterState `json:"fallback"`
}

// Status of a namespace's queue (zero value when it has none).
func (q *EmbedQueue) Status(name string) (QueueStatus, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	nq := q.ns[name]
	if nq == nil {
		return QueueStatus{}, false
	}
	st := QueueStatus{PendingHigh: len(nq.high), PendingLow: len(nq.low), InFlight: len(nq.inflight), Stored: nq.done, LastError: nq.lastErr,
		ByProvider: map[string]int{}}
	for k, v := range nq.byProv {
		st.ByProvider[k] = v
	}
	if d := time.Until(nq.retryAt); d > 0 {
		st.RetryIn = d.Round(time.Second).String()
	}
	st.Fallback = nq.router.State()
	return st, true
}

// Idle: nothing pending or in flight anywhere (tests and shutdown).
func (q *EmbedQueue) Idle() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, nq := range q.ns {
		if len(nq.high)+len(nq.low)+len(nq.inflight) > 0 {
			return false
		}
	}
	return true
}
