#!/usr/bin/env python3
"""Recall@k de Paquidermus sobre LoCoMo con el corpus de VENTANAS.

Cada bloque es una ventana de N turnos (locomo_a_ventanas.py) con id
`conv-sS-vK`. Para cada pregunta se busca el turno que cita el `evidence`
(D1:3 = sesión 1, turno 3) y se mide si cae dentro de alguna ventana del top-k.
Comparable de tú a tú con los otros dos runners: misma pregunta, mismo motor,
mismo k. La medida es «¿el turno que hace falta está en lo que se le da al
agente?».

Uso: locomo_runner_ventanas.py <locomo10.json> <workspace> [--k 5]
"""
import argparse
import json
import re
import subprocess
import sys
import time

PQ = "/home/ecuageek/.cache/pq-bench/paquidermus"


def turno_citado(qa):
    for ev in qa.get("evidence") or []:
        m = re.match(r"D(\d+):(\d+)", str(ev).strip())
        if m:
            return int(m.group(1)), int(m.group(2))
    return None


def buscar(ws, texto, k):
    r = subprocess.run(
        [PQ, "-C", ws, "query", texto, "--max", str(k), "--format", "json", "--keyword"],
        capture_output=True, text=True,
    )
    if r.returncode != 0:
        return []
    try:
        d = json.loads(r.stdout)
    except json.JSONDecodeError:
        return []
    if isinstance(d, dict):
        d = d.get("resultados") or d.get("results") or []
    return [(x.get("id", ""), x) for x in d]


def main():
    p = argparse.ArgumentParser()
    p.add_argument("locomo")
    p.add_argument("ws")
    p.add_argument("--k", type=int, default=5)
    p.add_argument("--corpus", default="", help="corpus.lnd para leer los rangos turnos: A-B")
    p.add_argument("--muestra", type=int, default=0, help="solo las N primeras preguntas")
    a = p.parse_args()

    # rangos turnos: A-B de cada ventana, leidos del corpus una sola vez
    rangos = {}
    if a.corpus:
        bid, lo, hi = None, 0, 0
        for linea in open(a.corpus, encoding="utf-8"):
            if linea.startswith("@nota "):
                bid = linea.split(None, 1)[1].strip()
            elif bid and linea.startswith("turnos:") and "-" in linea:
                m = re.findall(r"\d+", linea)
                if len(m) == 2:
                    rangos[bid] = (int(m[0]), int(m[1]))
                bid = None

    datos = json.load(open(a.locomo, encoding="utf-8"))
    preguntas = []
    for c in datos:
        cid = c.get("sample_id")
        for qa in c["qa"]:
            t = turno_citado(qa)
            if t:
                preguntas.append((cid, t[0], t[1], qa))
    if a.muestra:
        preguntas = preguntas[: a.muestra]

    aciertos = 0
    por_cat = {}
    t0 = time.time()
    for i, (cid, s, t, qa) in enumerate(preguntas, 1):
        # el bloque correcto es la ventana que CONTIENE el turno t
        pref = f"{cid}-s{s}-v"
        ids = [x[0].split("#")[-1] for x in buscar(a.ws, qa["question"], a.k)]
        ok = False
        for bid in ids:
            if not bid.startswith(pref):
                continue
            rng = rangos.get(bid)
            if rng and rng[0] <= t <= rng[1]:
                ok = True
                break
        aciertos += ok
        cat = qa.get("category")
        por_cat.setdefault(cat, [0, 0])
        por_cat[cat][1] += 1
        por_cat[cat][0] += ok
        if i % 200 == 0:
            print(f"  {i}/{len(preguntas)} · turno={aciertos/i:.1%}", file=sys.stderr)
    dur = time.time() - t0
    n = len(preguntas)
    print(json.dumps({
        "preguntas": n, "k": a.k,
        "recall_turno_at_k": round(aciertos / n, 4),
        "por_categoria": {str(c): {"n": v[1], "turno": round(v[0] / v[1], 4)} for c, v in sorted(por_cat.items())},
        "segundos": round(dur, 1), "ms_por_consulta": round(1000 * dur / n, 1),
    }, ensure_ascii=False, indent=1))


if __name__ == "__main__":
    main()
