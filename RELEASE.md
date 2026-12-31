# Cómo se publica una versión

Una versión estable no es «la que pasó el CI». Este documento dice qué se
exige y qué falta cuando algo se publica como *prerelease*.

## Por qué v0.6.0-dev se publicó como prerelease

Fecha: 31-dic-2026. El árbol estaba verde (CI en verde, `go test ./...` en los
24 paquetes, 40 pruebas del validador) y `/healthz` respondía
`{"status":"ok","vectors":true}`. Aun así se marcó `--prerelease` por tres
razones, ninguna de ellas un fallo conocido:

1. **El número lo dice en el nombre** (`-dev`): la convención se hizo antes de
   comprobar el contenido. Si el árbol está listo, la salida correcta no es
   dejar el `-dev`, es **rehacer el tag sin sufijo** (ver más abajo).
2. **Sin firma de la release**: los binarios se publican con `SHA256SUMS`,
   pero no van firmados con Ed25519 (firma dual `ed25519` + `ML-DSA`), que es
   lo que el plan pide para «hitos `Cerrado` y releases».
3. **Sin ceremonia de release**: no hay workflow de release ni etiqueta en los
   repos de dinero (`paquidermus-core` es privado y no tiene release todavía).

## Lo que sí está listo (comprobado el 31-dic)

| Comprobación | Resultado |
|---|---|
| `go build ./...` en core e index | rc=0 |
| `go test ./...` | core 13 paquetes ok · index 11 paquetes ok |
| Validador `lnd-format` | 40 pruebas ok |
| `lnd_check_v12.py --estricto-nuevo` sobre el corpus | 0 errores, 804 avisos congelados en 26 archivos |
| CI (`validate`, `format`) en `main` | verde |
| Servidor | `/healthz` → `{"status":"ok","vectors":true,"version":"v0.6.0-dev"}` |
| Contenedor `landdy-paquidermus` | recreado con la imagen nueva, sano |
| Binarios | `paquidermus` (estático) y `paquidermus-vec` (CGO), amd64 |
| Medición | LoCoMo 1 982 preguntas, tres granularidades y coste en texto |
| Documentación | README + 16 guías por feature + web |

## Lo que falta para estable (y es decisión, no deuda oculta)

1. **Rehacer el tag sin `-dev`**: `v0.6.0`. No se reescribe un tag publicado
   (rompe la cadena de suministro): se crea el tag nuevo sobre el mismo commit
   y se deja el `-dev` como estaba.
2. **Firmar los artefactos** (Ed25519, y dual con ML-DSA cuando esté el
   perfil pos-cuántico). Hoy se publica `SHA256SUMS` y nada más.
3. **Publicar `paquidermus-core`**: es privado y no tiene tag ni release; el
   `lnd` que se instala hoy es un build local del árbol (no hay artefacto
   descargable).
4. **Una versión sin `-dev` en el árbol**: hecho. `tools/build.sh` y
   `indice.Version` dicen `v0.6.0` desde el 31-dic (antes decían `v0.5.1`, que
   era peor: un build local reportaba la versión anterior).
5. **Cerrar la deuda de API**: `digest_chunk_solape` es nueva y no está
   congelada; conviene una ronda de uso antes de prometer estabilidad.

## La receta (cuando toque)

```bash
cd ~/developing/paquidermus-index
git status --porcelain           # limpio
go build ./... && go test ./...  # verde
VERSION=v0.6.0 bash tools/build.sh
./dist/paquidermus --version     # debe decir v0.6.0
# zip con paquidermus, paquidermus-vec, LICENSE, README.md, README-AI.lnd, esquema/
# SHA256SUMS + firma
git tag -a v0.6.0 -m "Paquidermus v0.6.0"
git push origin v0.6.0
gh release create v0.6.0 --title "Paquidermus v0.6.0" --notes-file notas.md \
   paquidermus-v0.6.0-linux-amd64.zip SHA256SUMS SHA256SUMS.sig
```

Nunca `--prerelease` si el número no lleva sufijo, y nunca un `-dev` como
«Latest»: una prerelease no reemplaza a la estable anterior (`v0.5.1`).

## Después de publicar

- Comprobar en la página de releases que el zip se descarga y el `SHA256SUMS`
  coincide (`sha256sum -c`).
- Actualizar el badge y el enlace del README a la versión nueva.
- Anunciar en el `bitacora.lnd` de `paquidermus-core`.
