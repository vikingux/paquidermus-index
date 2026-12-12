package main

import (
	"fmt"
	"os"
	"strings"

	"paquidermus/internal/indice"
)

// Value flags of «integrity» (kept here so the shared conValor line stays untouched).
func init() {
	conValor["key"] = true
	conValor["pub"] = true
	conValor["manifest"] = true
}

// Exit codes of «integrity verify»: 0 ok, 3 bad or untrusted signature, 4 content differs.
const (
	exitUso        = 2
	exitFirma      = 3
	exitModificado = 4
)

func usoIntegrity() {
	fmt.Fprintln(os.Stderr, "usage: paquidermus integrity keygen --out FILE | build [--key FILE|secret://env/VAR] [--out PATH] | verify [--manifest PATH] [--pub BASE64|FILE] [--json] [--include-hidden]")
	os.Exit(exitUso)
}

// clavePublica: --pub is the base64 key itself or a file holding it.
func clavePublica(v string) string {
	if v == "" {
		return ""
	}
	if b, err := os.ReadFile(v); err == nil {
		return strings.TrimSpace(string(b))
	}
	return strings.TrimSpace(v)
}

func cmdIntegrity(cwd string, rest []string, a args) {
	if len(rest) == 0 {
		usoIntegrity()
	}
	switch rest[0] {
	case "keygen":
		out := a.s("out", "")
		if out == "" {
			usoIntegrity()
		}
		w := abrir(cwd)
		pub, err := w.GenerateSigningKey(out)
		if err != nil {
			fallar(err)
		}
		fmt.Printf("private key written to %s (0600; keep it out of the workspace and the repository)\npublic key (pin it as «integrity_public_key» in config.lnd): %s\n", out, pub)
	case "build":
		w := abrir(cwd)
		refrescar(w)
		src := a.s("key", "")
		if src == "" {
			src = os.Getenv("PAQUIDERMUS_INTEGRITY_KEY")
		}
		if src == "" {
			src = w.IntegrityKey
		}
		priv, err := w.LoadSigningKey(src)
		if err != nil {
			fallar(err)
		}
		m, p, err := w.BuildIntegrity(priv, a.s("out", ""))
		if err != nil {
			fallar(err)
		}
		n := 0
		for _, f := range m.Files {
			n += len(f.Blocks)
		}
		fmt.Printf("integrity manifest: %s · %d files · %d blocks · signed\n", p, len(m.Files), n)
	case "verify":
		w := abrir(cwd)
		refrescar(w)
		r, err := w.VerifyIntegrity(a.s("manifest", ""), clavePublica(a.s("pub", "")), a.b("include-hidden"))
		if err != nil {
			fallar(err)
		}
		if a.b("json") {
			imprimirJSON(r)
		} else {
			fmt.Print(r.Text())
		}
		switch r.Status {
		case indice.IntegrityBadSig, indice.IntegrityUntrusted:
			os.Exit(exitFirma)
		case indice.IntegrityModified:
			os.Exit(exitModificado)
		}
	default:
		usoIntegrity()
	}
}

func cmdMeta(cwd string, rest []string, a args) {
	w := abrir(cwd)
	refrescar(w)
	ms, err := w.FilesMeta(rest, a.b("include-hidden"))
	if err != nil {
		fallar(err)
	}
	if len(ms) == 0 && len(rest) > 0 {
		fallar(fmt.Errorf("no indexed file matches %s", strings.Join(rest, " ")))
	}
	if a.b("json") {
		imprimirJSON(ms)
		return
	}
	for _, m := range ms {
		var t []string
		for _, c := range m.Types {
			t = append(t, fmt.Sprintf("%s:%d", c.Nombre, c.N))
		}
		fmt.Printf("%s · %d bytes · %s · %s · %d blocks (%s) · %d hidden", m.Path, m.Size, m.Mtime, m.MIME, m.Blocks, strings.Join(t, " "), m.HiddenBlocks)
		if m.Redacted+m.Blocked > 0 {
			fmt.Printf(" · defense %d redacted %d blocked", m.Redacted, m.Blocked)
		}
		fmt.Println()
	}
}
