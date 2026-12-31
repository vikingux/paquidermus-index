# 03 · Búsqueda: query, context y recall

**Problema**: tienes tres formas de preguntar y no sabes cuál toca.

| Comando | Qué devuelve | Cuándo |
|---|---|---|
| `query` | lista de bloques ordenados, con ancla | mirar, filtrar, depurar |
| `context` | los mejores bloques **empaquetados en un presupuesto de tokens** | pegar en un prompt |
| `recall` | varias preguntas a la vez, con 4 carriles | cuando una sola consulta no basta |

## `query`

```bash
paquidermus query "plazo de entrega" --max 10
paquidermus query "plazo" --type tarea --status pendiente --family texto
paquidermus query "envio" --file "docs/**" --facet estado=abierto
paquidermus query "envio" --keyword        # fuerza BM25 puro, sin vectores
paquidermus query "envio" --format json
```

Filtros disponibles: `--type` (varios por coma), `--status`, `--file`
(ruta o glob), `--id` (glob), `--family`, `--facet clave=valor`, `--max`,
`--include-hidden`.

Por defecto, si hay vectores del modelo configurado, busca **híbrido**
(BM25 + vectores con RRF). `--keyword` lo fuerza a BM25 y es más rápido y
determinista.

Los bloque ocultos (`oculto: si`) no salen salvo con `--include-hidden`; un id
oculto **parece inexistente** a propósito.

## `context`

```bash
paquidermus context "¿qué bloquea el release?" --budget 2000
paquidermus context "¿qué bloquea el release?" --format lnd
```

Metel los mejores bloques **y sus relaciones a un salto**, troceados para
caber en `--budget` tokens. Con `--summaries` usa el resumen extractivo de 1-2
líneas de cada bloque en vez del texto entero: cabe mucho más.

## `context --lane 0` (el que más se infravalora)

Sin pregunta, sin modelo, sin vectores:

```bash
paquidermus context --lane 0 --scope mi-proyecto
```

Devuelve el **estado del proyecto**: tareas por estado, hechas sin evidencia,
decisiones vigentes, conflictos primero, la siguiente acción de la hoja de
ruta y métricas. Determinista por `--as-of YYYY-MM-DD`: la misma fecha da el
mismo resultado, siempre. Es el informe que se lee al abrir una sesión.

## `recall` (detalle en la guía 06)

```bash
paquidermus recall "¿qué plazos hay?" --max-tokens 2000 --max 20
paquidermus recall "¿qué plazos hay?" --lanes bm25,vector,graph,temporal
```

## Errores típicos

- **Buscar con una tilde descompuesta (NFD)**: ya está corregido (se normaliza
  antes de partir en términos), pero si copias texto de un PDF antiguo con
  marcas combinantes, el resultado es el mismo que en NFC. Test `TestFtsQueryNFD`.
- **Pedir `--max 50` para luego pegarlo en el prompt**: no cabe. Usa `context`
  con `--budget`.
- **Confundir `--type tarea` con el tipo canónico**: `--type` acepta el nombre
  en español o el canónico en inglés.

**Antes**: [02 · MCP](02-mcp.md). **Después**: [04 · Citas](04-citas.md).
