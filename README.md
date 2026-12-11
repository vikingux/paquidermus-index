# Paquidermus

Portable index and memory for AI projects written in LANDDY `.lnd` files. One binary, one derived SQLite file (`.paquidermus/index.db`), no services. Agents (and people) search and cite blocks instead of reading whole files, follow what changed since their last visit, and talk to it over MCP.

Version **v0.4.0**. Linux amd64 binaries only; the source code is private. See `LICENSE`.

## Installation

1. Download `paquidermus-v0.4.0-linux-amd64.zip` from [Releases](https://github.com/vikingux/paquidermus-index/releases) and unzip it:

   ```sh
   python3 -m zipfile -e paquidermus-v0.4.0-linux-amd64.zip .   # or: unzip paquidermus-v0.4.0-linux-amd64.zip
   ```

2. Put **both** binaries in the same directory on your `PATH`:

   ```sh
   install -m 755 paquidermus/paquidermus paquidermus/paquidermus-vec ~/.local/bin/
   paquidermus --version
   ```

| Binary | What it does |
|---|---|
| `paquidermus` | The one you call. Static (no CGO), keyword search (SQLite FTS5). |
| `paquidermus-vec` | Same commands plus embeddings and hybrid search (sqlite-vec). You never need to call it. |

**One entry point.** Always run `paquidermus`. When a command needs vectors (`embed`; `query`, `context`, `scan` and `mcp` when `embeddings: yes` is set or `--hybrid` is used), it runs `paquidermus-vec` from its own directory or from `PATH`, with the same arguments, input, output and exit code. If `paquidermus-vec` is missing, `embed` fails with a hint to install it, and `query`/`context` fall back to keyword search with a one-line warning.

## Quickstart

```sh
cd my-project
paquidermus init                              # creates .paquidermus/ and indexes every .lnd file
paquidermus scan                              # incremental refresh (query/context also do it)
paquidermus query "release blockers" --type tarea --status pendiente
paquidermus context "what blocks the release?" --budget 2000
paquidermus changes --since 0                 # events + next cursor; use it next time
paquidermus resolve 'plan.lnd#t-1@1f0c2b7a9e4d' # check a citation is still current
paquidermus mcp                               # MCP server over stdio for your AI client
paquidermus version
```

## Commands

```bash
paquidermus init                      # create .paquidermus/ and the index
paquidermus scan [--fresh]            # incremental: skips files with same size and mtime
paquidermus watch [--generate]        # fsnotify with debounce; --generate rewrites INDEX/AGENTS
paquidermus query "text" --type tarea --status pendiente --file 'plans/*' --json
paquidermus get ID | doc#ID | ANCHOR [--format lnd]
paquidermus rel ID                    # outgoing and incoming
paquidermus context "QUESTION" [--budget 2000]
paquidermus changes --since N
paquidermus resolve ANCHOR...
paquidermus index                     # writes INDEX.lnd
paquidermus agents [--llms] [--skills]  # AGENTS.md, llms.txt, SKILL.md
paquidermus schema show|export|update <path|https>|remove
paquidermus verify                    # incremental hash == rebuild
paquidermus stats [--json]
paquidermus embed [--regenerate]      # embeddings (runs paquidermus-vec), batch by batch, new/changed blocks first
paquidermus usage [--since D] [--until D] [--json]  # embeddings requests/tokens per day and provider
paquidermus token new [--read]        # MCP token (printed once, only sha256 stored)
paquidermus mcp                       # MCP over stdio
paquidermus serve [--root DIR] [--listen :8080]   # multi-namespace HTTP server (see «Server and Docker»)
paquidermus serve token new NAME --ns a,b --access read|write|admin
paquidermus serve ns new NAME
paquidermus healthcheck [--url URL]   # exit 0 if /healthz answers
paquidermus version | --version       # version, build kind (static/vec), commit
```

`-C DIR` changes the working directory. `query`, `get` and `stats` run an incremental scan first.

**Search mode.** `query` and MCP `search` are hybrid (BM25 + vector KNN fused with RRF, k = 60) when vectors exist for the configured model and the embedding endpoint answers (3 s timeout). Otherwise they fall back to keyword silently. The mode used is printed (`mode keyword|keyword-any|hybrid|hybrid-partial|filters`; `hybrid-partial` while only some blocks have vectors, the rest are still found by keyword; `vectors embedded/total` is printed and returned as `vectors`) and returned as `mode` in JSON/MCP. `--keyword` forces BM25; `--hybrid` forces hybrid and fails if it can't.

**Spanish aliases.** Old names (`indice`, `cambios`, `verificar`, `--tipo`, `--estado`, `--hibrido`, `--regenerar`…, config keys `ignorar`, `embeddings_modelo`, MCP tools `buscar`, `leer_bloque`…) still work for one release with a deprecation warning. `.lnd` block types and keys from the SPEC (`@tarea`, `estado`…) are unchanged.

## Configuration

Settings live in `.paquidermus/config.lnd`. **Every key goes inside the `@config` block, before its closing `@@`.** Keys outside it are ignored with a warning.

## Context and changes (start here)

```
paquidermus context "what blocks the release?" --budget 2000 [--keyword] [--format text|json|lnd]
paquidermus changes --since CURSOR [--max 200] [--json]
```

- `context` runs the search (hybrid by default, keyword fallback), then packs the hits and, with lower priority, their 1-hop related blocks into the budget (tokens ≈ characters/4). No duplicates. Each block has `ref` (file#id), `type`, `status`, `score`, `via` (for neighbors) and `content`; the last block is cut with `… [truncated]` if needed. It also returns `omitted`, `mode` and `warnings`.
- Lane 0: `context` with no question (or `--lane 0 [WORDS]`) answers project state with no model and no vectors: tasks by status, done tasks without `entrega`/`evidencia`, current decisions with the chosen option's score, conflicts first (same normalized question, different choice, same `dominio`), the next cta (roadmap scope first), metrics and keyword matches. Scope defaults to documents that declare `ámbito:` in the header comment or `ambito:` in the intro; `--all` or `--scope A,B` change it. Output is byte-identical for the same index and `--as-of`. Block types are matched by their English canonical name, so `@tarea` and `@task` count the same.
- `changes` returns events after a cursor and the next `cursor`. The sequence is stored in the index, only grows and survives restarts. `--since` also takes an RFC3339 time. Deleted blocks and files come with `tombstone: true`.
- Agents: call `context` first, then `changes --since CURSOR` to stay current. MCP tools `context` (read level) and `changes` (`since` → `cursor`) do the same.

## Anchors (stable citations)

Every result of `query`, `get`, `context`, `rel` and `changes` carries an `anchor`:

```
PATH#ID@HASH        e.g. bitacora.lnd#d-auth-configurable@1f0c2b7a9e4d
```

- `PATH`: workspace-relative path with `/`. `ID`: block id; a block without id uses `~N` (0-based position in the file). `HASH`: first 12 hex chars of the sha256 of the block text.
- Escaping in PATH and ID: `%`, `#`, `@`, whitespace, control characters and a leading `~` in an ID become `%XX` (UTF-8 bytes). Other characters, including accents and non-Latin scripts, stay as they are: `carpeta%20ñ/plan%20año.lnd#t-1@…`.
- `paquidermus get ANCHOR` verifies it: same hash → the block (`verified: true`); block changed → the current block with `verified: false`, `current_anchor` and warning `anchor-stale`; gone → not found, with the deletion event if the change log has it.
- `paquidermus resolve ANCHOR...` (MCP `resolve`, read level) batch-checks citations: `ok | stale | missing | invalid` plus `current_anchor`. Exit code 5 if any anchor is `stale` or `missing`, 1 if the only failures are `invalid` (malformed), 0 if all are ok (lnd-1.3 §13, §15). The anchor hash is `lnd.HashAncla` (the definition fixed by the lnd-1.3 L3 fixtures, same as lnd_check v13 and the Node kit), stored in `bloque.ancla`. An index built before that column resolves every anchor `stale` (`anchor-reindex-needed`) until `paquidermus scan --fresh`; an anchor that still carries the old hash resolves `stale` (`anchor-old-hash-method`) with the `current_anchor` to cite instead. Nothing is rewritten on read.
- Agents: cite blocks by anchor and run `resolve` before relying on a citation.
- Tombstones in `changes` have no anchor (the block is gone).

## MCP

Tools: read `search`, `get`, `rel`, `changes`, `stats`; admin `scan` (fresh), `embed` (regenerate), `schema_update` (source), `index` (INDEX.lnd + AGENTS.md + llms.txt), `verify`.

Auth is configurable per level in `.paquidermus/config.lnd` (`@config`):

```
mcp_auth_read: none        # none | token (default none); covers the automatic refresh scan
mcp_auth_write: token      # none | token (default token)
mcp_token: sha256:<hex>        # write token (also authorizes reads)
mcp_token_read: sha256:<hex>   # optional read-only token
```

- `token` level without a configured token: that level is disabled with a clear error (`run «paquidermus token new»` / `--read`).
- `mcp_auth_write: none` is allowed, but `paquidermus mcp` prints a warning on stderr at startup.
- With `mcp_auth_read: token`, the read token or the write token works; the automatic refresh scan only runs after read auth passes.
- `paquidermus token new` creates the write token; `paquidermus token new --read` the read token. Each is printed once; only its sha256 is stored. `secret://env/VAR` reads the plain token from an env var instead. A plain value in config is refused. Unknown level values fall back to `token`.
- stdio: pass the token as tool param `token` or env `PAQUIDERMUS_TOKEN`. Comparison is constant-time on the sha256. Over HTTP (`paquidermus serve`) the token goes in `Authorization: Bearer <token>` and is scoped per namespace (next section).

## Server and Docker

`paquidermus serve` turns a folder into a multi-agent server. Each **namespace** is a separate folder under the root, with its own index, and tokens only see the namespaces they list (the filesystem separation from [agentvfs](https://agentvfs.org): one root per namespace, a policy check on every read and write, a `VFS.md` guide).

```
ROOT/
  server.lnd                 listen, limits, tokens (sha256 or secret://env/VAR), created on first start (0600)
  config.template.lnd        optional: copied as .paquidermus/config.lnd into each new namespace
  NS/inbox/                  originals (agents: /ingest; people: copyparty or any file copy)
  NS/digest/                 derived .lnd files, one per original (never edit; rebuilt on change)
  NS/VFS.md                  layout and rules for agents
  NS/.paquidermus/           index.db, config.lnd, tmp/
  NS/*.lnd                   your own .lnd files, indexed as usual
```

**Flow.** upload → `inbox/` → digest (metadata + text chunks → `digest/<path>.lnd`) → incremental scan → embeddings in the background on the shared queue (vec build with `embeddings: yes`; see «Background embeddings») → query over MCP. A recursive watcher (fsnotify + debounce + a poll every `poll`) picks up files that arrive any other way. Originals are never modified; deleting an original removes its digest.

**Digest rules** live in `esquema/digest-tipos.lnd` (data, not code; a namespace can override with `.paquidermus/digest-tipos.lnd`): text and markup are chunked by paragraphs, code by lines, PDF through `pdftotext` (poppler-utils), CSV/JSON/YAML as text, binaries as metadata only (name, mime, size, sha256). Dot files, `*.PARTIAL`, `*.part`, `*.tmp` are skipped. Unknown extensions are sniffed. Each digest is one `@fuente` block plus `@nota` chunks that point to it with `fuente: @(id)`.

```bash
export PAQUIDERMUS_ROOT=/srv/pq
paquidermus serve ns new alpha
paquidermus serve token new agent-a --ns alpha --access write    # printed once
paquidermus serve token new ops --ns '*' --access admin
paquidermus serve --listen 127.0.0.1:8080
```

| Access | Can |
|---|---|
| `read` | MCP read tools (`search`, `get`, `resolve`, `rel`, `context`, `changes`, `stats`), `GET /files` |
| `write` | read + ingest |
| `admin` | write + MCP `scan`, `embed`, `index`, `verify` |

`schema_update` is not exposed over HTTP. Tokens can also be `hash: secret://env/PQ_TOKEN_X` (plain token in the env var).

**Endpoints** (all but `/healthz` need `Authorization: Bearer <token>`):

```
GET  /healthz                         liveness
GET  /namespaces                      namespaces this token can see
POST /mcp/NS                          MCP streamable HTTP (JSON responses, batches; GET → 405)
POST /mcp                             same, when the token has exactly one namespace
PUT  /ingest/NS/PATH                  raw body → inbox/PATH
POST /ingest/NS?dir=D&overwrite=1     multipart, one or more files → inbox/D/
GET  /files/NS/PATH                   download an original or list a folder (JSON)
GET  /status                          per readable namespace: blocks, vector coverage, embedding queue
GET  /usage/NS?since=D&until=D        embeddings usage per day and provider (admin; for billing)
```

```bash
curl -T report.pdf -H "Authorization: Bearer $PQ" http://127.0.0.1:8080/ingest/alpha/q3/report.pdf
curl -F f=@notes.md -H "Authorization: Bearer $PQ" "http://127.0.0.1:8080/ingest/alpha?dir=notes"
```

Ingest answers `201` with the stored path, the digest and the scan result. Same name and same content → `unchanged`; same name, other content → saved as `name-2.ext` unless `overwrite=1`. Uploads over `max_upload_mb` get `413`. Paths with `..`, dot parts or backslashes are refused. Requests with an `Origin` header must match `allowed_origin` in `server.lnd`.

MCP client config (any client with streamable HTTP):

```json
{ "mcpServers": { "paquidermus": { "url": "https://index.example.com/mcp/alpha",
  "headers": { "Authorization": "Bearer ${PQ_TOKEN}" } } } }
```

**Docker.** The server Docker image is delivered privately to licensed customers (port 8080, `VOLUME /data`, healthcheck `paquidermus healthcheck`). The same commands work with the binary directly:

```bash
paquidermus serve --root ./data --listen 127.0.0.1:8080 &
paquidermus serve ns new alpha
paquidermus serve token new agent-a --ns alpha --access write
```

Embeddings for every new namespace: put the `@config` block (for example Profile 3 above, with `embeddings_basic_auth: secret://env/SIE_BASIC_AUTH`) in `/data/config.template.lnd` and pass the env var to the container.

## Inconsistencies

Read commands and MCP read tools run an automatic incremental refresh. If it finds parse errors, duplicate ids in a file, unreadable files or index rows that don't match the file record, it still answers and adds `warnings: [{file, id, code, message}]`: on stderr and in `--json` for the CLI, and as the `warnings` field in MCP results. New warnings are appended to `.paquidermus/log.lnd` (valid lnd-1.1, `@evento` blocks). Identical warnings are written once, and the log keeps the newest 500. Nothing is auto-fixed and nothing is blocked.

## Embeddings

Set one profile inside `@config`, then run `paquidermus embed --regenerate` once. After that `scan` embeds new blocks and `query`/`context` search in hybrid mode. Secrets are only accepted as `secret://env/VAR` references; plain values are refused and never printed.

### Profile 1: local Ollama (default)

```sh
ollama serve &
ollama pull nomic-embed-text
```

```
@config paquidermus
extension: .lnd
ignore: .git
embeddings: yes
embeddings_url: http://localhost:11434
embeddings_model: nomic-embed-text
@@
```

### Profile 2: remote OpenAI-compatible server with a Bearer key

```
embeddings: yes
embeddings_url: https://YOUR-HOST/v1
embeddings_model: YOUR-MODEL
embeddings_api_key: secret://env/EMBEDDINGS_API_KEY
```

```sh
export EMBEDDINGS_API_KEY='...'   # your key; never write it in config.lnd
```

A URL ending in `/v1` uses the OpenAI-compatible `/embeddings` API. Use `embeddings_api_key_header: x-api-key` if the server expects that header.

### Profile 3: server behind HTTP Basic auth (example: SIE on CPU)

```
@config paquidermus
extension: .lnd
ignore: .git
ignore: node_modules
ignore: INDEX.lnd
embeddings: yes
embeddings_url: https://sie.run.cleverserver.net/v1
embeddings_model: BAAI/bge-m3
embeddings_basic_auth: secret://env/SIE_BASIC_AUTH
embeddings_timeout: 300s
embeddings_batch: 4
@@
```

```sh
export SIE_BASIC_AUTH='user:password'   # your own credentials
paquidermus embed --regenerate
```

A CPU-only server is slow (about 0.1 blocks/s with `BAAI/bge-m3`, batch 4): fine for small projects; use local Ollama for large ones.

### Embedding options

- `embeddings_api_key` is sent as `Authorization: Bearer`, or as `x-api-key` with `embeddings_api_key_header: x-api-key`.
- `embeddings_basic_auth` (env value `user:password`) is sent as `Authorization: Basic`. Using it together with a Bearer key needs `embeddings_api_key_header: x-api-key`. Credentials inside `embeddings_url` are refused.
- `embeddings_timeout` (default `120s`), `embeddings_batch` (default 32 for Ollama, 8 for `/v1`) and `embeddings_max_chars` (default 2000) tune slow servers. `embed` prints progress on stderr and retries HTTP 503 for up to 3 minutes.
- Errors name the real cause: unreachable host, timeout, rejected credentials (401/403), or 5xx (try a smaller batch or a larger timeout).

### Background embeddings (server queue)

`paquidermus serve` never embeds inside a request. Ingest, scan and MCP `embed` only queue work and answer at once; one queue with `embed_workers` workers (in `server.lnd`, default 2) serves every namespace.

- **Queries never wait.** The namespace lock is held only to plan and to store one batch (one short transaction); the HTTP call to the endpoint runs without it. Search moves from `keyword` to `hybrid-partial` to `hybrid` as vectors arrive.
- **Priority.** New or changed blocks go before backfill (the first embed of a namespace or `regenerate`).
- **Fairness.** Round-robin between namespaces inside each priority class, at most one batch in flight per namespace, so a large backfill can't starve a small namespace.
- **Rate limits per endpoint.** `embeddings_concurrency` (max requests in flight, default 2 for Ollama, 1 for `/v1`) and `embeddings_rate` (requests per second, default no limit) apply process-wide to each endpoint URL, shared by all namespaces that use it; when namespaces disagree the strictest value wins. Query embeddings (one short text) skip the limiter.
- **Retries.** A failed batch goes back to the front of its class and the namespace backs off (5 s doubling up to 5 min); other namespaces keep going.
- **Resume.** Nothing extra is stored: the queue is derived from the index (blocks without a current vector, plus the backfill marks), so after a restart it continues where it stopped. Storing a batch is idempotent; a batch planned before a `regenerate` is dropped and re-planned.
- **Status.** `GET /status` and MCP `stats` (`embeddings`) show coverage, pending new/changed and backfill, in flight, stored by provider, last error, retry time and the fallback state.

The CLI `embed` uses the same plan: batch by batch, new or changed blocks first, safe while `serve`, `mcp` or `query` read the index.

### Emergency fallback endpoint

A namespace can name a second endpoint that serves the **same model** (same weights and dimension, possibly under another name). Its vectors join the same vector set, so it is only used after a probe: it embeds a stored block and compares with the stored vector (cosine ≥ `embeddings_fallback_min_similarity`, default 0.98, and same dimension). An incompatible fallback is never used and the status says why.

```
embeddings_fallback: auto                     # off (default) | auto | always
embeddings_fallback_url: https://BACKUP-HOST/v1
embeddings_fallback_model: BAAI/bge-m3        # provider's name for the same model (default: embeddings_model)
embeddings_fallback_api_key: secret://env/EMBEDDINGS_FALLBACK_KEY
embeddings_fallback_api_key_header: x-api-key # optional
embeddings_fallback_after: 3                  # consecutive transient primary failures before switching
embeddings_fallback_cooldown: 5m              # time on the fallback before trying the primary again
embeddings_fallback_backfill: no              # auto: also use it for backfill/regenerate (default only new/changed)
```

- `auto`: a circuit breaker. Only transient failures count (unreachable, timeout, HTTP 5xx); credential or other 4xx errors never switch. After `after` in a row, new and changed blocks go to the fallback for `cooldown`, then the primary is tried again.
- `always`: this namespace always uses the fallback (for example a customer on a paid endpoint). The first batch of an empty set goes to the primary so there is a reference vector.
- Secrets follow the same rule: `secret://env/VAR` only. Basic auth is not supported on the fallback.

### Usage metering (billing)

Every embeddings request is metered per namespace in `.paquidermus/usage/YYYY-MM.jsonl` (append-only JSON lines: time, provider `primary|fallback`, endpoint host, model, kind `document|query|probe`, requests, inputs, characters, estimated tokens ≈ chars/4, tokens reported by the provider when it sends them, ok). No credentials are written. Read it aggregated per day, provider, endpoint, model and kind:

```sh
paquidermus usage --since 2026-11-01 --until 2026-11-30 [--json]
curl -H "Authorization: Bearer $PQ_ADMIN" "http://127.0.0.1:8080/usage/alpha?since=2026-11-01"
```

**Switching models.** The index stores the model and dimension of the vector set (table `emb_conjunto`). If you change `embeddings_model`, `embed` and `query --hybrid` stop and ask for `paquidermus-vec embed --regenerate`, which drops the vectors and recreates the vec0 table with the new dimension. Plain `query` falls back to keyword until then.

**Prefixes per model.** Many embedding models expect a task prefix before documents and queries. Paquidermus picks them from a data table, `esquema/embedding-modelos.lnd` (embedded in the binary; a workspace can add `.paquidermus/embedding-modelos.lnd`, checked first). The model name is matched case-insensitively after dropping a Hugging Face org (`nomic-ai/`), an Ollama tag (`:latest`) and the client `@url`; the first matching pattern wins.

| Pattern | Document prefix | Query prefix |
|---|---|---|
| `nomic-embed-text*` | `search_document: ` | `search_query: ` |
| `embeddinggemma*` | `title: none \| text: ` | `task: search result \| query: ` |
| `snowflake-arctic-embed2*`, `snowflake-arctic-embed-*-v2*` | none | `query: ` |
| `snowflake-arctic-embed*` (v1, v1.5) | none | `Represent this sentence for searching relevant passages: ` |
| `mxbai-embed-large*` | none | `Represent this sentence for searching relevant passages: ` |
| `qwen3-embedding*` | none | `Instruct: Given a web search query, retrieve relevant passages that answer the query\nQuery:` |
| `bge-m3*` | none | none |
| `*e5*` | `passage: ` | `query: ` |
| anything else | none | none (one info line on stderr) |

Override in `@config` with `embeddings_prefix_document` and `embeddings_prefix_query`. Quote the value to keep trailing spaces (`"query: "`); `none` means no prefix. The effective prefixes are stored with the vector set (`emb_conjunto`); if they change, `embed` and `query --hybrid` ask for `embed --regenerate`, as with a model change. Indexes built before this table count as nomic prefixes.

## Updatable schema

The parser is generic: an unknown type is still indexed and never an error. Per-type data lives in `esquema/lnd-esquema.lnd` (family, aliases, facets, relation fields, canonical values), embedded in the binary.

- Ontology packs (lnd-1.4 draft §6): `.paquidermus/packs/*.lnd`, each with an `@pack` header (`id`, `version`, `precedencia`, `hash:` = sha256 of the pack without that line). Order: embedded registry → packs by precedence (equal precedence by id) → workspace layer. Pack type names are canonicalized to English. `@retira NAME` removes a type after composing (it still parses, as family `otro`); `@equivalencia A` + `objetivo: B` maps two types without merging them. `paquidermus schema lock` writes `.paquidermus/packs/pack.lock` (`id@version  sha256:HEX`; `init` writes it when absent). A pack whose own `hash:` is wrong does not load (LND-PACK-002, as the kit); a pack that loads but no longer matches the lock is indexed and searched but its types are reported as not validatable (LND-PACK-002); two packs with the same precedence defining the same type get LND-ESQ-010 and that type is not validated. The pack state is part of the composite schema hash in `meta`, so a pack or lock change re-derives the index without re-parsing. `schema show` lists each pack.
- Workspace layer: `.paquidermus/esquema.lnd` (wins over the embedded one).
- `paquidermus schema update <path|url>` copies the layer and re-derives.
- The index stores the schema hash. When it changes, types, facets, relations and FTS are re-derived from stored props without re-reading the `.lnd` files.
- Regenerate the base from lnd-format: `python3 tools/gen_esquema.py …/keywords.json > esquema/lnd-esquema.lnd`.

## Guarantees

- Never writes user `.lnd` files: only `INDEX.lnd`, `AGENTS.md`, `llms.txt`, `SKILL.md` and `.paquidermus/`.
- Deterministic output: generating twice gives the same bytes and doesn't rewrite equal files.
- `index.db` is disposable: `scan --fresh` rebuilds it.

## Numbers (dev machine, 2026-11-04)

| Measure | Result |
|---|---|
| Real corpus: 132 files, 1286 blocks, first scan | 94 ms |
| Re-scan without changes | 4 ms |
| `verify` (full rebuild and compare) | 92 ms |
| Synthetic: 500 files × 20 blocks, scan from scratch | 605 ms |
| Synthetic: incremental without changes | 2.6 ms |
| Synthetic: FTS query with filter | 19 ms |
| Embed 2000 blocks (mock server, overhead only) | 144–180 ms |
| Hybrid query, 2000 blocks (mock) | ~25 ms |
| Tokens: reading the whole corpus vs `query` + 2 `get` | ~117,000 vs ~640 |

More context for agents: `README-AI.lnd`. Progress and decisions: `bitacora.lnd`.
