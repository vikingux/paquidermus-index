#!/usr/bin/env python3
"""Genera esquema/lnd-esquema.lnd desde keywords.json (lnd-format) + la tabla de abajo.
Uso: python3 tools/gen_esquema.py RUTA/keywords.json > esquema/lnd-esquema.lnd
Cuando cambie la SPEC: actualiza keywords.json o EXTRA_* y vuelve a correrlo. El código Go no cambia."""
import json, sys

kw = json.load(open(sys.argv[1], encoding="utf-8"))
VERSION = "2026.11.04-2"

# familia por nombre canónico (es)
FAM = {
  "nota": "texto", "heading": "texto", "code": "texto", "features": "texto", "table": "datos", "ascii": "texto", "quote": "texto",
  "hero": "web", "cta": "web", "profile": "web", "linkset": "web", "form": "web", "embed": "medios", "iframe": "medios",
  "afirmacion": "conocimiento", "fuente": "conocimiento", "decision": "conocimiento", "experiencia": "conocimiento", "entidad": "conocimiento",
  "tarea": "productividad", "tablero": "productividad", "tasklist": "productividad", "accion": "productividad", "meta": "productividad", "hito": "productividad", "runbook": "productividad", "fase": "productividad", "paquete": "productividad", "timeline": "productividad",
  "proceso": "bpm", "paso": "bpm", "carril": "bpm", "compuerta": "bpm",
  "stat": "dataviz", "grafico": "dataviz", "mermaid": "dataviz", "wireframe": "diseno", "diseno": "diseno",
  "image": "medios", "gallery": "medios", "video": "medios", "stream": "medios", "playlist": "medios",
  "product": "ecommerce", "producto": "producto", "paylink": "ecommerce", "carrito": "ecommerce", "pedido": "ecommerce", "variante": "ecommerce",
  "blogpost": "blog", "secret": "seguridad", "callout": "texto", "enlace": "web", "audio": "medios", "columnas": "web",
  "descarga": "web", "divisor": "texto", "faq": "web", "kpi": "dataviz", "prompt": "ia", "comentario": "texto", "config": "sistema",
  "esquema": "sistema", "tipo": "sistema", "campo": "sistema", "serie": "blog", "feed": "fuentes-externas",
  "repo": "fuentes-externas", "issue": "fuentes-externas", "archivos": "archivos", "movido": "archivos", "ejemplo": "texto",
}
# tipos que no están en keywords.json: nombre → (alias, nuevo_1_3)
EXTRA_TIPOS = {
  "hero": ([], False), "cta": ([], False), "quote": (["cita"], False), "timeline": ([], False), "entidad": (["entity"], False),
  "proceso": (["process"], False), "paso": (["step"], False), "fase": (["phase"], False), "paquete": (["package"], False),
  "producto": ([], False), "product": (["producto-tienda"], False), "paylink": ([], False), "form": (["formulario"], False),
  "blogpost": (["post"], False), "profile": (["perfil-persona"], False), "tasklist": (["checklist"], False), "gallery": (["galeria"], False),
  "video": ([], False), "embed": ([], False), "linkset": (["enlaces"], False), "diseno": (["design"], False), "ejemplo": (["example"], False),
  "carrito": (["cart"], True), "pedido": (["order"], True), "variante": (["variant"], True), "serie": (["series"], True),
  "secret": (["secreto"], False), "callout": (["aviso"], False), "enlace": (["link"], False), "audio": ([], False),
  "columnas": (["columns"], False), "descarga": (["download"], False), "divisor": (["divider"], False), "faq": ([], False),
  "kpi": ([], False), "prompt": ([], False), "comentario": (["comment"], False), "config": ([], False),
  "hito": (["milestone"], False), "runbook": ([], False),
  "esquema": (["schema"], False), "tipo": (["type"], False), "campo": (["field"], False),
  "meta": (["goal", "okr"], True), "grafico": (["chart"], True), "carril": (["lane"], True), "compuerta": (["gateway"], True), "feed": ([], True),
}
# facetas propias de un tipo (además de las globales)
FACETAS_TIPO = {
  "decision": ["elegida"], "stream": ["tipo"], "grafico": ["tipo"], "compuerta": ["tipo"], "feed": ["formato"],
  "pedido": ["moneda"], "carrito": ["moneda"], "variante": ["sku"], "meta": ["progreso"], "code": ["lenguaje"], "heading": ["nivel"],
}
# campos: nombre → dict(faceta, titulo, rel, modo, alias extra)
CAMPOS = {
  "estado": dict(faceta=1), "prioridad": dict(faceta=1), "fase": dict(faceta=1), "responsable": dict(faceta=1),
  "certeza": dict(faceta=1), "confianza": dict(faceta=1), "idioma": dict(faceta=1), "paquete": dict(faceta=1, alias=["package"]),
  "generado_por": dict(faceta=1), "verificar": dict(faceta=1, alias=["verify"]), "supuesto": dict(faceta=1, alias=["assumed"]),
  "titulo": dict(titulo=1), "texto": dict(titulo=1), "pregunta": dict(titulo=1), "nombre": dict(titulo=1), "alt": dict(titulo=1),
  "depende": dict(rel="depende_de", modo="lista", alias=["depende_de"]), "fuente": dict(rel="fuente", modo="ref"),
  "rel": dict(rel="*", modo="rel"), "reemplaza": dict(rel="reemplaza", modo="lista"), "movido_a": dict(rel="movido_a", modo="lista"),
  "aplica_a": dict(rel="aplica_a", modo="lista"),
  "serie": dict(rel="en_serie", modo="id", alias=["series"]), "padre": dict(rel="parte_de", modo="id", alias=["parent"]),
  "carril": dict(rel="en_carril", modo="id", alias=["lane"]), "proceso": dict(rel="del_proceso", modo="id", alias=["process"]),
  "carrito": dict(rel="del_carrito", modo="id", alias=["cart"]), "producto": dict(rel="variante_de", modo="id", alias=["product"]),
  "datos": dict(rel="datos_de", modo="id", alias=["data"]),
  "moneda": dict(alias=["currency"]), "formato": dict(alias=["format"]), "progreso": dict(alias=["progress"]), "sku": dict(),
}
VALORES = {"estado": "status", "prioridad": "priority", "certeza": "certainty", "confianza": "priority"}

