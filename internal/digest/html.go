package digest

// HTML to plain text, stdlib only. The markup is only scanned: no script runs, no URL is
// fetched (src/href are dropped), and script, style, noscript, template, iframe, object, svg,
// head content (except the title) and comments are removed. Headings and list items keep a
// Markdown-like marker so the chunks read well.

import (
	"html"
	"regexp"
	"strings"
)

// sinContenido: elements whose content is never text for a reader.
var sinContenido = map[string]bool{"script": true, "style": true, "noscript": true, "template": true, "iframe": true, "object": true, "embed": true, "svg": true, "math": true, "canvas": true, "select": true, "head": true}

var bloqueHTML = map[string]bool{"p": true, "div": true, "br": true, "hr": true, "tr": true, "table": true, "ul": true, "ol": true, "dl": true, "dt": true, "dd": true, "li": true, "blockquote": true, "pre": true, "section": true, "article": true, "header": true, "footer": true, "nav": true, "aside": true, "main": true, "figure": true, "figcaption": true, "form": true, "fieldset": true, "address": true, "title": true, "body": true, "html": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true}

var (
	reEspacios  = regexp.MustCompile(`[ \t\f\v\r\x{00a0}]+`)
	reSaltos    = regexp.MustCompile(`\n{3,}`)
	reTitulo    = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title`)
	reNombreTag = regexp.MustCompile(`^/?\s*([a-zA-Z][a-zA-Z0-9-]*)`)
)

// HTMLTexto returns the readable text of an HTML document.
func HTMLTexto(src string) string {
	titulo := ""
	if m := reTitulo.FindStringSubmatch(src); m != nil {
		titulo = oneLine(html.UnescapeString(stripTags(m[1])))
	}
	var b strings.Builder
	if titulo != "" {
		b.WriteString("# " + titulo + "\n\n")
	}
	saltar := "" // inside an element without readable content: its name
	enPre := false
	i := 0
	for i < len(src) {
		c := src[i]
		if c != '<' {
			j := strings.IndexByte(src[i:], '<')
			if j < 0 {
				j = len(src) - i
			}
			if saltar == "" {
				t := src[i : i+j]
				if !enPre {
					t = strings.ReplaceAll(t, "\n", " ")
				}
				b.WriteString(html.UnescapeString(t))
			}
			i += j
			continue
		}
		if strings.HasPrefix(src[i:], "<!--") {
			j := strings.Index(src[i+4:], "-->")
			if j < 0 {
				break
			}
			i += 4 + j + 3
			continue
		}
		fin := finTag(src, i)
		tag := src[i+1 : fin]
		i = fin + 1
		if strings.HasPrefix(tag, "!") || strings.HasPrefix(tag, "?") {
			continue // doctype, CDATA, processing instruction
		}
		m := reNombreTag.FindStringSubmatch(tag)
		if m == nil {
			if saltar == "" {
				b.WriteString(html.UnescapeString("<" + tag + ">")) // a lone «<» in text
			}
			continue
		}
		name := strings.ToLower(m[1])
		cierre := strings.HasPrefix(strings.TrimSpace(tag), "/")
		if saltar != "" {
			if cierre && name == saltar {
				saltar = ""
			}
			continue
		}
		if sinContenido[name] {
			if !cierre && !strings.HasSuffix(tag, "/") {
				saltar = name
			}
			continue
		}
		if name == "pre" {
			enPre = !cierre
		}
		h := len(name) == 2 && name[0] == 'h' && name[1] >= '1' && name[1] <= '6'
		switch {
		case name == "li" && cierre:
		case bloqueHTML[name]:
			b.WriteString("\n")
			if name == "p" || name == "table" || name == "blockquote" || h {
				b.WriteString("\n")
			}
			if !cierre && name == "li" {
				b.WriteString("- ")
			} else if !cierre && h {
				b.WriteString(strings.Repeat("#", int(name[1]-'0')) + " ")
			}
		case (name == "td" || name == "th") && cierre:
			b.WriteString(" | ")
		}
	}
	return limpiarTexto(b.String())
}

// finTag: index of the «>» closing the tag at i, skipping quoted attribute values.
func finTag(s string, i int) int {
	q := byte(0)
	for j := i + 1; j < len(s); j++ {
		switch c := s[j]; {
		case q != 0:
			if c == q {
				q = 0
			}
		case c == '"' || c == '\'':
			q = c
		case c == '>':
			return j
		}
	}
	return len(s) - 1
}

func stripTags(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func limpiarTexto(s string) string {
	ls := strings.Split(s, "\n")
	for i, l := range ls {
		ls[i] = strings.TrimSuffix(strings.TrimSpace(reEspacios.ReplaceAllString(l, " ")), " |")
	}
	return strings.TrimSpace(reSaltos.ReplaceAllString(strings.Join(ls, "\n"), "\n\n"))
}
