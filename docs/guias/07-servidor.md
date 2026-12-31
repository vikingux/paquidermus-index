# 07 · Servidor HTTP y multi-namespace

**Problema**: varios agentes, varias carpetas, un solo proceso que hay que
poder apagar sin perder nada.

## Arrancar

```bash
paquidermus serve --root /srv/pq --listen 0.0.0.0:8080
```

Cada carpeta dentro de `--root` es un **namespace** (un workspace: `inbox/`,
`digest/` y los `.lnd` que haya). En el log:

```
paquidermus v0.6.0-dev (vec build) serving /srv/pq on 0.0.0.0:8080 · namespaces: coder · tokens: 1
```

## Tokens (obligatorios)

```bash
paquidermus serve token new agente-a --ns coder --access read
paquidermus serve token new ingest --ns coder --access write
paquidermus serve token new admin --ns coder --access admin
```

`read` < `write` (lectura + subida) < `admin`. En `server.lnd` solo queda el
**sha256** del token, nunca el token. Sin tokens no se atiende nada: eso es a
propósito.

## Rutas

| Ruta | Qué hace |
|---|---|
| `GET /healthz` | `{status, vectors, version}` — la que usa Docker |
| `GET /namespaces` | namespaces visibles con el token |
| `GET /status` | estado del índice y tareas |
| `GET /usage/{ns}` | peticiones de embeddings, tokens y coste por día |
| `GET /files/{ns}/{path...}` | leer un `.lnd` del workspace |
| `PUT /ingest/{ns}/{path...}` | subir un fichero (pasa la puerta P0) |
| `POST /ingest/{ns}` | subida multipart |
| `/mcp` y `/mcp/{ns}` | MCP por HTTP |

```bash
curl -s http://127.0.0.1:8080/healthz
# {"status":"ok","vectors":true,"version":"v0.6.0-dev"}
```

## Docker

El binario `paquidermus-vec` se puede meter en una imagen `scratch` (con el
loader y las libc que necesita CGO) y montar el root como volumen:

```yaml
  paquidermus:
    build: {context: ., dockerfile: Dockerfile.pq}
    command: ["serve", "--root", "/pq-root", "--listen", "0.0.0.0:8080"]
    volumes: ["../.pq-root:/pq-root"]
    ports: ["127.0.0.1:8080:8080"]
    security_opt: ["no-new-privileges:true"]
```

**Cuidado con la URL de embeddings**: dentro del contenedor,
`127.0.0.1:8099` es **su propio** loopback, no el del anfitrión. Si el TEI
está en otra red de Docker, hay que apuntarlo por nombre
(`embeddings_url: http://tei-pq:80/v1`). Y cambiar la URL **cambia la
identidad del vector**: pq lo detecta y pide `paquidermus embed --regenerate`
(la identidad es `modelo@url`).

## Lo que no hace

- **No es un servicio de internet**: escucha donde le digas; ponle delante un
  proxy con TLS si va a salir de la máquina.
- **No borra ni edita tus `.lnd`** por sí solo: la ingesta escribe en `inbox/`
  y el digest en `digest/`.

**Antes**: [06 · Recall](06-recall-4-carriles.md). **Después**:
[08 · Ingesta](08-ingesta.md).
