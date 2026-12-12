#!/usr/bin/env python3
"""Convierte Montecristi.lean (MIT) a .lnd para indexarlo con Paquidermus.

Uso:  python3 convertir_lnd.py RUTA_AL_REPO_CLONADO [DESTINO]

Lee LeyesEcuador/**/*.lean (docstrings de definiciones y teoremas),
docs/interpretaciones.md y data/remisiones/*.csv, y escribe:

  constitucion/<modulo>.lnd      un @nota por definicion/teorema documentado
  codigo-trabajo/<modulo>.lnd    idem, con rel: conforme_a hacia la Constitucion
  acuerdos/<modulo>.lnd
  interpretaciones.lnd           un @decision por interpretacion I-xx
  remisiones.lnd                 remisiones del Codigo (2005) y de la Constitucion

Determinista: misma entrada, misma salida. No copia codigo Lean, solo
docstrings, firma de una linea y referencias cruzadas.
"""
import csv
import re
import sys
from pathlib import Path

SRC = Path(sys.argv[1] if len(sys.argv) > 1 else str(Path.home() / "montecristi-src"))
DST = Path(sys.argv[2] if len(sys.argv) > 2 else Path(__file__).resolve().parent)
FUENTE = "https://github.com/dsanchezp18/leyes-ecuador-lean"

CARPETAS = {"Constitucion": ("constitucion", "CRE", "cre"),
            "CodigoTrabajo": ("codigo-trabajo", "CT", "ct"),
            "Acuerdos": ("acuerdos", "ACU", "acu")}
DECL = re.compile(r"^(?:(?:private|protected|noncomputable|partial|unsafe)\s+)*"
                  r"(def|theorem|lemma|abbrev|inductive|structure|instance|class)\s+([^\s:({\[]+)")
KIND_ES = {"def": "definicion", "abbrev": "definicion", "theorem": "teorema", "lemma": "teorema",
           "inductive": "tipo", "structure": "tipo", "instance": "instancia", "class": "tipo"}
ART = re.compile(r"Arts?\.\s*(\d+)(?:\s*(?:,\s*)?(?:numerales?\s+|\.)(\d+))?")


def kebab(s):
    s = re.sub(r"([a-z0-9])([A-Z])", r"\1-\2", s)
    s = re.sub(r"[^A-Za-z0-9]+", "-", s).strip("-").lower()
    return s or "x"


def una_linea(s, n=160):
    s = re.sub(r"\s+", " ", s).strip()
    return s if len(s) <= n else s[: n - 1].rstrip() + "…"


def seguro(linea):
    """Evita que el texto libre se parezca a sintaxis .lnd."""
    if re.match(r"^\s*(@|---|//|#\s)", linea) or linea.strip() == "@@":
        return "  " + linea
    return linea


def cuerpo(texto):
    out = []
    for ln in texto.split("\n"):
        ln = ln.rstrip()
        out.append(seguro(ln))
    return "\n".join(out).strip()


def leer_modulo(path):
    txt = path.read_text(encoding="utf-8")
    lineas = txt.split("\n")
    titulo, intro = None, ""
    m = re.search(r"/-!\s*\n#\s+(.+?)\n(.*?)-/", txt, re.S)
    if m:
        titulo = m.group(1).strip()
        intro = "\n".join(l for l in m.group(2).split("\n")
                          if not l.startswith("Autor:")).strip()
    decls, seccion, i = [], "", 0
    while i < len(lineas):
        ln = lineas[i]
        ms = re.match(r"^/-!\s*##\s+(.+?)\s*-/\s*$", ln)
        if ms:
            seccion = ms.group(1)
        if ln.startswith("/--"):
            doc = [ln[3:]]
            j = i
            while "-/" not in lineas[j]:
                j += 1
                doc.append(lineas[j])
            doc[-1] = doc[-1].split("-/")[0]
            doc[0] = doc[0].lstrip()
            texto = "\n".join(doc).strip()
            k = j + 1
            while k < len(lineas) and (not lineas[k].strip() or lineas[k].startswith("@[")):
                k += 1
            md = DECL.match(lineas[k]) if k < len(lineas) else None
            if md:
                firma = lineas[k]
                kk = k
                while ":=" not in firma and "where" not in firma and kk + 1 < len(lineas) \
                        and lineas[kk + 1].startswith("  ") and kk - k < 3:
                    kk += 1
                    firma += " " + lineas[kk].strip()
                firma = re.split(r":=|\bwhere\b", firma)[0]
                decls.append(dict(kind=md.group(1), nombre=md.group(2), doc=texto,
                                  firma=una_linea(firma), seccion=seccion))
            i = j
        i += 1
    return titulo, intro, decls


