package digest

// .eml and .mbox originals: parsed with net/mail and mime/multipart, in memory, under the
// zip limits (MaxEntry per part, MaxTotal per original, MaxEntries parts or messages). The
// text body becomes chunks; each attachment goes through the same modes as a zip entry
// (digerirInterno) with the virtual origin «inbox/a.eml!/name» (a label only). An archive
// attached to a message is nesting and is refused, as inside a zip. Nothing is fetched, no
// HTML is executed, nothing is written to disk except a PDF attachment's private temp copy.

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"paquidermus/internal/zipread"
)

// maxProfundidad: nested multipart levels read in one message.
const maxProfundidad = 5

var errLimiteCorreo = errors.New("size or count limit reached")

// mensaje: one parsed message.
type mensaje struct {
	from, to, cc, subject, date string
	body                        string
	bodyLabel                   string // text | html
	adjuntos                    []interno
	rechazados                  []zipread.Rejected
	nota                        string
}

// lector carries the limits across the parts of an original.
type lector struct {
	lim    zipread.Limits
	total  int64
	partes int
	o      Options
}

func (l *lector) leer(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, l.lim.MaxEntry+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > l.lim.MaxEntry {
		return nil, fmt.Errorf("part larger than %d bytes", l.lim.MaxEntry)
	}
	l.total += int64(len(b))
	if l.total > l.lim.MaxTotal {
		return nil, errLimiteCorreo
	}
	return b, nil
}

var palabras = &mime.WordDecoder{CharsetReader: func(cs string, r io.Reader) (io.Reader, error) {
	b, err := io.ReadAll(io.LimitReader(r, 1<<20))
	if err != nil {
		return nil, err
	}
	return strings.NewReader(aUTF8(b, cs)), nil
}}

// cabecera decodes RFC 2047 words; a header that does not decode is kept as is.
func cabecera(h mail.Header, k string) string {
	v := h.Get(k)
	if d, err := palabras.DecodeHeader(v); err == nil {
		v = d
	}
	return oneLine(strings.ToValidUTF8(v, "�"))
}

// aUTF8: utf-8 / ascii as is, latin-1 and windows-1252 mapped byte by byte (close enough for
// text); anything else is kept with invalid bytes replaced.
func aUTF8(b []byte, charset string) string {
	switch strings.ToLower(strings.TrimSpace(charset)) {
	case "iso-8859-1", "latin1", "latin-1", "iso8859-1", "windows-1252", "cp1252", "iso-8859-15":
		r := make([]rune, len(b))
		for i, c := range b {
			r[i] = rune(c)
		}
		return string(r)
	}
	return strings.ToValidUTF8(string(b), "�")
}

func decodificar(r io.Reader, cte string) io.Reader {
	switch strings.ToLower(strings.TrimSpace(cte)) {
	case "base64":
		return base64.NewDecoder(base64.StdEncoding, &sinEspacios{r: r})
	case "quoted-printable":
		return quotedprintable.NewReader(r)
	}
	return r
}

// sinEspacios drops whitespace that some mailers put inside base64 (the decoder only skips \r\n).
type sinEspacios struct{ r io.Reader }

func (s *sinEspacios) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	j := 0
	for _, c := range p[:n] {
		if c != ' ' && c != '\t' {
			p[j] = c
			j++
		}
	}
	return j, err
}

// parsearMensaje reads one message.
func (l *lector) parsearMensaje(raw []byte) (mensaje, error) {
	var m mensaje
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return m, fmt.Errorf("not a readable message: %s", errSinCita(err))
	}
	m.from, m.to, m.cc = cabecera(msg.Header, "From"), cabecera(msg.Header, "To"), cabecera(msg.Header, "Cc")
	m.subject, m.date = cabecera(msg.Header, "Subject"), cabecera(msg.Header, "Date")
	if t, err := msg.Header.Date(); err == nil {
		m.date = t.UTC().Format("2006-01-02 15:04")
	}
	var plano, html []string
	err = l.parte(textproto.MIMEHeader(msg.Header), msg.Body, 0, &m, &plano, &html)
	switch {
	case len(plano) > 0:
		m.body, m.bodyLabel = strings.Join(plano, "\n\n"), "text"
	case len(html) > 0:
		m.body, m.bodyLabel = HTMLTexto(strings.Join(html, "\n")), "html"
	}
	if err != nil {
		if !errors.Is(err, errLimiteCorreo) {
			m.nota = err.Error()
			err = nil
		}
	}
	return m, err
}

