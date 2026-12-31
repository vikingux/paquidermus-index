#!/usr/bin/env python3
"""Cuánto texto se le entrega al agente por pregunta, para cada granularidad.

El recall bruto premia bloques grandes (cubren más turnos, «aciertan» más).
La comparación honesta es **acierto por token**: cuántos caracteres hacen
falta en el top-k para encontrar el turno que se cita.

Uso: locomo_coste.py <locomo10.json> <workspace> [--k 5] [--muestra 200]
"""
import argparse
import json
import random
import re
import subprocess

PQ = "/home/ecuageek/.cache/pq-bench/paquidermus"


def turno_citado(qa):
    for ev in qa.get("evidence") or []:
        m = re.match(r"D(\d+):(\d+)", str(ev).strip())
        if m:
            return int(m.group(1)), int(m.group(2))
    return None


def main():
    p = argparse.ArgumentParser()
    p.add_argument("locomo")
    p.add_argument("ws")
    p.add_argument("--k", type=int, default=5)
    p.add_argument("--muestra", type=int, default=200)
    a = p.parse_args()
    datos = json.load(open(a.locomo, encoding="utf-8"))
    preguntas = []
    for c in datos:
        for qa in c["qa"]:
            t = turno_citado(qa)
            if t:
                preguntas.append((c.get("sample_id"), t[0], qa))
    random.seed(7)
    if a.muestra:
        preguntas = random.sample(preguntas, min(a.muestra, len(preguntas)))
    # tamaño real de cada bloque en el corpus: es lo que el agente acaba leyendo
    tam = {}
    import pathlib
    corpus = next(pathlib.Path(a.ws).glob("*.lnd"), None)
    if corpus:
        cur, buf = None, []
        for linea in corpus.read_text(encoding="utf-8").split("\n"):
            if linea.startswith("@nota ") or linea.startswith("@note "):
                if cur:
                    tam[cur] = len("\n".join(buf))
                cur, buf = linea.split(None, 1)[1].strip(), []
            elif cur is not None:
                if linea.strip() == "@@":
                    tam[cur] = len("\n".join(buf))
                    cur = None
                else:
                    buf.append(linea)
    total_chars = 0
    for cid, s, qa in preguntas:
        r = subprocess.run(
            [PQ, "-C", a.ws, "query", qa["question"], "--max", str(a.k),
             "--format", "json", "--keyword", "--campos", " "],
            capture_output=True, text=True,
        )
        try:
            d = json.loads(r.stdout)
        except json.JSONDecodeError:
            continue
        if isinstance(d, dict):
            d = d.get("resultados") or d.get("results") or []
        for x in d:
            bid = str(x.get("id", "")).split("#")[-1]
            total_chars += tam.get(bid, len(str(x.get("excerpt", ""))))
    n = len(preguntas)
    print(json.dumps({
        "workspace": a.ws, "k": a.k, "preguntas": n,
        "chars_por_pregunta": round(total_chars / n) if n else 0,
        "tokens_aprox": round(total_chars / n / 4) if n else 0,
    }))


if __name__ == "__main__":
    main()
