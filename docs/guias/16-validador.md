# 16 · Validador y trinquete

**Problema**: el repo tiene años de documentos con avisos; si cuentas todos,
el CI nunca pasa y nadie lo mira. Si no cuentas ninguno, la deuda crece.

## Severidades

| Nivel | Qué es | Dónde bloquea |
|---|---|---|
| **P0** (`error`) | `@@` sin bloque, id duplicado, referencia rota, HMAC/firma rota, un original WORM modificado | siempre. **Nunca se perdona** |
| **P1** (`aviso` en archivo nuevo o tocado) | falta `@fuente` en documento nuevo, `@claim` verificado sin hash (`LND-INT-003`), `lndfmt` no aplicado | bloquea en archivos nuevos |
| **P2** | sinónimos de idioma, normalización NFD, sugerencias | cola |

## El trinquete

La deuda heredada se congela en `.lnd-baseline` (ruta + sha256), generado con:

```bash
python3 tools/lnd_baseline.py --generar
python3 tools/lnd_check_v12.py --estricto-nuevo archivo.lnd
```

Reglas, y son las tres que importan:

1. Archivo en el baseline **con el mismo sha256** → sus avisos se perdonan.
2. Archivo **nuevo**, o **en el baseline pero modificado** (cambió el sha256)
   → cuenta entero.
3. Un **error** no se perdona nunca, en ningún archivo.

Sin baseline no hay trinquete: cuenta todo (fail-closed).

El JSON mantiene `errores` y `avisos` **separados**, para que nadie los sume
por error:

```json
[{"archivo":"x.lnd","bloques":27,"errores":0,"avisos":804,"diagnosticos":[…]}]}
```

## Uso en CI

```yaml
- name: validador (trinquete)
  run: python3 lnd-format/tools/lnd_check_v12.py --estricto-nuevo $(git ls-files '*.lnd')
```

Es lo que corre el CI de `paquidermus-index` (job `format`) en cada push y
cada PR. Estado actual: **0 errores** y 804 avisos congelados en 26 archivos.

## Otros comandos del validador

```bash
lnd validate --strict archivo.lnd
lnd validate --format json --dlp archivo.lnd
lnd fmt --check archivo.lnd          # ¿está formateado?
lnd fmt -w archivo.lnd --indices     # formatear y regenerar los «// ids:»
lnd emit-plan archivo.lnd            # el plan que el documento pide (necesidades, fallos)
lnd conformance fixtures.json --json # paridad entre implementaciones (L0-L4)
```

## Errores típicos

- **Editar `.lnd-baseline` a mano para que pase**: el trinquete compara el
  sha256 del **archivo**, y el baseline no es un archivo `.lnd` normal: tocarlo
  sin fecha es la forma de que la deuda deje de ser creíble. Se regenera con la
  herramienta, no a mano.
- **Bajar una regla a aviso para que un documento pase**: eso se decide en un
  `@decision`, no en el momento del commit.

**Antes**: [15 · Lenguaje y esquema](15-lenguaje-esquema.md). **Volver a**:
[Índice de guías](README.md).