func (l *lector) parte(h textproto.MIMEHeader, body io.Reader, prof int, m *mensaje, plano, html *[]string) error {
	l.partes++
	if l.partes > l.lim.MaxEntries {
		return errLimiteCorreo
	}
	ct, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil {
		ct, params = "text/plain", map[string]string{}
	}
	disp, dparams, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
	nombre := dparams["filename"]
	if nombre == "" {
		nombre = params["name"]
	}
	if d, err := palabras.DecodeHeader(nombre); err == nil {
		nombre = d
	}
	if strings.HasPrefix(ct, "multipart/") {
		if prof >= maxProfundidad {
			m.rechazados = append(m.rechazados, zipread.Rejected{Name: ct, Reason: "multipart nested too deep: not read"})
			return nil
		}
		mr := multipart.NewReader(body, params["boundary"])
		for {
			p, err := mr.NextRawPart() // raw: the transfer encoding is decoded here, under the limits
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return fmt.Errorf("multipart: %s", errSinCita(err))
			}
			if err := l.parte(p.Header, p, prof+1, m, plano, html); err != nil {
				return err
			}
		}
	}
	b, err := l.leer(decodificar(body, h.Get("Content-Transfer-Encoding")))
	if err != nil {
		if errors.Is(err, errLimiteCorreo) {
			return err
		}
		m.rechazados = append(m.rechazados, zipread.Rejected{Name: orNombre(nombre, ct), Reason: err.Error()})
		return nil
	}
	adjunto := disp == "attachment" || nombre != ""
	if !adjunto && (ct == "text/plain" || ct == "text/html") {
		t := aUTF8(b, params["charset"])
		if ct == "text/plain" {
			*plano = append(*plano, t)
		} else {
			*html = append(*html, t)
		}
		return nil
	}
	if !adjunto && !strings.HasPrefix(ct, "message/") {
		return nil // inline images and the like: not text, not an attachment
	}
	n := len(m.adjuntos) + len(m.rechazados) + 1
	nombre = path.Base(strings.ReplaceAll(nombre, `\`, "/"))
	if nombre == "." || nombre == "/" || zipread.NombreSeguro(nombre) != "" || strings.HasPrefix(nombre, ".") {
		nombre = "attachment-" + strconv.Itoa(n)
		if strings.HasPrefix(ct, "message/") {
			nombre += ".eml"
		}
	}
	for k, base := 2, nombre; usado(m, nombre); k++ { // two attachments with one name keep distinct ids
		ext := path.Ext(base)
		nombre = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(base, ext), k, ext)
	}
	if zipread.EsArchivo(nombre) {
		m.rechazados = append(m.rechazados, zipread.Rejected{Name: nombre, Reason: "nested archive: not opened"})
		return nil
	}
	r := Match(l.o.rules, nombre)
	if r != nil && r.Mode == "skip" {
		m.rechazados = append(m.rechazados, zipread.Rejected{Name: nombre, Reason: "skipped by digest rule " + r.Name})
		return nil
	}
	if r != nil && (r.Mode == "email" || r.Mode == "mbox") {
		r = &Rule{Name: r.Name, Mode: "text"} // an attached message is read as text, not parsed again
	}
	m.adjuntos = append(m.adjuntos, digerirInterno(zipread.Entry{Name: nombre, Data: b}, r, l.o))
	return nil
}

// errSinCita: a parser error without the line it quotes (textproto puts the offending header
// line in the message), so the ledger and log.lnd never carry text from the original.
func errSinCita(err error) string {
	e := err.Error()
	if i := strings.Index(e, " line: "); i >= 0 {
		return e[:i+5]
	}
	if i := strings.Index(e, ": "); i >= 0 && strings.HasPrefix(e, "malformed") {
		return e[:i]
	}
	return e
}

func usado(m *mensaje, n string) bool {
	for _, a := range m.adjuntos {
		if a.name == n {
			return true
		}
	}
	return false
}

func orNombre(n, ct string) string {
	if n != "" {
		return n
	}
	return ct
}

// leerOriginal reads the whole original under MaxTotal (it is parsed in memory).
func leerOriginal(p string, lim zipread.Limits) ([]byte, bool, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, lim.MaxTotal+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(b)) > lim.MaxTotal {
		return b[:lim.MaxTotal], true, nil
	}
	return b, false, nil
}

// partirMbox splits an mbox on «From » lines; mboxrd quoting («>From », «>>From ») loses one «>».
func partirMbox(b []byte) [][]byte {
	var out [][]byte
	var cur *bytes.Buffer
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		l := sc.Bytes()
		if bytes.HasPrefix(l, []byte("From ")) {
			if cur != nil {
				out = append(out, cur.Bytes())
			}
			cur = &bytes.Buffer{}
			continue
		}
		if cur == nil {
			continue // text before the first separator
		}
		if t := bytes.TrimLeft(l, ">"); len(t) < len(l) && bytes.HasPrefix(t, []byte("From ")) {
			l = l[1:]
		}
		cur.Write(l)
		cur.WriteByte('\n')
	}
	if cur != nil {
		out = append(out, cur.Bytes())
	}
	return out
}

func renderCorreo(p, rel, sum string, st os.FileInfo, head []byte, mbox bool, o Options) (string, error) {
	lim := o.Zip.Normal()
	raw, cortado, err := leerOriginal(p, lim)
	if err != nil {
		return "", err
	}
	l := &lector{lim: lim, o: o}
	var crudos [][]byte
	if mbox {
		crudos = partirMbox(raw)
	} else {
		crudos = [][]byte{raw}
	}
	var msgs []mensaje
	var nota []string
	if cortado {
		nota = append(nota, fmt.Sprintf("only the first %d bytes were read", lim.MaxTotal))
	}
	for i, c := range crudos {
		if i >= lim.MaxEntries {
			nota = append(nota, fmt.Sprintf("%d messages not read: more than %d", len(crudos)-i, lim.MaxEntries))
			break
		}
		m, err := l.parsearMensaje(c)
		if err != nil && !errors.Is(err, errLimiteCorreo) {
			if !mbox {
				return "", err
			}
			m.nota = err.Error()
		}
		msgs = append(msgs, m)
		if errors.Is(err, errLimiteCorreo) {
			nota = append(nota, "limit reached: the rest was not read")
			break
		}
	}
	name := path.Base(rel)
	id := BlockID(rel)
	hoy := time.Now().UTC().Format("2006-01-02")
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", oneLine(name))
	fmt.Fprintf(&b, "Digest of %s/%s, generated by paquidermus. Do not edit: it is rebuilt when the original changes.\n\n", InboxDir, oneLine(rel))
	fmt.Fprintf(&b, "// perfil: lnd-1.1 · ámbito: paquidermus/digest · fecha: %s\n\n---\n\n", hoy)
	label := "email"
	if mbox {
		label = "mbox"
	}
	titulo := name
	if !mbox && len(msgs) == 1 && msgs[0].subject != "" {
		titulo = msgs[0].subject
	}
	fmt.Fprintf(&b, "@fuente %s\ntitulo: %s\norigen: %s/%s\nmime: %s\nsize: %d\nsha256: %s\nmodificado: %s\nprocesado: %s\ndigest: %s\n", id, oneLine(titulo), InboxDir, oneLine(rel), mimeCorreo(p, head, mbox), st.Size(), sum, st.ModTime().UTC().Format("2006-01-02"), hoy, label)
	if mbox {
		fmt.Fprintf(&b, "messages: %d\n", len(msgs))
	} else if len(msgs) == 1 {
		cabeceras(&b, msgs[0])
	}
	if len(nota) > 0 {
		fmt.Fprintf(&b, "note: %s\n", oneLine(strings.Join(nota, "; ")))
	}
	b.WriteString("@@\n")
	for i, m := range msgs {
		mid := id
		if mbox {
			mid = fmt.Sprintf("%s-m%d", id, i+1)
			t := m.subject
			if t == "" {
				t = fmt.Sprintf("message %d", i+1)
			}
			fmt.Fprintf(&b, "\n@fuente %s\ntitulo: %s\norigen: %s/%s\ncontenedor: @(%s)\nmime: message/rfc822\ndigest: email\n", mid, oneLine(t), InboxDir, oneLine(rel), id)
			cabeceras(&b, m)
			b.WriteString("@@\n")
		}
		clave := rel
		if mbox {
			clave = fmt.Sprintf("%s#m%d", rel, i+1)
		}
		escribirMensaje(&b, rel, clave, mid, m, o)
	}
	return b.String(), nil
}

func mimeCorreo(p string, head []byte, mbox bool) string {
	if mbox {
		return "application/mbox"
	}
	if m := Mime(p, head); m != "" && m != "application/octet-stream" && !strings.HasPrefix(m, "text/plain") {
		return m
	}
	return "message/rfc822"
}

func cabeceras(b *strings.Builder, m mensaje) {
	for _, kv := range [][2]string{{"subject", m.subject}, {"from", m.from}, {"to", m.to}, {"cc", m.cc}, {"sent", m.date}} {
		if kv[1] != "" {
			fmt.Fprintf(b, "%s: %s\n", kv[0], kv[1])
		}
	}
	fmt.Fprintf(b, "attachments: %d\n", len(m.adjuntos))
	if m.nota != "" {
		fmt.Fprintf(b, "note: %s\n", oneLine(m.nota))
	}
}

func escribirMensaje(b *strings.Builder, rel, clave, mid string, m mensaje, o Options) {
	body := m.body
	if len(body) > int(o.MaxBytes) {
		body = body[:o.MaxBytes]
		body = strings.ToValidUTF8(body, "")
	}
	chunks := chunkText(body, o.ChunkChars, o.ChunkSolape)
	titulo := m.subject
	if titulo == "" {
		titulo = "message"
	}
	for i, c := range chunks {
		fmt.Fprintf(b, "\n@nota %s-%d\ntitulo: %s (%d/%d)\nfuente: @(%s)\n\n%s\n@@\n", mid, i+1, oneLine(titulo), i+1, len(chunks), mid, escape(c))
	}
	for _, e := range m.adjuntos {
		v := rel + zipread.Sep + e.name
		eid := BlockID(clave + zipread.Sep + e.name)
		fmt.Fprintf(b, "\n@fuente %s\ntitulo: %s\norigen: %s/%s\ncontenedor: @(%s)\nmime: %s\nsize: %d\nsha256: %s\ndigest: %s\nchunks: %d\n", eid, oneLine(e.name), InboxDir, oneLine(v), mid, e.mime, e.size, e.sum, e.label, len(e.chunks))
		if e.note != "" {
			fmt.Fprintf(b, "note: %s\n", oneLine(e.note))
		}
		b.WriteString("@@\n")
		for i, c := range e.chunks {
			fmt.Fprintf(b, "\n@nota %s-%d\ntitulo: %s (%d/%d)\nfuente: @(%s)\n\n%s\n@@\n", eid, i+1, oneLine(e.name), i+1, len(e.chunks), eid, escape(c))
		}
	}
	if len(m.rechazados) > 0 {
		fmt.Fprintf(b, "\n@nota %s-refused\ntitulo: Parts refused in %s\nfuente: @(%s)\n\n", mid, oneLine(titulo), mid)
		for _, r := range m.rechazados {
			fmt.Fprintf(b, "- %s: %s\n", escape(oneLine(strings.ToValidUTF8(r.Name, "�"))), r.Reason)
		}
		b.WriteString("@@\n")
	}
}
