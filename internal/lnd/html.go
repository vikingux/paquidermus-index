package lnd

import (
	"fmt"
	"html"
	"strings"
)

// StrictCSP es la política de seguridad de contenido hermética (Apache-2.0, uso individual):
// bloquea peticiones externas y scripts en el HTML exportado.
const StrictCSP = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; script-src 'none'; connect-src 'none'; frame-src 'none'; form-action 'none'; base-uri 'none'; object-src 'none'"

// ExportHTML renderiza un .lnd como HTML autocontenido con CSP hermética y escapado XSS.
// La proyección por roles (RBAC/UCAN/Cerbos) y la verificación institucional Ed25519/HMAC
// pre-contenido viven en paquidermus-core.
func ExportHTML(src string) string {
	doc := Parse(src)
	title := doc.Titulo()
	if title == "" {
		title = "Documento .lnd"
	}

	var sb strings.Builder
	sb.WriteString("<!DOCTYPE html>\n<html lang=\"es\">\n<head>\n")
	sb.WriteString("<meta charset=\"utf-8\">\n")
	sb.WriteString(fmt.Sprintf("<meta http-equiv=\"Content-Security-Policy\" content=\"%s\">\n", html.EscapeString(StrictCSP)))
	sb.WriteString("<meta name=\"referrer\" content=\"no-referrer\">\n")
	sb.WriteString(fmt.Sprintf("<title>%s</title>\n", html.EscapeString(title)))
	sb.WriteString("<style>body{font-family:system-ui,sans-serif;max-width:56rem;margin:2rem auto;padding:0 1rem;line-height:1.5;color:#111;background:#fafafa}header{border-bottom:2px solid #ddd;padding-bottom:.75rem;margin-bottom:1.5rem}.blk{background:#fff;border:1px solid #e0e0e0;border-radius:8px;padding:1rem;margin:1rem 0}.blk-hd{font-family:monospace;font-size:.85rem;color:#555;margin-bottom:.5rem}dl{margin:0;display:grid;grid-template-columns:max-content 1fr;gap:.2rem .75rem;font-size:.9rem}dt{font-weight:600;color:#333}dd{margin:0;word-break:break-word}pre{background:#f4f4f4;padding:.75rem;border-radius:6px;overflow-x:auto}</style>\n")
	sb.WriteString("</head>\n<body>\n<header>\n")
	sb.WriteString(fmt.Sprintf("<h1>%s</h1>\n</header>\n<main>\n", html.EscapeString(title)))
	for _, b := range doc.Bloques {
		if b.Tipo == "md" {
			text := strings.TrimSpace(strings.Join(b.Cuerpo, "\n"))
			if text != "" {
				sb.WriteString(fmt.Sprintf("<p>%s</p>\n", html.EscapeString(text)))
			}
			continue
		}
		sb.WriteString(fmt.Sprintf("<section class=\"blk\" id=\"%s\">\n", html.EscapeString(b.ID)))
		sb.WriteString(fmt.Sprintf("<div class=\"blk-hd\">@%s %s</div>\n", html.EscapeString(b.TipoCrudo), html.EscapeString(b.ID)))
		if len(b.Props) > 0 {
			sb.WriteString("<dl>\n")
			for _, p := range b.Props {
				sb.WriteString(fmt.Sprintf("<dt>%s</dt><dd>%s</dd>\n", html.EscapeString(p.K), html.EscapeString(p.V)))
			}
			sb.WriteString("</dl>\n")
		}
		if len(b.Cuerpo) > 0 {
			body := strings.TrimSpace(strings.Join(b.Cuerpo, "\n"))
			if body != "" {
				sb.WriteString(fmt.Sprintf("<pre>%s</pre>\n", html.EscapeString(body)))
			}
		}
		sb.WriteString("</section>\n")
	}
	sb.WriteString("</main>\n</body>\n</html>\n")
	return sb.String()
}