def articulo_de(texto, nombre):
    m = ART.search(texto[:300])
    if m:
        return m.group(1), m.group(2) or ""
    m = re.match(r"art(\d+)", nombre)
    return (m.group(1), "") if m else ("", "")


def main():
    bloques = []  # dicts con todo lo necesario
    mods = []
    for carpeta, (dir_, norma, pref) in CARPETAS.items():
        for f in sorted((SRC / "LeyesEcuador" / carpeta).glob("*.lean")):
            if f.stem == "Remisiones":
                continue  # se genera desde data/remisiones/*.csv
            titulo, intro, decls = leer_modulo(f)
            mod = dict(dir=dir_, norma=norma, pref=pref, nombre=f.stem, mid=f"{pref}-{kebab(f.stem)}",
                       titulo=titulo or f.stem, intro=intro, ruta=f"LeyesEcuador/{carpeta}/{f.name}",
                       decls=[])
            usados = set()
            for d in decls:
                bid = f"{mod['mid']}-{kebab(d['nombre'].split('.')[-1])}"
                n = 2
                base = bid
                while bid in usados:
                    bid, n = f"{base}-{n}", n + 1
                usados.add(bid)
                a, num = articulo_de(d["doc"], d["nombre"])
                d.update(id=bid, art=a, num=num)
                mod["decls"].append(d)
                bloques.append(dict(d, mod=mod))
            mods.append(mod)

    # índice (norma, artículo[, numeral]) -> ids
    idx = {}
    for b in bloques:
        if b["art"]:
            key = (b["mod"]["norma"], b["art"])
            idx.setdefault(key, []).append(b)

    def destino_cre(art, num=""):
        c = idx.get(("CRE", art), [])
        if num:
            c2 = [b for b in c if b["num"] == num]
            c = c2 or c
        c = sorted(c, key=lambda b: b["kind"] in ("theorem", "lemma"))  # definiciones primero
        return c[0] if c else None

    # interpretaciones
    interp = []
    md = (SRC / "docs" / "interpretaciones.md").read_text(encoding="utf-8")
    for ln in md.split("\n"):
        m = re.match(r"^\|\s*(I-\d+)\s*\|\s*(.*?)\s*\|\s*(.*)\s*\|\s*([^|]+?)\s*\|$", ln)
        if m:
            iid, norma, decision, estado = m.groups()
            interp.append(dict(id=iid, norma=norma, decision=decision, estado=estado))
    ids_i = {i["id"] for i in interp}

    stats = dict(archivos=0, bloques=0)

    def escribir(rel, titulo, desc, pid, lista):
        p = DST / rel
        p.parent.mkdir(parents=True, exist_ok=True)
        out = [f"# {titulo}", una_linea(desc, 300), "",
               f"// perfil: lnd-1.1 · ámbito: demo/montecristi · id: {pid} · fuente: {FUENTE} (MIT)",
               "", "---", ""]
        for b in lista:
            out.append(b.rstrip("\n"))
            out.append("")
        p.write_text("\n".join(out), encoding="utf-8")
        stats["archivos"] += 1
        stats["bloques"] += len(lista)

    def bloque(tipo, bid, campos, texto, rels=()):
        l = [f"@{tipo} {bid}"]
        for k, v in campos:
            if v != "":
                l.append(f"{k}: {una_linea(str(v), 400)}")
        for r in rels:
            l.append(f"rel: {r}")
        if texto:
            l.append("")
            l.append(cuerpo(texto))
        l.append("@@")
        return "\n".join(l)

    for mod in mods:
        lista = []
        lista.append(bloque("nota", mod["mid"],
                            [("titulo", mod["titulo"]), ("norma", mod["norma"]), ("modulo", mod["nombre"]),
                             ("declaraciones", len(mod["decls"])), ("fuente_lean", mod["ruta"])],
                            mod["intro"]))
        for d in mod["decls"]:
            rels = []
            for im in sorted(set(re.findall(r"\bI-\d+\b", d["doc"]))):
                if im in ids_i:
                    rels.append(f"interpretada_por @({im.lower()})")
            if mod["norma"] == "CT":
                vistos = set()
                for ma in re.finditer(r"Art\.\s*(\d+)(?:\.(\d+))?\s+de\s+la\s+Constituci", d["doc"]):
                    t = destino_cre(ma.group(1), ma.group(2) or "")
                    if t and t["id"] not in vistos and t["id"] != d["id"]:
                        vistos.add(t["id"])
                        rels.append(f"conforme_a @({t['id']})")
                mc = re.search(r"_conforme_art(\d+)", d["nombre"])
                if mc and not vistos:
                    t = destino_cre(mc.group(1))
                    if t:
                        rels.append(f"conforme_a @({t['id']})")
            art = d["art"] + (f".{d['num']}" if d["num"] else "")
            tit = f"{mod['norma']} Art. {art} · {d['nombre']}" if art else f"{mod['norma']} · {d['nombre']}"
            lista.append(bloque("nota", d["id"],
                                [("titulo", tit), ("norma", mod["norma"]), ("articulo", d["art"]),
                                 ("numeral", d["num"]), ("declaracion", KIND_ES[d["kind"]]),
                                 ("seccion", d["seccion"]), ("modulo", mod["nombre"]),
                                 ("firma", d["firma"])],
                                d["doc"], rels))
        escribir(f"{mod['dir']}/{kebab(mod['nombre'])}.lnd", mod["titulo"],
                 f"Módulo Lean «{mod['nombre']}» de Montecristi.lean convertido a .lnd.",
                 f"montecristi-{mod['mid']}", lista)

    # interpretaciones
    lista = []
    for i in interp:
        rels = []
        for mn in re.finditer(r"\b(CRE|CT)\s+([\d, y]+)", i["norma"]):
            for a in re.findall(r"\d+", mn.group(2)):
                cand = idx.get((mn.group(1), a))
                if cand:
                    rels.append(f"interpreta @({cand[0]['id']})")
        dec, _, fund = i["decision"].partition("Fundamento:")
        lista.append(bloque("decision", i["id"].lower(),
                            [("titulo", f"{i['id']} · {i['norma']}"), ("norma", i["norma"]),
                             ("estado", i["estado"]),
                             ("elegida", "sí" if i["estado"] in ("Decidida", "Convención") else "no")],
                            dec.strip() + (f"\n\nFundamento: {fund.strip()}" if fund.strip() else ""),
                            rels))
    escribir("interpretaciones.lnd", "Interpretaciones del proyecto",
             "Decisiones I-xx que el texto de la ley deja abiertas (docs/interpretaciones.md).",
             "montecristi-interpretaciones", lista)

    # remisiones
    lista = []
    ct_by_art = {}
    for b in bloques:
        if b["mod"]["norma"] == "CT" and b["art"]:
            ct_by_art.setdefault(b["art"], []).append(b)
    with open(SRC / "data/remisiones/codigo-trabajo-2005.csv", encoding="utf-8") as fh:
        for n, r in enumerate(csv.DictReader(fh), 1):
            rels = []
            for k, v in (("remite_desde", r["origen"]), ("remite_a", r["destino"])):
                c = ct_by_art.get(v)
                if c:
                    rels.append(f"{k} @({c[0]['id']})")
            lista.append(bloque("nota", f"rem-ct-{int(r['origen']):03d}-{int(r['destino']):03d}-{n:03d}",
                                [("titulo", f"CT Art. {r['origen']} remite a Art. {r['destino']} ({r['tipo']})"),
                                 ("norma", "CT"), ("origen", r["origen"]), ("destino", r["destino"]),
                                 ("tipo", r["tipo"])],
                                f"Contexto en el texto de 2005: «{r['contexto']}»", rels))
    with open(SRC / "data/remisiones/constitucion.csv", encoding="utf-8") as fh:
        for n, r in enumerate(csv.DictReader(fh), 1):
            rels = []
            c = destino_cre(r["articulo"])
            if c and r["parte"].startswith("Arts"):
                rels.append(f"remite_desde @({c['id']})")
            if "Trabajo" in r["referencia"] or "Trabajo" in r["tipo"]:
                rels.append("remite_a @(ct-principios)")
            est = r["estado_ley"] or "sin dato"
            lista.append(bloque("nota", f"rem-cre-{int(r['articulo']):03d}-{n:03d}",
                                [("titulo", f"CRE Art. {r['articulo']} menciona: {r['referencia']}"),
                                 ("norma", "CRE"), ("origen", r["articulo"]), ("tipo", r["tipo"]),
                                 ("parte", r["parte"])],
                                f"La Constitución ({r['parte']}, Art. {r['articulo']}) menciona «{r['referencia']}» "
                                f"({r['tipo']}). Estado de la norma: {est}.", rels))
    escribir("remisiones.lnd", "Remisiones entre normas",
             "Remisiones internas del Código del Trabajo (2005) y menciones de la Constitución a otras normas.",
             "montecristi-remisiones", lista)
    print(f"{stats['archivos']} archivos .lnd, {stats['bloques']} bloques escritos en {DST}")


main()
