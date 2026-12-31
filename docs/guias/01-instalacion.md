# 01 · Instalación y primer índice

**Problema**: quieres que un agente consulte tus notas sin leerlas todas, y
sin montar un servidor.

## Bajar el binario

Linux amd64, sin dependencias:

```bash
curl -L -o pq.zip https://github.com/vikingux/paquidermus-index/releases/download/v0.6.0-dev/paquidermus-v0.6.0-dev-linux-amd64.zip
unzip pq.zip && install -m 755 paquidermus/paquidermus ~/.local/bin/
```

Dos binarios en el zip:

| Binario | Qué trae | Cuándo |
|---|---|---|
| `paquidermus` | estático (CGO off), FTS5 **sin vectores** | siempre; no necesita nada |
| `paquidermus-vec` | CGO + sqlite-vec, **con vectores** | si vas a usar modo híbrido o `serve` |

## Primer índice

```bash
cd ~/mis-notas
paquidermus init .
```

Crea `~/mis-notas/.paquidermus/` con `config.lnd` (ajustes) e `index.db`
(derivado). El índice **se puede borrar**: `paquidermus scan --fresh` lo
reconstruye. Paquidermus **nunca** escribe tus `.lnd`.

## Primera consulta

```bash
paquidermus query "qué decidimos sobre el despliegue" --max 5
paquidermus context "qué decidimos sobre el despliegue" --budget 2000
```

`query` devuelve bloques con su ancla; `context` los empaqueta en un
presupuesto de tokens para pegarlos en un prompt.

## Trampa que cuesta un rato

`init .` **no usa `-C`**: hay que entrar antes en el directorio. Si lo lanzas
desde `~` con `-C otra-carpeta init .`, indexa **el home entero** (medio
gigabyte en `.paquidermus/` y unos segundos perdidos). Es la confusión más
común al empezar.

## Comprobar que va

```bash
paquidermus version         # versión, tipo de build y commit
paquidermus version --json
```

**Siguiente**: [02 · Conectar un agente por MCP](02-mcp.md).
