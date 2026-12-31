# 08 · Ingesta: inbox, P0 y digest

**Problema**: quieres soltar un fichero (texto, código, PDF, Word) y que entre
en la memoria ya validado, sin que un `.lnd` roto contamine el índice.

## El camino

```bash
# 1. dejas un .lnd en inbox/ del workspace (o lo subes por PUT /ingest/<ns>/...)
# 2. paquidermus lo digiere y lo indexa
paquidermus inbox
paquidermus scan
```

`inbox` digiere lo que haya en `inbox/` (o `inbox/AGENTE/`, una carpeta por
agente) en `digest/*.lnd` **sin tocar el original**:

- **sha256 idempotente**: si ya está, no lo repite.
- soporta texto, código, PDF y Office/OpenDocument.
- **los fallos quedan** en `.paquidermus/inbox-state.json` y `paquidermus inbox status --json` los lista.
- si algún fichero falla, sale con código 1.
- `--min-age` evita digerir un fichero que aún se está copiando.

## La puerta P0 (lo importante)

Un `.lnd` con **cualquier diagnóstico de nivel `error`** se rechaza: en
HTTP devuelve **400** `P0: <archivo> no entra en el índice: …` antes de
renombrarlo a `inbox/`. Los **avisos** no bloquean, y los `.md` no pasan por
la puerta.

Consecuencia práctica: el índice no se envenena con documentos inválidos, y el
que un agente suba basura no obliga a reindexar. Test: `TestIngestP0Gate`.

## Troceado y solape

Un fichero largo se parte en trozos (uno por `@nota`) de
`digest_chunk_chars` caracteres (1500 por defecto). Desde v0.6.0-dev hay
**solape** (`digest_chunk_solape`, 375 por defecto): la cola de un trozo se
repite al principio del siguiente, de modo que un dato que cae en el corte no
se pierde.

Medido en LoCoMo: sin solape, el turno exacto se acierta el 50 %; con ventanas
de 4 turnos y solape 2, **74,7 %**, con 4,3× menos texto que la sesión
entera. Test: `TestChunkTextSolape`.

## Las claves del server

```
digest_chunk_chars: 1500
digest_chunk_solape: 375
digest_max_mb: 2
```

`digest_chunk_solape: -1` apaga el solape; `0` usa `chunk/4`.

## Errores típicos

- **Subir un `.lnd` con un error** y esperar que entre «a medias»: entra el
  rechazo 400, no el documento. Arregla el `.lnd` con el validador y vuelve a
  subirlo.
- **Digest y scan en el mismo paso**: `inbox` escribe en `digest/`, y el
  `scan` posterior es lo que lo mete en el índice (o `inbox --watch`).

**Antes**: [07 · Servidor](07-servidor.md). **Después**:
[09 · Embeddings](09-embeddings.md).
