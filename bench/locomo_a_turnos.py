#!/usr/bin/env python3
"""Convertir LoCoMo a .lnd con un bloque POR TURNO (granularidad fina).

La medición base (locomo_to_lnd.py) hace un bloque por sesión: el bloque
correcto es la sesión que cita el `evidence`. Pero el dataset cita un turno
concreto (D1:3 = sesión 1, turno 3), y un agente que recibe la sesión entera
recibe mucho más texto del que hace falta.

Este conversor hace un bloque por turno, con id `conv-sN-tM`, y el runner mide
si ese turno exacto entra en el top-k. Es la comparación honesta entre dos
granularidades del mismo motor: sesión (gruesa) frente a turno (fina).

Uso: locomo_a_turnos.py <locomo10.json> <salida.lnd>
"""
import json
import re
import sys


def limpiar(texto):
    """Quita caracteres que el validador marca (LND-SEC-004): de ancho cero,
    de control y selectores de variación. Un emoji con ZWJ es texto legítimo
    del dataset, pero el formato los considera peligrosos y el corpus tiene
    que validar limpio para que la medición sea sobre un documento válido."""
    return "".join(
        c for c in texto
        if not (
            c.isspace() and c not in " \t"
            or 0x200B <= ord(c) <= 0x200F   # ZWSP, ZWNJ, ZWJ, LRM, RLM
            or 0x202A <= ord(c) <= 0x202E
            or 0xFE00 <= ord(c) <= 0xFE0F   # selectores de variación
            or 0x2060 <= ord(c) <= 0x206F
            or ord(c) < 0x20 and c not in "\t"
        )
    )


def sesiones(conv):
    out = []
    for k in sorted(
        (k for k in conv if re.fullmatch(r"session_\d+", k)),
        key=lambda s: int(s.split("_")[1]),
    ):
        n = int(k.split("_")[1])
        out.append((n, conv.get(f"{k}_date_time", ""), conv[k]))
    return out


def main(src, dst):
    datos = json.load(open(src, encoding="utf-8"))
    total = 0
    with open(dst, "w", encoding="utf-8") as f:
        f.write(
            "# LoCoMo · un bloque por turno\n"
            "Convertido del dataset publico snap-research/locomo (locomo10.json) "
            "para medir la recuperacion a granularidad de turno.\n\n"
            "// perfil: lnd-1.2 · claves: es · ambito: bench/locomo-turnos\n\n"
            "---\n\n"
        )
        for c in datos:
            cid = c.get("sample_id", "conv")
            for n, fecha, turnos in sesiones(c["conversation"]):
                for i, t in enumerate(turnos, 1):
                    quien = t.get("speaker", "")
                    texto = limpiar(" ".join(str(t.get("text", "")).split()))
                    f.write(
                        f"@nota {cid}-s{n}-t{i}\n"
                        f"titulo: {quien} · sesion {n} turno {i}\n"
                        f"sala: {cid}\n"
                        f"sesion: {n}\n"
                        f"turno: {i}\n"
                        f"ponente: {quien}\n"
                        f"\n"
                        f"{texto}\n"
                        f"@@\n\n"
                    )
                    total += 1
    print(f"escrito {dst} · {total} bloques")


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