def aliases(e, canon):
    out = []
    for w in [canon, e.get("en"), e.get("zh")] + sum(e.get("aliases", {}).values(), []) + sum(e.get("aliases_legacy", {}).values(), []):
        if w and w != e["es"] and w not in out: out.append(w)
    return out

tipos = {}
for canon, e in kw["bloques"].items():
    tipos[e["es"]] = (aliases(e, canon), False)
for n, (al, nuevo) in EXTRA_TIPOS.items():
    if n not in tipos: tipos[n] = (al, nuevo)
campos = {}
for canon, e in kw["campos"].items():
    campos[e["es"]] = aliases(e, canon)
for n, c in CAMPOS.items():
    campos.setdefault(n, [])
    for a in c.get("alias", []):
        if a not in campos[n]: campos[n].append(a)

o = []
w = o.append
w("# Esquema LND de Paquidermus")
w("Datos, no código: tipos de bloque conocidos, familias, alias es/en/zh, facetas y campos que crean relaciones. El parser es genérico; un tipo que no está aquí se indexa igual como familia «otro». Generado por `tools/gen_esquema.py` desde keywords.json de lnd-format.")
w("")
w("// perfil: lnd-1.1 · ámbito: paquidermus/esquema · id: lnd-esquema")
w("")
w("---")
w("")
w("@esquema esquema")
w(f"version: {VERSION}")
w(f"spec: lnd-1.1 + keywords {kw['version']} + propuesta 1.3")
w("canon: es")
w("")
w("Para actualizar: `paquidermus esquema actualizar RUTA|URL`. El índice guarda la versión y el hash; si cambian, re-deriva facetas y relaciones sin volver a parsear.")
w("@@")
w("")
w("---")
w("")
for n in sorted(tipos):
    al, nuevo = tipos[n]
    w(f"@tipo b-{n}")
    w(f"nombre: {n}")
    w(f"familia: {FAM.get(n, 'otro')}")
    for a in al: w(f"alias: {a}")
    for f in FACETAS_TIPO.get(n, []): w(f"faceta: {f}")
    if nuevo: w("spec: 1.3-propuesta")
    w("@@")
    w("")
w("---")
w("")
for n in sorted(campos):
    c = CAMPOS.get(n, {})
    w(f"@campo c-{n}")
    w(f"nombre: {n}")
    for a in campos[n]: w(f"alias: {a}")
    if c.get("faceta"): w("faceta: si")
    if c.get("titulo"): w("titulo: si")
    if c.get("rel"): w(f"relacion: {c['rel']}"); w(f"modo: {c['modo']}")
    if n in VALORES:
        for canon, e in kw["valores"][VALORES[n]].items():
            vs = [e["es"]] + [x for x in [canon, e.get("en"), e.get("zh")] + sum(e.get("aliases", {}).values(), []) if x and x != e["es"]]
            seen = []
            [seen.append(x) for x in vs if x not in seen]
            w("valor: " + " | ".join(seen))
    w("@@")
    w("")
sys.stdout.write("\n".join(o))
