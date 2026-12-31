<p align="center">
  <img src="assets/paquidermus-logo-800.png" alt="Paquito, el elefante de Paquidermus, dentro de un hexágono, con el texto Paquidermus" width="340">
</p>

# Paquidermus

### Memoria de contexto exacto para tu IA

**Paquidermus no es la respuesta: es la fuente.** Le da a tu agente los datos exactos y le dice dónde encontrarlos (archivo, bloque y cita con hash). El agente redacta su propia respuesta, como siempre. Paquidermus no interviene en cómo trabajas con él.

> **EN:** Paquidermus is exact-context memory for your AI: a source of citable data, not an answer engine. Your agent keeps answering the way it always does; Paquidermus only tells it where the precise information lives, so it can answer with evidence instead of guessing. It is a local index of `.lnd` notes and documents (SQLite FTS5 + optional vectors) with verifiable citations (`resolve` checks block hashes), an `inbox`, Memory Defense, Ed25519 integrity, an MCP server (stdio and HTTP) and a Docker server (`memoria-server`). Open source: Apache-2.0, with `memoria-server` under AGPL-3.0 or a Commercial License. Prebuilt Linux binaries: [v0.6.0](https://github.com/vikingux/paquidermus-index/releases/tag/v0.6.0). Interactive guide: <https://vikingux.github.io/paquidermus-index/>.

[![Licencia Apache-2.0](https://img.shields.io/badge/licencia-Apache--2.0-2ed3c6)](LICENSE)
[![Binarios Linux](https://img.shields.io/badge/binarios-v0.6.0%20linux%20amd64-2ed3c6)](https://github.com/vikingux/paquidermus-index/releases/tag/v0.6.0)
[![Guía](https://img.shields.io/badge/gu%C3%ADa-interactiva-2ed3c6)](https://vikingux.github.io/paquidermus-index/)
[![MCP](https://img.shields.io/badge/MCP-stdio%20%2B%20HTTP-2ed3c6)](https://github.com/vikingux/paquidermus-index#4-conectar-un-agente-por-mcp)

### Probar en 60 segundos

```bash
curl -L -o pq.zip https://github.com/vikingux/paquidermus-index/releases/download/v0.6.0/paquidermus-v0.6.0-linux-amd64.zip
unzip pq.zip && install -m 755 paquidermus/paquidermus paquidermus/paquidermus-vec ~/.local/bin/
cd ~/mis-notas && paquidermus init && paquidermus context "¿qué decidimos sobre el despliegue?" --budget 2000
```

Sin cuenta, sin servidor, sin claves. El índice es un SQLite que se puede borrar: `paquidermus scan --fresh` lo reconstruye. Si quieres que tu agente lo use, añade [una línea a su config MCP](#4-conectar-un-agente-por-mcp).

### Por qué esto y no meter todo en el prompt

| | Leer todo el corpus | Buscar en Paquidermus |
|---|---|---|
| Contexto que paga el modelo | ~117 000 tokens (132 archivos) | **~640 tokens** (`query` + 2 `get`) |
| ¿El dato está a mano? | sí, pero diluido | sí, con cita verificable |
| ¿Se puede comprobar la cita? | no | **sí**: `archivo#bloque@hash`, `resolve` dice `ok`/`stale`/`missing` |
| ¿Sabe qué cambió desde ayer? | no | `changes --since CURSOR` |
| ¿Se puede usar sin red? | sí | sí (BM25 en FTS5; vectores opcionales) |

| Si vienes a… | Ve a |
|---|---|
| entender qué es en dos minutos | [Qué es](#qué-es) · [Cómo encaja con tu agente](#cómo-encaja-con-tu-agente) |
| instalarlo | [Inicio rápido](#inicio-rápido) |
| conectarlo a tu agente | [Conectar un agente por MCP](#4-conectar-un-agente-por-mcp) |
| ver si aguanta números | [Medido en LoCoMo](#medido-en-locomo-el-benchmark-público-de-memoria-de-agentes) |
| ver un caso real | [Ejemplo: leyes del Ecuador](#ejemplo-leyes-del-ecuador) |
| servirlo en tu infraestructura | [Docker](#3-docker) · [guía](https://vikingux.github.io/paquidermus-index/#docker) |
| una capacidad concreta, paso a paso | **[Guías por feature](docs/guias/README.md)** (16 guías cortas) |
| la licencia | [Licencias](#licencias) |

### Documentación por feature

El README es la portada. Cada capacidad tiene su propia guía corta y autónoma
(qué problema resuelve · el comando mínimo · lo que importa · dos errores
típicos · qué está medido), en **[`docs/guias/`](docs/guias/README.md)**:

| Empieza por | Si buscas |
|---|---|
| [01 Instalación](docs/guias/01-instalacion.md) · [02 MCP](docs/guias/02-mcp.md) | ponerlo en marcha |
| [03 Búsqueda](docs/guias/03-busqueda.md) · [04 Citas](docs/guias/04-citas.md) · [05 Cambios](docs/guias/05-cambios.md) · [06 Recall 4 carriles](docs/guias/06-recall-4-carriles.md) | recuperar con evidencia |
| [07 Servidor](docs/guias/07-servidor.md) · [08 Ingesta](docs/guias/08-ingesta.md) · [09 Embeddings](docs/guias/09-embeddings.md) · [10 Medido](docs/guias/10-medido.md) | producción y números |
| [11 Memory Defense](docs/guias/11-memory-defense.md) · [12 Integridad](docs/guias/12-integridad.md) · [13 Baul](docs/guias/13-baul.md) · [14 Deltas](docs/guias/14-deltas.md) | blindaje y gobernanza |
| [15 Lenguaje y esquema](docs/guias/15-lenguaje-esquema.md) · [16 Validador](docs/guias/16-validador.md) | si escribes código |

## Qué es

Paquidermus indexa tus notas y documentos escritos en LANDDY `.lnd` (texto plano con bloques) y deja que personas y agentes de IA encuentren y **citen un bloque concreto** en vez de releer carpetas enteras. El índice es un archivo SQLite derivado: se puede borrar y se reconstruye solo. Es un binario de Go, sin servicios externos.

Cuando un agente cita `archivo · @tipo id · h:HASH`, `resolve` comprueba que ese bloque sigue igual (`ok`), cambió (`stale`) o desapareció (`missing`). Así el agente puede apoyar su respuesta en contexto verificable.

### Cómo encaja con tu agente

- **Es una fuente de consulta.** El agente busca en Paquidermus (`context`, `recall`, `get`), lee los bloques exactos y escribe su respuesta a su manera, citando de dónde salió cada dato.
- **No cambia tu forma de trabajar.** Sigues hablando con tu agente igual que antes. Paquidermus no redacta respuestas, no decide por él y no se interpone en la conversación.
- **Si no hay datos, lo dice.** Cuando el índice no tiene nada relevante, devuelve cero resultados y el agente debe decirlo en vez de inventar.
- **Tus archivos no se tocan.** Paquidermus solo lee tus `.lnd` y genera su propio índice.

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
- **CLI `lnd` (subconjunto individual Apache-2.0):** `lnd validate --strict --format json`, `lnd fmt`, soporte de extensión `ext:`, `@baul` mono-destinatario (`age`/`rage` + `header_hmac_sha256:`), y `lnd export-html` con CSP hermética (las funciones B2B/Gov —proyección UCAN/Cerbos, `@baul` multi-destinatario/HSM, DLP `lacuna` y firmado Ed25519— viven en `paquidermus-core`).

## Inicio rápido

### 1. Binarios

Descarga `paquidermus-v0.6.0-linux-amd64.zip` de [Releases](https://github.com/vikingux/paquidermus-index/releases/tag/v0.6.0) (trae `paquidermus` y `paquidermus-vec`):

```bash
unzip paquidermus-v0.6.0-linux-amd64.zip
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
docker build -f deploy/memoria-server/Dockerfile -t memoria-server:v0.6.0 .
docker run -d --name memoria -p 127.0.0.1:8080:8080 -v memoria-data:/data memoria-server:v0.6.0
docker exec memoria /usr/local/bin/paquidermus serve ns new alpha
docker exec memoria /usr/local/bin/paquidermus serve token new agent-a --ns alpha --access write
```

La imagen completa (vectores y `pdftotext`) se construye con el `Dockerfile` de la raíz; hay un `docker-compose.example.yml`. Más detalles en la [guía](https://vikingux.github.io/paquidermus-index/#docker) y en [`docs/licenses.md`](docs/licenses.md).

### 4. Conectar un agente por MCP

```json
{ "mcpServers": { "paquidermus": { "command": "paquidermus", "args": ["-C", "/ruta/a/mi-proyecto", "mcp"] } } }
```

Por HTTP: `{ "url": "http://127.0.0.1:8080/mcp/alpha", "headers": { "Authorization": "Bearer ${PQ_TOKEN}" } }`. Las instrucciones para agentes están en [`README-AI.lnd`](README-AI.lnd) y la guía trae prompts listos para copiar, pensados para que el agente consulte Paquidermus como fuente y responda como siempre.

## Ejemplo: leyes del Ecuador

[`ejemplos/montecristi-lean/`](ejemplos/montecristi-lean/) indexa la Constitución y el Código del Trabajo de [Montecristi.lean](https://github.com/dsanchezp18/leyes-ecuador-lean) (proyecto independiente, licencia MIT): 41 archivos `.lnd`, 997 bloques y 153 relaciones. Muestra `recall` enlazando ambas normas, `resolve` marcando `stale` al editar un artículo, `integrity` y Memory Defense con datos sintéticos.

```bash
cd ejemplos/montecristi-lean && paquidermus scan
paquidermus recall "irrenunciabilidad de derechos del trabajador" --max-tokens 700
```

## Medido en LoCoMo (el benchmark público de memoria de agentes)

LoCoMo ([snap-research/locomo](https://github.com/snap-research/locomo), `locomo10.json`) trae 10
conversaciones largas y 1 982 preguntas con su `evidence` (sesión y turno exactos). Convertidas a
`.lnd` (un bloque por sesión, 272 bloques, 0 errores de validador) y medida la **recuperación**:

| Modo | Recall@5 | Recall@10 | Latencia |
|---|---|---|---|
| `--keyword` (FTS5/BM25, sin vectores) | **82,0 %** | 87,2 % | 37 ms |
| híbrido (BM25 + e5-small 384d) | 79,1 % | — | 91 ms |
| azar (5 de 272) | 1,8 % | — | — |
| BM25 ingenuo de las palabras de la pregunta | 79,9 % | — | — |

Lee **5 bloques de 272 (1,8 % del corpus)** por pregunta. El híbrido baja el recall aquí: el bloque
es una sesión entera y un vector de 384d la aplasta; el BM25 acierta más en las preguntas de un dato
concreto. Es un dato medido, no una promesa.

Por categoría (`--keyword`, Recall@5): hechos de un turno 45,4 % · tiempo y fechas 81,9 % ·
inferencia 48,9 % · multi-turno 92,9 % · adversarial 91,7 %. El Recall@5 subió de 81,8 % a 82,0 %
al normalizar en NFD las consultas y comparar el RRF con aritmética exacta: 0,2 puntos es ruido en
1 982 preguntas — la mejora de verdad fue corregir un fallo de precisión (una tilde descompuesta
partía la palabra y dejaba la búsqueda en OR sin avisar), no el número.

**La granularidad manda, y también se midió.** El mismo índice, con un bloque por turno en vez de
uno por sesión (5 882 bloques en vez de 272), acierta el turno exacto que cita el dataset en el
**50,0 %** de las preguntas (y la sesión en el 77,8 %). Con bloques de sesión, la sesión correcta
está en el top-5 el **82,0 %** de las veces; a `Recall@10` 87,2 % y `@20` 91,2 %. Traducción: un
bloque de 20 turnos es demasiado texto para no difuminarse, y uno de un turno es demasiado poco
para encontrarse — el tamaño de bloque es la palanca real.

**Lo que este número es y lo que no:** Paquidermus no responde, así que se mide *si el bloque que
hacía falta está en el top-k*, no precisión de respuesta con un LLM juez (que es lo que publican
Mem0 ~92,5 %, Zep ~94,7 % o agentmemory 89,5 %). No son comparables. El guion de medición
(Go, `bench/locomobench`: convertir, ventanas, turnos, medir, coste, lineabase) y los resultados están en
[`Paquidermus-Full/bench/`](https://github.com/vikingux/paquidermus-index/tree/main/bench) y en
`RESULTADOS-LOCOMO.lnd`.

## Licencias

| Parte | Licencia |
|---|---|
| Formato `.lnd` y esquemas, CLI, MCP, motor (`internal/`), ejemplos | **Apache-2.0** ([`LICENSE`](LICENSE)) |
| `memoria-server` (`deploy/memoria-server/`) y despliegues del servidor como servicio | **AGPL-3.0** ([`LICENSE-AGPL-3.0`](LICENSE-AGPL-3.0)) **o** Licencia Comercial ([`COMMERCIAL-LICENSE.md`](COMMERCIAL-LICENSE.md)) |

¿Quieres usar el servidor en un producto cerrado, como servicio alojado, o con licencias de producción, multi-tenant y SLA? Abre una Discussion o un Issue, o escribe a [@vikingux](https://github.com/vikingux).

Copyright 2026 Kleber Carbo. El ejemplo Montecristi conserva la licencia MIT de su autor (`ejemplos/montecristi-lean/LICENSE-Montecristi.lean.txt`).

## Seguridad y contribuciones

- **Un fallo de seguridad no va en un issue público.** Usa la pestaña **Security** → **Report a
  vulnerability** (el reporte privado está activado) o escribe a `security@vikingux.dev`. El aviso
  se publica cuando ya hay arreglo. Detalles y alcance en [`SECURITY.md`](SECURITY.md).
- `main` está protegida: pull request + 1 aprobación + CI en verde (`validate`, `format`), historial
  lineal, sin force-push, sin borrar ramas. El CI corre con `contents: read`.
- Escaneo de secretos y protección de push activos; Dependabot propone actualizaciones por PR con
  CI. Antes de abrir un PR, lee [`CONTRIBUTING.md`](CONTRIBUTING.md).
