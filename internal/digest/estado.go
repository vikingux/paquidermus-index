package digest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"paquidermus/internal/atomicfs"
)

// StateFile is the ledger of the inbox, relative to the workspace root.
const StateFile = ".paquidermus/inbox-state.json"

// RetryAfter is how long a file that failed to digest is left alone before it is
// tried again with the same content (a changed original is tried at once).
const RetryAfter = 10 * time.Minute

const (
	StateProcessed = "processed"
	StateFailed    = "failed"
)

// Entry is the state of one original.
type Entry struct {
	State    string `json:"state"`
	SHA256   string `json:"sha256,omitempty"`
	At       string `json:"at"` // last state change, RFC 3339 UTC
	Attempts int    `json:"attempts,omitempty"`
	Error    string `json:"error,omitempty"`
	Digest   string `json:"digest,omitempty"`
}

// Ledger maps inbox-relative paths to their state.
type Ledger struct {
	Version int              `json:"version"`
	Files   map[string]Entry `json:"files"`
}

// LoadState reads the ledger; a missing or unreadable file is an empty ledger.
func LoadState(nsRoot string) Ledger {
	l := Ledger{Version: 1, Files: map[string]Entry{}}
	if b, err := os.ReadFile(filepath.Join(nsRoot, filepath.FromSlash(StateFile))); err == nil {
		var x Ledger
		if json.Unmarshal(b, &x) == nil && x.Files != nil {
			l = x
			l.Version = 1
		}
	}
	return l
}

func (l Ledger) save(nsRoot string) error {
	p := filepath.Join(nsRoot, filepath.FromSlash(StateFile))
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if old, err := os.ReadFile(p); err == nil && string(old) == string(b) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return atomicfs.WriteFile(p, b, 0o644)
}

// Failed lists the paths currently in the failed state, sorted.
func (l Ledger) Failed() []string {
	var out []string
	for k, e := range l.Files {
		if e.State == StateFailed {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// StateWaiting: an original in the inbox that has no ledger entry yet (not digested so far).
const StateWaiting = "waiting"

// StatusFile is one original as Status reports it.
type StatusFile struct {
	Path     string `json:"path"` // relative to inbox/
	State    string `json:"state"`
	Mode     string `json:"mode,omitempty"` // digest mode its rule gives
	At       string `json:"at,omitempty"`
	Attempts int    `json:"attempts,omitempty"`
	Error    string `json:"error,omitempty"`
	Digest   string `json:"digest,omitempty"`
}

// Status is a read-only view of an inbox: the ledger plus originals not seen yet.
type Status struct {
	Files     []StatusFile `json:"files"`
	Processed int          `json:"processed"`
	Failed    int          `json:"failed"`
	Waiting   int          `json:"waiting"`
}

// ReadStatus lists inbox/[agent] without touching anything: no digest, no ledger write, no hashing.
// A file the skip rules ignore is not listed; a ledger entry whose original is gone is left out
// (the next inbox run removes it).
func ReadStatus(nsRoot, agent string) (Status, error) {
	if agent != "" && (strings.ContainsAny(agent, `/\`) || strings.HasPrefix(agent, ".")) {
		return Status{}, fmt.Errorf("invalid agent name %q", agent)
	}
	rules := LoadRules(nsRoot)
	led := LoadState(nsRoot)
	st := Status{Files: []StatusFile{}}
	base := filepath.Join(nsRoot, InboxDir)
	filepath.WalkDir(filepath.Join(base, agent), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") && p != filepath.Join(base, agent) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		r := Match(rules, d.Name())
		if r != nil && r.Mode == "skip" {
			return nil
		}
		rel, _ := filepath.Rel(base, p)
		rel = filepath.ToSlash(rel)
		f := StatusFile{Path: rel, State: StateWaiting}
		if r != nil {
			f.Mode = r.Mode
		}
		if e, ok := led.Files[rel]; ok {
			f.State, f.At, f.Attempts, f.Error, f.Digest = e.State, e.At, e.Attempts, e.Error, e.Digest
		}
		switch f.State {
		case StateProcessed:
			st.Processed++
		case StateFailed:
			st.Failed++
		default:
			st.Waiting++
		}
		st.Files = append(st.Files, f)
		return nil
	})
	sort.Slice(st.Files, func(i, j int) bool { return st.Files[i].Path < st.Files[j].Path })
	return st, nil
}
