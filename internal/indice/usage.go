package indice

// Usage metering of embedding requests, per namespace (workspace), for billing.
// Append-only JSON lines in .paquidermus/usage/YYYY-MM.jsonl (one line per request, atomic O_APPEND writes,
// safe with the CLI and the server writing at the same time). Aggregated on read.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// UsageDir inside the workspace index folder.
const UsageDir = "usage"

// UsageEvent: one embeddings request.
type UsageEvent struct {
	TS             int64  `json:"ts"`
	Day            string `json:"day"`
	Provider       string `json:"provider"` // primary | fallback
	Endpoint       string `json:"endpoint"` // host only, never credentials
	Model          string `json:"model"`
	Kind           string `json:"kind"` // document | query | probe
	Requests       int    `json:"requests"`
	Inputs         int    `json:"inputs"`
	Chars          int    `json:"chars"`
	TokensEst      int    `json:"tokens_est"`
	TokensReported int    `json:"tokens_reported,omitempty"` // from the provider's «usage» field when present
	OK             bool   `json:"ok"`
}

// UsageLog writes events of one workspace.
type UsageLog struct {
	Dir string
	Now func() time.Time
	mu  sync.Mutex
}

// Record appends one event (errors are ignored: metering never breaks embedding).
func (u *UsageLog) Record(ev UsageEvent) {
	if u == nil || u.Dir == "" {
		return
	}
	now := time.Now()
	if u.Now != nil {
		now = u.Now()
	}
	ev.TS = now.Unix()
	ev.Day = now.UTC().Format("2006-01-02")
	b, _ := json.Marshal(ev)
	u.mu.Lock()
	defer u.mu.Unlock()
	if err := os.MkdirAll(u.Dir, 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(u.Dir, now.UTC().Format("2006-01")+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	f.Write(append(b, '\n'))
	f.Close()
}

// UsageRow: totals per day, provider, endpoint, model and kind.
type UsageRow struct {
	Day            string `json:"day"`
	Provider       string `json:"provider"`
	Endpoint       string `json:"endpoint"`
	Model          string `json:"model"`
	Kind           string `json:"kind"`
	Requests       int    `json:"requests"`
	Failed         int    `json:"failed"`
	Inputs         int    `json:"inputs"`
	Chars          int    `json:"chars"`
	TokensEst      int    `json:"tokens_est"`
	TokensReported int    `json:"tokens_reported"`
}

// UsageReport for one workspace.
type UsageReport struct {
	Rows   []UsageRow `json:"rows"`
	Totals UsageRow   `json:"totals"`
}

// ReadUsage aggregates root/.paquidermus/usage between since and until (YYYY-MM-DD, inclusive, UTC; empty = open).
func ReadUsage(root, since, until string) (UsageReport, error) {
	for _, d := range []string{since, until} {
		if d != "" {
			if _, err := time.Parse("2006-01-02", d); err != nil {
				return UsageReport{}, fmt.Errorf("since/until must be YYYY-MM-DD, got %q", d)
			}
		}
	}
	dir := filepath.Join(root, Dir, UsageDir)
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	sort.Strings(files)
	agg := map[string]*UsageRow{}
	rep := UsageReport{Rows: []UsageRow{}, Totals: UsageRow{Day: "total"}}
	for _, p := range files {
		m := strings.TrimSuffix(filepath.Base(p), ".jsonl")
		if since != "" && m < since[:min(7, len(since))] || until != "" && m > until[:min(7, len(until))] {
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			return rep, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			var ev UsageEvent
			if json.Unmarshal(sc.Bytes(), &ev) != nil {
				continue
			}
			if since != "" && ev.Day < since || until != "" && ev.Day > until {
				continue
			}
			k := strings.Join([]string{ev.Day, ev.Provider, ev.Endpoint, ev.Model, ev.Kind}, "\x00")
			r := agg[k]
			if r == nil {
				r = &UsageRow{Day: ev.Day, Provider: ev.Provider, Endpoint: ev.Endpoint, Model: ev.Model, Kind: ev.Kind}
				agg[k] = r
			}
			for _, x := range []*UsageRow{r, &rep.Totals} {
				x.Requests += ev.Requests
				if !ev.OK {
					x.Failed += ev.Requests
				}
				x.Inputs += ev.Inputs
				x.Chars += ev.Chars
				x.TokensEst += ev.TokensEst
				x.TokensReported += ev.TokensReported
			}
		}
		f.Close()
	}
	for _, r := range agg {
		rep.Rows = append(rep.Rows, *r)
	}
	sort.Slice(rep.Rows, func(i, j int) bool {
		a, b := rep.Rows[i], rep.Rows[j]
		if a.Day != b.Day {
			return a.Day < b.Day
		}
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		return a.Kind < b.Kind
	})
	return rep, nil
}

// Usage: the workspace's usage log (created on first use).
func (w *Workspace) Usage() *UsageLog {
	if w.usage == nil {
		w.usage = &UsageLog{Dir: filepath.Join(w.Raiz, Dir, UsageDir)}
	}
	return w.usage
}
