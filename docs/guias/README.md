# Guías de Paquidermus

Una guía por capacidad. Si vienes a resolver algo concreto, empieza por la
fila que te toca: cada una es autónoma y se puede leer en 5 minutos.

## Primeros pasos

| Guía | Para qué | Tiempo |
|---|---|---|
| [01 · Instalación y primer índice](01-instalacion.md) | bajar el binario, indexar una carpeta, primera consulta | 3 min |
| [02 · Conectar un agente por MCP](02-mcp.md) | que Claude/Codex/Cursor lean tu memoria | 5 min |

## Recuperar con evidencia

| Guía | Para qué | Tiempo |
|---|---|---|
| [03 · Búsqueda: query, context y recall](03-busqueda.md) | las tres formas de preguntar y cuándo usar cada una | 6 min |
| [04 · Citas verificables: resolve y anchors](04-citas.md) | comprobar que un agente no se inventa la fuente | 5 min |
| [05 · Qué cambió: changes y cursores](05-cambios.md) | poner al día a un agente sin releer todo | 4 min |
| [06 · Recuperación en 4 carriles (recall y RRF)](06-recall-4-carriles.md) | BM25, vector, grafo y tiempo fundidos con aritmética exacta | 6 min |

## Ponerlo en producción

| Guía | Para qué | Tiempo |
|---|---|---|
| [07 · Servidor HTTP y multi-namespace](07-servidor.md) | `paquidermus serve`, tokens, namespaces, Docker | 8 min |
| [08 · Ingesta: inbox, P0 y digest](08-ingesta.md) | soltar ficheros y que entren validados | 6 min |
| [09 · Embeddings y modo híbrido](09-embeddings.md) | vectores locales, coste, cuándo ayudan y cuándo no | 6 min |
| [10 · Memoria: qué mide y cómo se compara](10-medido.md) | LoCoMo, números propios y la línea base honesta | 5 min |

## Blindaje y gobernanza

| Guía | Para qué | Tiempo |
|---|---|---|
| [11 · Memory Defense: secretos y PII](11-memory-defense.md) | redactar o bloquear antes de indexar | 5 min |
| [12 · Integridad y firmas](12-integridad.md) | manifiesto Ed25519, HMAC, deltas auditables | 6 min |
| [13 · `@baul`: bloques cifrados y agilidad](13-baul.md) | lo que no debe verse en claro, y rotar algoritmos | 6 min |
| [14 · Deltas, outbox y reconciliación](14-deltas.md) | trabajo sin red y convergencia | 7 min |

## Si escribes código

| Guía | Para qué | Tiempo |
|---|---|---|
| [15 · Lenguajes y esquema](15-lenguaje-esquema.md) | `.lnd` en es/en/zh y el esquema como dato | 5 min |
| [16 · Validador y trinquete](16-validador.md) | P0/P1/P2, `--estricto-nuevo`, `.lnd-baseline`, CI | 6 min |

---

**Convención de cada guía**: qué problema resuelve · el comando mínimo · los
campos o claves que importan · dos errores típicos · qué está medido y qué no.

Índice general del producto: [`../../README.md`](../../README.md). La
especificación del formato vive en
[lnd-format](https://github.com/vikingux/lnd-format).
