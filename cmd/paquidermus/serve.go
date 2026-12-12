package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"paquidermus/internal/indice"
	"paquidermus/internal/licencia"
	"paquidermus/internal/server"
)

func serveRoot(a args) string {
	if r := a.s("root", ""); r != "" {
		return r
	}
	if r := os.Getenv("PAQUIDERMUS_ROOT"); r != "" {
		return r
	}
	return "."
}

func cmdServe(a args, rest []string) {
	root := serveRoot(a)
	if len(rest) >= 2 && rest[0] == "token" && rest[1] == "new" {
		if len(rest) < 3 {
			fallar(fmt.Errorf("usage: paquidermus serve token new NAME --ns A[,B|*] --access read|write|admin"))
		}
		var ns []string
		for _, x := range strings.Split(a.s("ns", ""), ",") {
			if x = strings.TrimSpace(x); x != "" {
				ns = append(ns, x)
			}
		}
		tok, err := server.NewToken(root, rest[2], ns, a.s("access", a.s("scope", server.ScopeRead)))
		if err != nil {
			fallar(err)
		}
		fmt.Println(tok)
		fmt.Fprintf(os.Stderr, "Shown once. Only its sha256 is stored in %s/%s. Send it as «Authorization: Bearer …».\n", root, server.ConfigFile)
		return
	}
	if len(rest) >= 3 && rest[0] == "ns" && rest[1] == "new" {
		dir, err := server.EnsureNamespace(root, rest[2])
		if err != nil {
			fallar(err)
		}
		fmt.Println(dir)
		return
	}
	if len(rest) > 0 {
		fallar(fmt.Errorf("usage: paquidermus serve [--root DIR] [--listen ADDR] | serve token new … | serve ns new NAME"))
	}
	pub, err := licencia.EmbeddedKey()
	if err != nil {
		fallar(err)
	}
	if pub == nil {
		fmt.Fprintln(os.Stderr, "warning: development build without a vendor key: the license is not checked")
	} else if _, err := licenciaServe(pub, a.s("license", ""), root, -1, time.Now()); err != nil {
		fallar(err)
	}
	s, err := server.New(root)
	if err != nil {
		fallar(err)
	}
	defer s.Close()
	if pub != nil {
		c, err := licenciaServe(pub, a.s("license", ""), root, len(s.Names()), time.Now())
		if err != nil {
			fallar(err)
		}
		fmt.Fprintf(os.Stderr, "license %s · %s · expires %s\n", c.ID, c.Customer, c.Expires)
	}
	listen := a.s("listen", s.Cfg.Listen)
	if len(s.Cfg.Tokens) == 0 {
		fmt.Fprintln(os.Stderr, "warning: no tokens in server.lnd: every request is refused; run «paquidermus serve token new NAME --ns NS --access write»")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		if err := s.Watch(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "watch:", err)
		}
	}()
	srv := &http.Server{Addr: listen, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(c)
	}()
	fmt.Fprintf(os.Stderr, "paquidermus %s (%s build) serving %s on %s · namespaces: %s · tokens: %d\n",
		indice.Version, buildKind(), s.Root, listen, strings.Join(s.Names(), ", "), len(s.Cfg.Tokens))
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fallar(err)
	}
}

// licenciaServe checks the license offline and its limits (namespaces < 0 = not counted yet).
func licenciaServe(pub ed25519.PublicKey, explicit, root string, namespaces int, now time.Time) (licencia.Claims, error) {
	c, _, err := licencia.CheckWith(pub, explicit, root, now)
	if err != nil {
		return c, err
	}
	if max := c.Limit("namespaces"); max > 0 && namespaces > max {
		return c, fmt.Errorf("license: %d namespaces but license %s allows %d", namespaces, c.ID, max)
	}
	return c, nil
}

func healthcheck(url string) {
	c := &http.Client{Timeout: 5 * time.Second}
	r, err := c.Get(url)
	if err != nil {
		fallar(err)
	}
	r.Body.Close()
	if r.StatusCode != 200 {
		fallar(fmt.Errorf("%s: %s", url, r.Status))
	}
	fmt.Println("ok")
}
