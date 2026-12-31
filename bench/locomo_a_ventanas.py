#!/usr/bin/env python3
"""LoCoMo a .lnd con VENTANAS de turnos (la palanca 2 de la hoja de ruta).

Medido el 31-dic: un bloque por sesión acierta el 82,0 % (pero cada bloque
tiene ~20 turnos: mucho texto que se difumina) y un bloque por turno acierta
solo el 50,0 % (demasiado poco texto para encontrarse). Este conversor busca
el punto medio: ventanas de N turnos con solape de S.

Cada ventana lleva los ids de turno que contiene, para poder comprobar si el
turno que cita el `evidence` cayó dentro de alguna ventana del top-k.

Uso: locomo_a_ventanas.py <locomo10.json> <salida.lnd> [--ventana 4] [--solape 2]
"""
import argparse
import json
import re


def limpiar(texto):
    """Quita lo que el validador marca (LND-SEC-004): ancho cero y control."""
    return "".join(
        c for c in texto
        if not (
            c.isspace() and c not in " \t"
            or 0x200B <= ord(c) <= 0x200F
            or 0x202A <= ord(c) <= 0x202E
            or 0xFE00 <= ord(c) <= 0xFE0F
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
        out.append((int(k.split("_")[1]), conv.get(f"{k}_date_time", ""), conv[k]))
    return out


def main():
    p = argparse.ArgumentParser()
    p.add_argument("locomo")
    p.add_argument("salida")
    p.add_argument("--ventana", type=int, default=4)
    p.add_argument("--solape", type=int, default=2)
    a = p.parse_args()

    datos = json.load(open(a.locomo, encoding="utf-8"))
    total_turnos = 0
    bloques = 0
    with open(a.salida, "w", encoding="utf-8") as f:
        f.write(
            "# LoCoMo · ventanas de turnos\n"
            f"Convertido del dataset publico snap-research/locomo (locomo10.json) "
            f"con ventanas de {a.ventana} turnos y solape {a.solape}.\n\n"
            "// perfil: lnd-1.2 · claves: es · ambito: bench/locomo-ventanas\n\n"
            "---\n\n"
        )
        for c in datos:
            cid = c.get("sample_id", "conv")
            for n, fecha, turnos in sesiones(c["conversation"]):
                i = 0
                while i < len(turnos):
                    trozo = turnos[i : i + a.ventana]
                    if not trozo:
                        break
                    quien = " y ".join(dict.fromkeys(t.get("speaker", "") for t in trozo))
                    cuerpo = "\n".join(
                        nilai(t) for t in trozo
                    )
                    f.write(
                        f"@nota {cid}-s{n}-v{i + 1}\n"
                        f"titulo: {quien} · sesion {n} turnos {i + 1}-{i + len(trozo)}\n"
                        f"sala: {cid}\n"
                        f"sesion: {n}\n"
                        f"turnos: {i + 1}-{i + len(trozo)}\n"
                        f"fecha: {fecha}\n"
                        f"\n"
                        f"{cuerpo}\n"
                        f"@@\n\n"
                    )
                    bloques += 1
                    total_turnos += len(trozo)
                    if i + a.ventana >= len(turnos):
                        break
                    i += max(1, a.ventana - a.solape)
    print(f"escrito {a.salida} · {bloques} bloques · {total_turnos} turnos en ventanas")


def nilai(turno):
    quien = turno.get("speaker", "")
    texto = limpiar(" ".join(str(turno.get("text", "")).split()))
    return f"{quien}: {texto}"


if __name__ == "__main__":
    main()
