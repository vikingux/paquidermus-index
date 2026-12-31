#!/usr/bin/env python3
"""Líneas base para leer junto al resultado de Paquidermus en LoCoMo.

  · azar:  k/N sesiones (N = sesiones del corpus: 282 bloques).
  · leer todo: si lees las 282 sesiones enteras, aciertas el 100 % — pero el
    coste es 282 bloques de contexto, no 5. Sirve para enseñar el numerador:
    Paquidermus acierta el bloque correcto en el top-5 leyendo 5 de 282
    (1,8 % del corpus), no el corpus entero.
  · solo-consulta-antes-del-index: un BM25 de «coger las palabras de la
    pregunta» sin índice; se mide para tener un suelo honesto.

Uso: baseline.py <locomo10.json> <resultado-k5.json>
"""
import json
import math
import re
import sys
from collections import Counter


def sesiones_corpus(locomo_path):
    """Devuelve {clave 'conv-NN-sM': texto, ...} con el texto de cada sesión."""
    d = json.load(open(locomo_path, encoding="utf-8"))
    out = {}
    for c in d:
        cid = c["sample_id"]
        conv = c["conversation"]
        for k in conv:
            m = re.fullmatch(r"session_(\d+)", k)
            if not m:
                continue
            n = int(m.group(1))
            texto = " ".join(str(t.get("text", "")) for t in conv[k])
            out[f"{cid}-s{n}"] = texto
    return out


def tokens(s):
    return [w for w in re.findall(r"[a-z0-9']+", s.lower()) if len(w) > 2]


def bm25(corpus, pregunta, topk):
    """BM25 ingenuo (k1=1.5, b=0.75) sobre los textos de sesión. Es el suelo:
    palabras sueltas, sin indexar, sin campos, sin vector."""
    docs = {k: tokens(v) for k, v in corpus.items()}
    n = len(docs)
    avg = sum(len(t) for t in docs.values()) / n
    df = Counter()
    for t in docs.values():
        for w in set(t):
            df[w] += 1
    q = tokens(pregunta)
    notas = {}
    for k, t in docs.items():
        tf = Counter(t)
        s = 0.0
        for w in q:
            if w not in tf:
                continue
            idf = math.log(1 + (n - df[w] + 0.5) / (df[w] + 0.5))
            s += idf * tf[w] * 2.5 / (tf[w] + 1.5 * (1 - 0.75 + 0.75 * len(t) / avg))
        notas[k] = s
    return [k for k, _ in sorted(notas.items(), key=lambda x: -x[1])[:topk]]


def main():
    locomo, res_path = sys.argv[1], sys.argv[2]
    corpus = sesiones_corpus(locomo)
    N = len(corpus)
    res = json.load(open(res_path, encoding="utf-8"))
    datos = json.load(open(locomo, encoding="utf-8"))

    # preguntas igual que el runner
    preguntas = []
    for c in datos:
        cid = c["sample_id"]
        for qa in c["qa"]:
            s = None
            for ev in qa.get("evidence") or []:
                m = re.match(r"D(\d+):", str(ev).strip())
                if m:
                    s = int(m.group(1))
                    break
            if s is not None:
                preguntas.append((cid, s, qa))

    k = res["k"]
    # azar: k sesiones de N
    azar = k / N
    # BM25 ingenuo
    aciertos = 0
    for cid, s, qa in preguntas:
        top = bm25(corpus, qa["question"], k)
        aciertos += f"{cid}-s{s}" in top
    bm25_recall = aciertos / len(preguntas)

    print(json.dumps({
        "corpus_bloques": N,
        "bloques_leidos_en_top_k": k,
        "porcentaje_del_corpus_leido": round(100 * k / N, 2),
        "azar": round(azar, 4),
        "bm25_ingenuo_sin_indice": round(bm25_recall, 4),
        "pq_recall_at_k": res["recall_at_k"],
        "ganancia_sobre_bm25": round(100 * (res["recall_at_k"] / bm25_recall - 1), 1),
        "leer_todo_el_corpus": 1.0,
        "ms_por_consulta_pq": res["ms_por_consulta"],
    }, ensure_ascii=False, indent=1))


if __name__ == "__main__":
    main()
