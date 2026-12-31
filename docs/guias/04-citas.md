# 04 · Citas verificables: resolve y anchors

**Problema**: un agente cita un dato; ¿cómo sabes que sigue siendo verdad y que
no se lo ha inventado?

## El ancla

Cada resultado lleva un ancla con esta forma:

```
archivo.lnd#id-del-bloque@hash
```

El `hash` es el del contenido del bloque en el momento de la búsqueda. Eso
convierte la cita en algo comprobable.

## Comprobar una cita

```bash
paquidermus resolve "docs/plan.lnd#h-avance@3f2a…"
```

Respuestas posibles:

| Estado | Qué significa | Qué hace el agente |
|---|---|---|
| `ok` | el bloque sigue teniendo ese hash | repetir el dato con seguridad |
| `stale` | el bloque existe pero cambió | volver a leerlo antes de citar |
| `missing` | ya no existe | no citarlo |
| `invalid` | el ancla está mal escrita | arreglarla |

Salida: `resolve` devuelve **5** si hay algún `stale`/`missing` y **1** si solo
hay `invalid`. Eso permite usarlo como puerta en un CI.

## Comprobar todas las citas de un repositorio

```bash
paquidermus resolve --all                    # todas las citas escritas en los .lnd indexados
paquidermus export citations --check         # igual, y no escribe nada
paquidermus export citations --as-of 2026-12-31 --out citas.json
```

`export citations` lee las citas `PATH#ID@HASH` escritas en cada `.lnd` y
escribe `nombre.citations.json` al lado (con `source_sha256`, generador,
posiciones…). Es **determinista**: sin `--as-of` no hay timestamps.

## Patrón recomendado para agentes

1. El agente llama a `query` o `context`.
2. Recibe anclas y copia el ancla tal cual en su respuesta.
3. Antes de una decisión (o al final), se llama a `resolve`.
4. Si sale `stale`, se relee y se cita el hash nuevo.

## Lo que esto no es

No es una firma: el hash dice **si cambió**, no quién lo cambió. La firma
institucional (Ed25519/HMAC) es otra cosa y está en
[12 · Integridad](12-integridad.md).

**Antes**: [03 · Búsqueda](03-busqueda.md). **Después**:
[05 · Cambios](05-cambios.md).
