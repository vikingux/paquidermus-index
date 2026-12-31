#!/usr/bin/env python3
"""Mide Recall@k de Paquidermus sobre LoCoMo a granularidad de TURNO.

El runner base (locomo_runner.py) mide si el bloque-sesión correcto está en el
top-k. Aquí el corpus tiene un bloque por turno (locomo_a_turnos.py) y el
objetivo es el turno exacto que cita el `evidence` (D1:3 → conv-s1-t3).

Comparación honesta: mismo motor, mismo índice, dos granularidades.
  · sesión: 272 bloques, el acierto es la sesión (mucho texto por bloque)
  · turno: 5882 bloques, el acierto es el turno exacto (poco texto, pero hay
    que discriminar entre 20 turnos de la misma sesión)

Uso: locomo_runner_turnos.py <locomo10.json> <workspace-pq> [--k 5]
"""
import argparse
import json
import re
import subprocess
import sys
import time

PQ = "/home/ecuageek/.cache/pq-bench/paquidermus"


def turno_citado(qa):
    """(sesión, turno) del primer «D<n>:<turno>» del evidence."""
    for ev in qa.get("evidence") or []:
        m = re.match(r"D(\d+):(\d+)", str(ev).strip())
        if m:
            return int(m.group(1)), int(m.group(2))
    return None


def buscar(pq, ws, texto, k):
    r = subprocess.run(
        [PQ, "-C", ws, "query", texto, "--max", str(k), "--format", "json", "--keyword"],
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
    p.add_argument("--muestra", type=int, default=0)
    a = p.parse_args()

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
    aciertos_sesion = 0
    por_cat = {}
    t0 = time.time()
    for i, (cid, s, t, qa) in enumerate(preguntas, 1):
        esperado = f"{cid}-s{s}-t{t}"
        ids = [x.split("#")[-1] for x in buscar(PQ, a.ws, qa["question"], a.k)]
        ok = esperado in ids
        # el acierto "de sesión" es más fácil: basta con un turno de la sesión
        ok_ses = ok or any(x.startswith(f"{cid}-s{s}-") for x in ids)
        aciertos += ok
        aciertos_sesion += ok_ses
        cat = qa.get("category")
        por_cat.setdefault(cat, [0, 0, 0])
        por_cat[cat][2] += 1
        por_cat[cat][1] += ok
        por_cat[cat][0] += ok_ses
        if i % 200 == 0:
            print(f"  {i}/{len(preguntas)} · turno={aciertos/i:.1%} sesion={aciertos_sesion/i:.1%}", file=sys.stderr)
    dur = time.time() - t0
    n = len(preguntas)
    print(json.dumps({
        "preguntas": n,
        "k": a.k,
        "recall_turno_at_k": round(aciertos / n, 4) if n else 0,
        "recall_sesion_at_k": round(aciertos_sesion / n, 4) if n else 0,
        "por_categoria": {
            str(c): {"n": v[2], "turno": round(v[1] / v[2], 4), "sesion": round(v[0] / v[2], 4)}
            for c, v in sorted(por_cat.items())
        },
        "segundos": round(dur, 1),
        "ms_por_consulta": round(1000 * dur / n, 1) if n else 0,
    }, ensure_ascii=False, indent=1))


if __name__ == "__main__":
    main()
