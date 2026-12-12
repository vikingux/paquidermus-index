# Paquidermus

> **EN:** Paquidermus is the exact-context companion an AI needs to answer with evidence instead of guessing. It is a local index of `.lnd` notes and documents (SQLite FTS5 + optional vectors) with verifiable citations (`resolve` checks block hashes), an `inbox`, Memory Defense, Ed25519 integrity, an MCP server (stdio and HTTP) and a Docker server (`memoria-server`). Open source: Apache-2.0, with `memoria-server` under AGPL-3.0 or a Commercial License. Prebuilt Linux binaries: [v0.5.1](https://github.com/vikingux/paquidermus-index/releases/tag/v0.5.1). Interactive guide: <https://vikingux.github.io/paquidermus-index/>.

**Paquidermus es el complemento de contexto exacto que la IA necesita para responder con pruebas y sin inventar.**

- **Guía interactiva:** <https://vikingux.github.io/paquidermus-index/>
- **Binarios v0.5.1 (Linux amd64):** <https://github.com/vikingux/paquidermus-index/releases/tag/v0.5.1>

## Qué es

Paquidermus indexa tus notas y documentos escritos en LANDDY `.lnd` (texto plano con bloques) y deja que personas y agentes de IA encuentren y **citen un bloque concreto** en vez de releer carpetas enteras. El índice es un archivo SQLite derivado: se puede borrar y se reconstruye solo. Es un binario de Go, sin servicios externos.

Cuando un agente cita `archivo · @tipo id · h:HASH`, `resolve` comprueba que ese bloque sigue igual (`ok`), cambió (`stale`) o desapareció (`missing`). La respuesta se apoya en contexto verificable.

## Funciones

- **Formato `.lnd`** con esquema y validación (`esquema/`); un tipo desconocido nunca rompe el índice.
- **Búsqueda FTS5** (BM25) y, con el binario `paquidermus-vec`, **vectores** (sqlite-vec) con embeddings locales o remotos.
- **`recall` con RRF de cuatro vías:** BM25, vectores, grafo de relaciones y temporal, fusionados en un contexto con presupuesto de tokens.
- **`resolve` con hashes:** citas vivas `ok | stale | missing`.
- **`inbox`:** carpeta de entrada que convierte PDF, HTML, `.eml`/`.mbox` y (opcional) `.zip` en `.lnd` indexables, con registro de fallos.
- **Memory Defense:** redacta o bloquea secretos y datos personales (claves, tokens, tarjetas, correo, cédula y RUC de Ecuador, etc.) antes de indexar.
- **Integridad Ed25519 (`integrity`):** firma el hash de cada archivo y bloque; `verify` detecta cualquier cambio.
- **MCP por stdio y por HTTP**, con tokens de lectura, escritura y admin por espacio de nombres.
- **`memoria-server`:** servidor multi-espacio en Docker (imagen distroless de unos 19 MB, sin root).

## Inicio rápido

### 1. Binarios

Descarga `paquidermus-v0.5.1-linux-amd64.zip` de [Releases](https://github.com/vikingux/paquidermus-index/releases/tag/v0.5.1) (trae `paquidermus` y `paquidermus-vec`):

```bash
unzip paquidermus-v0.5.1-linux-amd64.zip
install -m 755 paquidermus/paquidermus paquidermus/paquidermus-vec ~/.local/bin/
paquidermus --version
cd mi-proyecto && paquidermus scan && paquidermus query "contrato" --max 5
```

### 2. Desde el código

Requiere Go (versión en `go.mod`).

```bash
go build -o paquidermus ./cmd/paquidermus   # estático, sin vectores
tools/build.sh                              # ambos binarios en dist/ (el de vectores necesita gcc)
```

### 3. Docker

```bash
# servidor ligero (memoria-server), compilación de desarrollo
docker build -f deploy/memoria-server/Dockerfile -t memoria-server:v0.5.1 .
docker run -d --name memoria -p 127.0.0.1:8080:8080 -v memoria-data:/data memoria-server:v0.5.1
docker exec memoria /usr/local/bin/paquidermus serve ns new alpha
docker exec memoria /usr/local/bin/paquidermus serve token new agent-a --ns alpha --access write
```

La imagen completa (vectores y `pdftotext`) se construye con el `Dockerfile` de la raíz; hay un `docker-compose.example.yml`. Más detalles en la [guía](https://vikingux.github.io/paquidermus-index/#docker) y en [`docs/licenses.md`](docs/licenses.md).

### 4. Conectar un agente por MCP

```json
{ "mcpServers": { "paquidermus": { "command": "paquidermus", "args": ["-C", "/ruta/a/mi-proyecto", "mcp"] } } }
```

Por HTTP: `{ "url": "http://127.0.0.1:8080/mcp/alpha", "headers": { "Authorization": "Bearer ${PQ_TOKEN}" } }`. Las instrucciones para agentes están en [`README-AI.lnd`](README-AI.lnd) y la guía trae prompts listos para copiar.

## Ejemplo: leyes del Ecuador

[`ejemplos/montecristi-lean/`](ejemplos/montecristi-lean/) indexa la Constitución y el Código del Trabajo de [Montecristi.lean](https://github.com/dsanchezp18/leyes-ecuador-lean) (proyecto independiente, licencia MIT): 41 archivos `.lnd`, 997 bloques y 153 relaciones. Muestra `recall` enlazando ambas normas, `resolve` marcando `stale` al editar un artículo, `integrity` y Memory Defense con datos sintéticos.

```bash
cd ejemplos/montecristi-lean && paquidermus scan
paquidermus recall "irrenunciabilidad de derechos del trabajador" --max-tokens 700
```

## Licencias

| Parte | Licencia |
|---|---|
| Formato `.lnd` y esquemas, CLI, MCP, motor (`internal/`), ejemplos | **Apache-2.0** ([`LICENSE`](LICENSE)) |
| `memoria-server` (`deploy/memoria-server/`) y despliegues del servidor como servicio | **AGPL-3.0** ([`LICENSE-AGPL-3.0`](LICENSE-AGPL-3.0)) **o** Licencia Comercial ([`COMMERCIAL-LICENSE.md`](COMMERCIAL-LICENSE.md)) |

¿Quieres usar el servidor en un producto cerrado, como servicio alojado, o con licencias de producción, multi-tenant y SLA? Abre una Discussion o un Issue, o escribe a [@vikingux](https://github.com/vikingux).

Copyright 2026 Kleber Carbo. El ejemplo Montecristi conserva la licencia MIT de su autor (`ejemplos/montecristi-lean/LICENSE-Montecristi.lean.txt`).
