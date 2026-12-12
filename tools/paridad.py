#!/usr/bin/env python3
"""Paridad del parser Go con lnd_check 1.2: vuelca el árbol CRUDO (sin canonizar claves ni valores).
Uso: python3 tools/paridad.py RUTA/lnd_check_v12.py archivo.lnd"""
import importlib.util, json, sys
spec = importlib.util.spec_from_file_location("lc", sys.argv[1]); lc = importlib.util.module_from_spec(spec); spec.loader.exec_module(lc)
K = lc.Palabras(); K.canon = lambda c, w: None
doc, _ = lc.parse(open(sys.argv[2], encoding="utf-8").read(), K)
out = {"intro": doc["intro"], "comments": doc["comments"],
       "items": [{"tipo": b["tipo"], "id": b["id"], "props": b["props"], "body": b["body"], "comments": b["comments"], "linea": b["linea"]} for b in doc["items"]]}
print(json.dumps(out, ensure_ascii=False, sort_keys=True))
