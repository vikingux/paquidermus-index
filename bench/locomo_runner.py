#!/usr/bin/env python3
"""Mide Recall@k de Paquidermus sobre LoCoMo (locomo10.json).

Que se mide y por que asi
-------------------------
LoCoMo publica respuestas de texto libre y lo normal es medirlas con un LLM
como juez (Mem0, Zep...). Eso no es reproducible aqui ni es lo que Paquidermus
hace: Paquidermus NO responde, BUSCA. Asi que lo honesto es medir lo que si
es suyo:

  Recall@k de la sesion correcta.  Para cada pregunta el dataset trae
  «evidence: [D1:3, ...]» = sesion 1, turno 3. La sesion correcta es la del
  primer D, y el bloque que hay que recuperar es el @nota <conv>-s<sesion>.
  Si el bloque de la sesion citada esta entre los k primeros resultados,
  acierta. El turno concreto queda dentro del bloque, asi que «la sesion
  correcta en el top-k» es una cota superior razonable de «el dato esta a
  mano», no una medida de comprension.

Se corre con el binario de `pq query --format json`, una consulta por pregunta,
contra el índice del corpus entero (282 bloques, 10 conversaciones).

Uso: locomo_runner.py <locomo10.json> <workspace-pq> [--k 5] [--muestra N]
"""
import argparse
import json
import re
import subprocess
import sys
import time

PQ = "/home/ecuageek/.cache/pq-bench/paquidermus"


def sesion_citada(qa):
    """Sesion del primer «D<n>:<turno>» del evidence."""
    for ev in qa.get("evidence") or []:
        m = re.match(r"D(\d+):", str(ev).strip())
        if m:
            return int(m.group(1))
    return None


def buscar(pq, ws, texto, k):
    """Devuelve los ids de los k primeros bloques."""
    r = subprocess.run(
        [PQ, "-C", ws, "query", texto, "--max", str(k), "--format", "json"],
        capture_output=True, text=True,
    )
    if r.returncode != 0:
        return []
    try:
        datos = json.loads(r.stdout)
    except json.JSONDecodeError:
        return []
    if isinstance(datos, dict):
        datos = datos.get("resultados") or datos.get("results") or []
    return [d.get("id", "") for d in datos]


def main():
    p = argparse.ArgumentParser()
    p.add_argument("locomo")
    p.add_argument("ws")
    p.add_argument("--k", type=int, default=5)
    p.add_argument("--muestra", type=int, default=0, help="0 = todas")
    p.add_argument("--categoria", type=int, default=0, help="0 = todas")
    a = p.parse_args()

    datos = json.load(open(a.locomo, encoding="utf-8"))
    preguntas = []
    for c in datos:
        cid = c.get("sample_id")
        for qa in c["qa"]:
            s = sesion_citada(qa)
            if s is None:
                continue
            if a.categoria and qa.get("category") != a.categoria:
                continue
            preguntas.append((cid, s, qa))
    if a.muestra:
        preguntas = preguntas[: a.muestra]

    aciertos = 0
    por_cat = {}
    t0 = time.time()
    for i, (cid, s, qa) in enumerate(preguntas, 1):
        esperado = f"{cid}-s{s}"
        ids = buscar(PQ, a.ws, qa["question"], a.k)
        # el id puede venir como «doc.lnd#id» o «id»
        ids_planos = [x.split("#")[-1] for x in ids]
        ok = esperado in ids_planos
        aciertos += ok
        cat = qa.get("category")
        por_cat.setdefault(cat, [0, 0])
        por_cat[cat][1] += 1
        por_cat[cat][0] += ok
        if i % 100 == 0:
            print(f"  {i}/{len(preguntas)} · Recall@{a.k}={aciertos/i:.1%}", file=sys.stderr)
    dur = time.time() - t0

    res = {
        "preguntas": len(preguntas),
        "k": a.k,
        "recall_at_k": round(aciertos / len(preguntas), 4) if preguntas else 0,
        "por_categoria": {
            str(c): {"n": v[1], "recall": round(v[0] / v[1], 4)} for c, v in sorted(por_cat.items())
        },
        "segundos": round(dur, 1),
        "ms_por_consulta": round(1000 * dur / len(preguntas), 1) if preguntas else 0,
        "binario": "paquidermus v0.5.1 (build local de developing/paquidermus-core, commit f7f348f)",
    }
    print(json.dumps(res, ensure_ascii=False, indent=1))


if __name__ == "__main__":
    main()
