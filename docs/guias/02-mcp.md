# 02 · Conectar un agente por MCP

**Problema**: tu agente (Claude, Codex, Cursor…) no sabe que tus notas
existen, o las relee enteras en cada turno.

## El mínimo

MCP por stdio (sin puerto, sin servidor):

```json
{
  "mcpServers": {
    "paquidermus": {
      "command": "paquidermus",
      "args": ["-C", "/home/tu/mis-notas", "mcp"]
    }
  }
}
```

Eso es todo: el agente recibe las herramientas y las llama cuando le hace
falta.

## Qué herramientas ve el agente

| Herramienta | Para qué |
|---|---|
| `query` | buscar bloques por texto con filtros |
| `context` | el mejor conjunto de bloques para una pregunta, dentro de un presupuesto de tokens |
| `get` | traer un bloque exacto por id o por ancla |
| `resolve` | comprobar citas: `ok` · `stale` · `missing` |
| `context --lane 0` | estado del proyecto sin modelo: tareas pendientes, decisiones, conflictos |
| `outline` | el árbol de un documento antes de leerlo |
| `patch` | proponer cambios (si el agente tiene permiso) |

Los dos patrones que mejor funcionan:

1. **Pregunta abierta** → `context "…" --budget 2000`.
2. **Verificar una cita** → `resolve archivo.lnd#id@hash` antes de repetirla.

## MCP por HTTP (varios agentes, un servidor)

```bash
paquidermus serve --root /srv/pq --listen 0.0.0.0:8080
# luego: POST /mcp/<namespace>  (y /mcp a secas para el primero)
```

Los tokens se crean con su alcance:

```bash
paquidermus serve token new agente-a --ns coder --access read
```

`serve` exige token: **sin tokens, toda petición se rechaza**. Eso es
deliberado. Ver [07 · Servidor](07-servidor.md).

## Errores típicos

- **`-C` en la config de MCP**: ponla en `args`, no en el `command`.
- **El agente no busca**: hay que invitarle en el prompt («usa paquidermus
  para buscar y cita el ancla»), o exponer `context` como su única fuente.
- **Un agente que cita sin verificar**: enséñale a llamar a `resolve` antes de
  repetir un dato.

**Antes**: [01 · Instalación](01-instalacion.md). **Después**:
[03 · Búsqueda](03-busqueda.md).
