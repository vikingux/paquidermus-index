#!/usr/bin/env python3
"""Convierte el dataset LoCoMo (snap-research/locomo, locomo10.json) a .lnd.

Un archivo por conversación (10), un bloque por sesión (54 sesiones en conv-26)
y un bloque por turno dentro de la sesión no: se deja el texto de la sesión
como cuerpo del bloque, que es lo que el índice va a trocear por bloques.

Lo que se mide es RECUPERAR la sesión/dia correcto para cada pregunta (el
«evidence» del dataset es D1:3 = sesión 1, turno 3). El bloque tiene que
contener el turno citado en su texto, que es la condición que un índice
humano puede cumplir sin LLM.

Uso: loCoMo_to_lnd.py <locomo10.json> <salida.lnd>
"""
import json
import re
import sys


def sesiones(conv):
    """Devuelve [(n, fecha, [turnos])] ordenadas por número de sesión."""
    out = []
    for k in sorted(
        (k for k in conv if re.fullmatch(r"session_\d+", k)),
        key=lambda s: int(s.split("_")[1]),
    ):
        n = int(k.split("_")[1])
        out.append((n, conv.get(f"{k}_date_time", ""), conv[k]))
    return out


def bloque_sesion(cid, n, fecha, turnos):
    """Un @nota por sesión con el texto completo de los turnos."""
    lineas = []
    for i, t in enumerate(turnos, 1):
        quien = t.get("speaker", "")
        texto = " ".join(str(t.get("text", "")).split())
        lineas.append(f"{i}. {quien}: {texto}")
    # El cuerpo del bloque va tras las claves, sin indentar y sin «@@» al
    # abrir; el «@@» solo cierra al final (ver examples/es/hello.lnd).
    cuerpo = "\n".join(lineas)
    return (
        f"@nota {cid}-s{n}\n"
        f"titulo: Sesion {n} de {cid} ({fecha})\n"
        f"sala: {cid}\n"
        f"sesion: {n}\n"
        f"\n"
        f"{cuerpo}\n"
        f"@@\n"
    )


def main(src, dst):
    datos = json.load(open(src, encoding="utf-8"))
    with open(dst, "w", encoding="utf-8") as f:
        f.write(
            "# LoCoMo · benchmark de recuperacion de memoria\n"
            "Convertido del dataset publico snap-research/locomo (locomo10.json) "
            "para medir Recall@k de Paquidermus.\n\n"
            "// perfil: lnd-1.2 · claves: es · ambito: bench/locomo\n\n"
            "---\n\n"
        )
        for c in datos:
            cid = c.get("sample_id", "conv")
            conv = c["conversation"]
            f.write(f"@heading h-{cid}\n")
            f.write(f"texto: {cid}\n")
            f.write("nivel: 1\n@@\n\n")
            for n, fecha, turnos in sesiones(conv):
                f.write(bloque_sesion(cid, n, fecha, turnos) + "\n")
    print(f"escrito {dst}")


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
