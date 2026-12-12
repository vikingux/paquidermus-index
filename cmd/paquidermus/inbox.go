package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"syscall"
	"time"

	"paquidermus/internal/digest"
	"paquidermus/internal/indice"
)

// inboxPasada digests inbox/[AGENT] into digest/ and rescans the workspace if anything changed.
// Originals are only read.
func inboxPasada(w *indice.Workspace, agent string, minAge time.Duration) (digest.Result, error) {
	dir := filepath.Join(w.Raiz, digest.InboxDir, agent)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return digest.Result{}, err
	}
	r, err := digest.Run(w.Raiz, digest.Options{Agent: agent, MinAge: minAge, Cache: inboxCache, Zip: w.ZipLim})
	if err != nil {
		return r, err
	}
	w.LogInboxFailures(r.Errors)
	if r.Changed() {
		if _, err := w.Scan(".", false); err != nil {
			return r, err
		}
	}
	return r, nil
}

var inboxCache = map[string]string{}

func inboxResumen(out io.Writer, r digest.Result) {
	fmt.Fprintf(out, "inbox: %d written · %d unchanged · %d removed · %d failed · %d still being written\n",
		len(r.Written), r.Unchanged, len(r.Removed), len(r.Failed), len(r.Pending))
	for _, e := range r.Errors {
		fmt.Fprintln(out, "  failed:", e)
	}
}

// inboxEstado prints the ledger: one line per original.
func inboxEstado(out io.Writer, w *indice.Workspace, json bool) {
	l := digest.LoadState(w.Raiz)
	if json {
		codificarJSON(out, l)
		return
	}
	var ks []string
	for k := range l.Files {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for _, k := range ks {
		e := l.Files[k]
		line := fmt.Sprintf("%-9s %s  %s", e.State, e.At, k)
		if e.State == digest.StateFailed {
			line += fmt.Sprintf("  (attempt %d: %s)", e.Attempts, e.Error)
		}
		fmt.Fprintln(out, line)
	}
	if len(ks) == 0 {
		fmt.Fprintln(out, "inbox is empty or nothing was processed yet")
	}
}

// cmdInbox: «inbox [--agent NAME] [--watch] [--poll 5s]» and «inbox status [--json]».
func cmdInbox(cwd string, rest []string, a args) {
	w := abrir(cwd)
	defer w.Cerrar()
	if len(rest) > 0 && rest[0] == "status" {
		inboxEstado(os.Stdout, w, a.b("json"))
		return
	}
	agent := a.s("agent", "")
	poll, err := time.ParseDuration(a.s("poll", "5s"))
	if err != nil || poll <= 0 {
		poll = 5 * time.Second
	}
	minAge := time.Duration(0)
	if a.b("watch") {
		minAge = 2 * time.Second // a file still being copied is not digested half-written
	}
	paso := func() digest.Result {
		r, err := inboxPasada(w, agent, minAge)
		if err != nil {
			fallar(err)
		}
		return r
	}
	r := paso()
	if a.b("json") && !a.b("watch") {
		imprimirJSON(r)
	} else {
		inboxResumen(os.Stdout, r)
	}
	embedSiPide(w)
	if !a.b("watch") {
		if len(r.Failed) > 0 {
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	t := time.NewTicker(poll)
	defer t.Stop()
	fmt.Printf("watching %s/%s every %s (Ctrl-C to stop)\n", digest.InboxDir, agent, poll)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			r := paso()
			if r.Changed() || len(r.Errors) > 0 {
				inboxResumen(os.Stdout, r)
				embedSiPide(w)
			}
		}
	}
}
