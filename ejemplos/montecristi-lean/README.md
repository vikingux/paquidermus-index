# Demo Paquidermus v0.5.1 · Montecristi.lean

Espacio de trabajo real de Paquidermus construido con [Montecristi.lean](https://github.com/dsanchezp18/leyes-ecuador-lean)
(Constitución del Ecuador y Código del Trabajo en Lean 4, licencia MIT, proyecto independiente).
Los `.lnd` se generan con `convertir_lnd.py` a partir de los docstrings del repo; no se copia código Lean.
La licencia original está en `LICENSE-Montecristi.lean.txt`.

| Qué | Cantidad |
|---|---|
| Archivos `.lnd` | 41 (40 generados + 1 nota de agente escrita a mano) |
| Bloques | 997 (699 Constitución · 65 Código del Trabajo · 3 acuerdos · 65 interpretaciones `@decision` · 164 remisiones · 1 nota de agente) |
| Relaciones | 153 (0 colgantes) |
| Índice | `.paquidermus/index.db` (lo crea `paquidermus scan`; no se versiona), unos 2,1 MB, scan inicial en ≈ 0,4 s |
| Memory Defense | `redact` (en `.paquidermus/config.lnd`) |

## Cómo usarlo

Necesitas el binario `paquidermus` v0.5.1 en el PATH (`paquidermus --version`). Desde esta carpeta:

```bash
paquidermus stats
paquidermus query "despido indemnización" --max 5
paquidermus query "jerarquía constitucional" --max 4
paquidermus recall "irrenunciabilidad de derechos del trabajador: Art. 326.2 de la Constitución y Art. 4 del Código del Trabajo" --max-tokens 700 --max 6
paquidermus get ct-terminacion-meses-indemnizacion
paquidermus rel ct-principios-art4-conforme-art326
```

### Citas vivas

```bash
paquidermus resolve "constitucion/trabajo.lnd · @nota cre-trabajo-valor-efectivo · h:934458bed5c9"
paquidermus resolve --all          # las 4 citas de agente/ejemplo-citas.lnd: ok
```

Para ver `stale`, trabaja sobre una copia (así esta carpeta no cambia):

```bash
cp -a . ~/pq-demo-stale && cd ~/pq-demo-stale
python3 - <<'PY'
p = "codigo-trabajo/terminacion.lnd"
s = open(p, encoding="utf-8").read()
open(p, "w", encoding="utf-8").write(s.replace("veinte y\n> cinco meses", "veinte\n> meses"))
PY
paquidermus scan && paquidermus resolve --all     # sale 5: la cita del Art. 188 queda stale
```

### Integridad firmada (la clave va fuera del workspace)

```bash
cp -a . ~/pq-demo-integ && cd ~/pq-demo-integ
mkdir -p ~/pq-demo-key
paquidermus integrity keygen --out ~/pq-demo-key/firma.key      # imprime la clave pública
paquidermus integrity build --key ~/pq-demo-key/firma.key
paquidermus integrity verify --pub CLAVE_PUBLICA                # ok
# edita cualquier .lnd, haz scan y vuelve a verificar: sale 4 y lista lo modificado
rm -r ~/pq-demo-key                                             # borra la clave privada
```

### Memory Defense

Con una copia, añade una nota con datos **sintéticos** (cédula `1700000001`, RUC `1700000001001`, correo `@example.com`):
tras `paquidermus scan`, `paquidermus get ID` los muestra como `[REDACTED:cedula_ec]`, `[REDACTED:ruc_ec]`,
`[REDACTED:email]`, y `paquidermus defense` lista el bloque sin guardar los valores. El archivo original no se toca.

## Regenerar desde cero

```bash
git clone --depth 1 https://github.com/dsanchezp18/leyes-ecuador-lean ~/montecristi-src
python3 convertir_lnd.py ~/montecristi-src .
paquidermus scan
```
