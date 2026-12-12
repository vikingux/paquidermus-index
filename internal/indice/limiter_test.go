package indice

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLimiterConcurrencyAndRate(t *testing.T) {
	l := LimiterFor("http://limiter-test-1/v1", 2, 0)
	var cur, peak atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rel, err := l.Acquire(context.Background())
			if err != nil {
				t.Error(err)
				return
			}
			c := cur.Add(1)
			for {
				p := peak.Load()
				if c <= p || peak.CompareAndSwap(p, c) {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
			cur.Add(-1)
			rel()
		}()
	}
	wg.Wait()
	if peak.Load() != 2 {
		t.Fatalf("peak in flight %d, want 2", peak.Load())
	}
	// most restrictive wins; /v1 default is 1
	if _, m := LimiterFor("http://limiter-test-1/v1", 1, 0).InFlight(); m != 1 {
		t.Fatalf("max %d", m)
	}
	if _, m := LimiterFor("http://limiter-test-2/v1", 0, 0).InFlight(); m != 1 {
		t.Fatalf("/v1 default concurrency must be 1, got %d", m)
	}
	r := LimiterFor("http://limiter-test-3", 10, 20) // 20 req/s
	t0 := time.Now()
	for i := 0; i < 6; i++ {
		rel, _ := r.Acquire(context.Background())
		rel()
	}
	if d := time.Since(t0); d < 240*time.Millisecond {
		t.Fatalf("6 requests at 20/s took %s, want ≥ 250ms", d)
	}
	ctx, cancel := context.WithCancel(context.Background())
	one := LimiterFor("http://limiter-test-4/v1", 1, 0)
	rel, _ := one.Acquire(ctx)
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	if _, err := one.Acquire(ctx); err == nil {
		t.Fatal("acquire must honor ctx")
	}
	rel()
}
