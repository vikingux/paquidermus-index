# Paquidermus

Portable index and memory for AI projects written in LANDDY `.lnd` files. One binary, one derived SQLite file (`.paquidermus/index.db`), no services. Agents (and people) search and cite blocks instead of reading whole files, follow what changed since their last visit, and talk to it over MCP.

Version **v0.2.0**. Linux amd64 binaries only; the source code is private. See `LICENSE`.

## Installation

1. Download `paquidermus-v0.2.0-linux-amd64.zip` from [Releases](https://github.com/vikingux/paquidermus-index/releases) and unzip it:

   ```sh
   python3 -m zipfile -e paquidermus-v0.2.0-linux-amd64.zip .   # or: unzip paquidermus-v0.2.0-linux-amd64.zip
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
paquidermus embed [--regenerate]      # embeddings (runs paquidermus-vec)
paquidermus token new [--read]        # MCP token (printed once, only sha256 stored)
paquidermus mcp                       # MCP over stdio
paquidermus version | --version       # version, build kind (static/vec), commit
```

`-C DIR` changes the working directory. `query`, `get` and `stats` run an incremental scan first.

**Search mode.** `query` and MCP `search` are hybrid (BM25 + vector KNN fused with RRF, k = 60) when vectors exist for the configured model and the embedding endpoint answers (3 s timeout). Otherwise they fall back to keyword silently. The mode used is printed (`mode keyword|keyword-any|hybrid|filters`) and returned as `mode` in JSON/MCP. `--keyword` forces BM25; `--hybrid` forces hybrid and fails if it can't.

**Spanish aliases.** Old names (`indice`, `cambios`, `verificar`, `--tipo`, `--estado`, `--hibrido`, `--regenerar`…, config keys `ignorar`, `embeddings_modelo`, MCP tools `buscar`, `leer_bloque`…) still work for one release with a deprecation warning. `.lnd` block types and keys from the SPEC (`@tarea`, `estado`…) are unchanged.

## Configuration

Settings live in `.paquidermus/config.lnd`. **Every key goes inside the `@config` block, before its closing `@@`.** Keys outside it are ignored with a warning.

## Context and changes (start here)

```
paquidermus context "what blocks the release?" --budget 2000 [--keyword] [--format text|json|lnd]
paquidermus changes --since CURSOR [--max 200] [--json]
```

- `context` runs the search (hybrid by default, keyword fallback), then packs the hits and, with lower priority, their 1-hop related blocks into the budget (tokens ≈ characters/4). No duplicates. Each block has `ref` (file#id), `type`, `status`, `score`, `via` (for neighbors) and `content`; the last block is cut with `… [truncated]` if needed. It also returns `omitted`, `mode` and `warnings`.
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
- `paquidermus resolve ANCHOR...` (MCP `resolve`, read level) batch-checks citations: `ok | stale | missing | invalid` plus `current_anchor`. Exit code 1 unless all are ok.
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
- stdio: pass the token as tool param `token` or env `PAQUIDERMUS_TOKEN`. Comparison is constant-time on the sha256. A future HTTP transport uses `Authorization: Bearer <token>` with the same checks (`indice.BearerToken` + `AuthorizeRead`/`AuthorizeWrite`).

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

More context for agents: `README-AI.lnd` (included in the release zip).
