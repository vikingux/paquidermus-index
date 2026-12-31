# Changelog

## v0.6.0 (2026-12-31)

### Fases 2-4 del plan fusionado (blindaje, ingesta, gobernanza) y medición en LoCoMo

- **`@baul` con agilidad criptográfica.** Nuevos campos `perfil_cripto` (`age-x25519-v1` | `age-hybrid-x25519mlkem-v1`), `kid`, `rot_epoch` y `aad_binding`; diagnósticos `LND-BAUL-006` (`kid` sin perfil: no se puede verificar el algoritmo), `LND-BAUL-007` (híbrido sin época de rotación, aviso) y `LND-BAUL-008` (**downgrade**: el perfil dice híbrido y el AAD no lo ata). Test `TestBaulAgilidadCriptografica`.
- **Puerta P0 en la ingesta.** `p0Gate` en `internal/server/http.go`: un `.lnd` con cualquier diagnóstico de nivel `error` se rechaza con 400 `P0: <archivo> no entra en el índice: …` antes del `rename` a `inbox/`; los avisos no bloquean y los `.md` no pasan por la puerta. Test `TestIngestP0Gate`.
- **Validador `--estricto-nuevo` con trinquete** (`lnd-format`): `.lnd-baseline` congela la deuda heredada (ruta + sha256); el trinquete solo perdona los avisos de archivos congelados cuyo sha256 no cambió. JSON con `avisos` separado de `errores`.
- **Medido en LoCoMo** (`bench/`): Recall@5 por sesión **82,0 %** con `--keyword` (FTS5/BM25), 87,2 % @10 y 91,2 % @20, 37 ms; azar 1,8 %; BM25 ingenuo 79,9 %. **La granularidad manda**: con bloques de turno suelto (5 882 bloques) el turno exacto baja al **50,0 %**; con **ventanas de 4 turnos y solape 2** (2 739 bloques) sube al **74,7 %** leyendo 4,3× menos texto que la sesión entera. **El híbrido con pasajes del tamaño correcto sí gana**: 63,3 % → **71,7 %** en la misma muestra (con bloques de sesión, en cambio, bajaba: 79,1 % vs 82,0 %). **Reranker cross-encoder probado y descartado** (70 % → 50 %, 28-70× más latencia). **No** es comparable con la precisión de respuesta con LLM juez (Mem0 ~92,5 %, Zep ~94,7 %, agentmemory 89,5 %): pq no responde, recupera.
- **Solape en el digest.** `digest_chunk_solape` (375 por defecto; `-1` lo apaga, `0` = trozo/4): `chunkText` arrastra la cola del trozo al siguiente. `TestChunkTextSolape`.

## v0.6.0-dev (2026-12-29)

### Subconjunto individual `lnd-1.2` y `lnd render` (Apache-2.0 completo)

- **CLI `lnd` individual (`cmd/lnd`, `internal/lnd`).** `validate --strict --format json`, `fmt` con regeneración `// ids:`, extensiones `ext:`, `@baul` mono-destinatario (`age`/`rage`, `cli_tty`, `header_hmac_sha256:`), aviso de deprecación `LND-DEP-001` ante `mcp_token:` en claro, y `export-html` con CSP hermética.
- **`lnd render` (Apache-2.0).** Subcomandos `prompt`, `specstream --format jsonl`, `chat-cards --platform slack|teams` (redactando siempre cargas `@baul`), `html` y `init`.
- Las capacidades corporativas (RBAC/UCAN/Cerbos `lnd project`, `@baul` multi-destinatario/HSM, DLP `lacuna` y firmado institucional Ed25519/HMAC) se mantienen en `paquidermus-core`.

## v0.5.1 (2026-12-11)

### C5: `.zip` archives and latency at 20,000 files

- **Zip reader (`internal/zipread`).** Archives are read in memory, never extracted. Limits count bytes actually decompressed (`io.LimitReader`), not header sizes: archive 256 MiB, total 256 MiB, entry 32 MiB, 10,000 entries, compression ratio 100 (entries under 1 MiB exempt). Entries with `..`, absolute paths, drive letters, backslashes, symlinks or non-regular modes are refused; nested archives are refused (depth 0). Over the total or entry-count limit the rest of the archive is skipped.
- **Index.** `.lnd` files inside a `.zip` in the workspace are indexed read-only under a stable virtual path `dir/a.zip!/inner/x.lnd` (query, get, resolve, meta, verify). Hidden entries (`.x`, `__MACOSX`) and ignore patterns are honoured; Memory Defense and hidden blocks apply as for any file. Refused entries are warned (`zip-entry-rejected`, `zip-rejected`). An unchanged archive is not re-read. `export citations` writes no sidecar inside an archive. Opt-in: off by default, enable with `zip: yes` (a workspace backup `.zip` would otherwise duplicate ids). Config: `zip`, `zip_max_archive`, `zip_max_total`, `zip_max_entry`, `zip_max_entries`, `zip_max_ratio` (sizes as `32MiB`).
- **Inbox.** New digest mode `archive` (rule `dg-archive`, `*.zip`): each inner file is digested with the usual rules into one `.lnd`, with `origen: inbox/a.zip!/inner/path`, and a note lists refused entries and why. An office document inside is checked against the same limits before parsing; a PDF goes to a private temp file for `pdftotext` and is removed at once.
- **Latency.** Same corpus (20,027 files, 92,048 blocks) and method as 2026-11-16, same box: CLI `query` p95 443.9 → 124.2 ms (p50 347.7 → 93.9), MCP `search` p95 100.5 → 37.0 ms (p50 18.1 → 6.6), CLI resolve of 3 citations p50 299 → 70 ms. Causes fixed: `Inconsistencies()` recomputed over the whole index on every CLI call (now cached per index generation), serial `stat` and glob matching in the refresh walk (now parallel stat and literal-prefix ignore), and bm25 over ~40k matches for common terms on one connection (now ranked by rowid range on read-only WAL connections from 20,000 blocks up; same results, checked over 216 query variants).

### Backlog (non-R3)

- **Pack alias scoping.** A pack's `alias:` (type or field) binds only a free name, a name that already means the same type or field, or one bound by a pack of lower precedence. It never rebinds a registry or lexicon name (`alias: note` on a pack type no longer turns every `@note` into that type; a field `alias: status` no longer captures `status:` everywhere) nor another pack's alias at the same precedence. The alias is left unbound and the pack reports `LND-ESQ-010` (1.4 §5.2) with the reason in `schema check` (`alias_collisions` in `--json`), so the check exits 1. Scope written under an alias or a former name (`@hito` with `embarque:`, `shipment:` after renames) stays covered by tests.
- **`kit_proposed` types as an opt-in pack.** New bundled pack `kit` (`paquidermus schema install kit`, then `schema lock`) with the 18 types of `kit_proposed` in `lexico.json` and their Spanish aliases (an `@receta` becomes `recipe`, `@viaje` `trip`…). The registry itself is unchanged (1.3 §10 rule 1): without the pack an `@receta` is still an unknown type. The pack is generated from the lexicon by `esquema/kit_pack_test.go` (`PQ_GEN_KIT=1`), which fails if they drift.
- **Draft 1.4 citation form in `resolve`.** `doc · @type id · h:12hex` is read wherever an anchor is (`get`, `resolve`, MCP `get`/`resolve`, `export citations`, citation checks of `schema --impact`). The type is checked against the block (canonical names, so `@tarea` = `@task`); a different type with that id is `missing`. Without `h:` the citation is an address: `stale` with warning `citation-without-hash`, never verified. In files, a `cita:` value may name the doc relative to the citing file; inline only the form with `h:` is taken. The `invalid` error message now names both forms.
- **Self-Improvement fields on `@schema-change`.** Optional `problem`, `rationale`, `predicted_impact`, `observed_impact` (Spanish `problema`, `justificacion`, `impacto_previsto`, `impacto_observado`, rewritten by `fmt --canonical` only inside the block). They are carried in `schema check --impact` (text and `--json`), and changes sharing a `problem:` are grouped (`problems` in the impact JSON). They never enter the change's content id, so ids and `applied:` lines are unchanged.
- **`integrity build/verify` with archives.** With `zip: yes`, the `.lnd` entries of `.zip` archives enter the manifest as `a.zip!/inner/x.lnd`, hashed per file and per block, read once per archive under the zip limits. Entries the index refuses (traversal, symlinks, over a limit) are not in the manifest; a changed entry is `modified` down to the block, and an archive that stops reading shows its entries as `removed`. With zip off (default) nothing changes.
- **`context --format lnd` with summaries.** The lnd output now carries what the text and JSON outputs had: `resumenes: si` in `@config contexto`, a `@nota f-N` per file summary (`ref`, `bloques`, `resumen::`) after the blocks, and a `@nota avisos` with the warnings. Multiline values are escaped so block text can never close them. MCP `context` takes `format: "lnd"` for the same document. Checked with `lnd_check_v12 --estricto` in the tests.
- **Inbox: `.eml`, `.mbox` and HTML.** New digest modes `email`, `mbox` and `html` (rules `dg-email`, `dg-mbox`, `dg-html` in `esquema/digest-tipos.lnd`; `*.html`/`*.htm` move from `code` to `html`, `.xml`/`.svg` stay `code`). Messages are parsed in memory with the standard library and the archive limits; attachments go through the same modes as zip entries (`inbox/a.eml!/name`), archives attached to a message are refused as nesting, and HTML is reduced to text without running or fetching anything. Tests: headers and encodings, attachments (office, html, traversal and duplicate names, nested zip, skip rule), `zip_max_entry` / `zip_max_entries`, a broken `.eml`, mboxrd quoting and latin-1, and `--estricto` on the digests.
- **Inbox failures in `log.lnd`.** `paquidermus inbox` (and `--watch`) writes each digest failure as an `@evento` with `codigo: inbox-failed` and `archivo: inbox/REL`, deduped like the scan warnings (a 10-minute retry with the same error is not logged again). Messages lose the workspace path, email parser errors no longer quote the offending header line (ledger included), and with Memory Defense on (redact or block) the message is redacted with the same detectors before it is stored. The log stays valid under `--estricto` (tested).
- **MCP `inbox` tool (read-only).** Lists `inbox/` (or `inbox/AGENT`) with `processed`, `failed` and the new `waiting` state for originals not digested yet, plus the digest mode, digest path, attempts and error (redacted when Memory Defense is on). Filters are `agent`, `state` and `max`. It never digests, hashes or writes the ledger: processing stays with `paquidermus inbox` or the server watcher, so an agent cannot start a second writer racing them. Library: `digest.ReadStatus`.

## v0.5.0 (2026-12-10)

### R2: licensed server image (memoria-server)

- **Offline license (Ed25519).** Licensed builds (`PQ_LICENSE_PUBKEY` at build time, public key only) refuse to `serve` without a valid license: missing, altered, issued by another key, expired, without the `server` feature, or with more namespaces than `limits.namespaces`. No network. Sources: `--license`, `PAQUIDERMUS_LICENSE`, `PAQUIDERMUS_LICENSE_FILE`, `ROOT/license.json`. Builds without a key are development builds and only warn. Production licenses are issued by the maintainer. See `docs/licenses.md`.
- **memoria-server image.** `deploy/memoria-server/Dockerfile`: multi-stage, static binary, distroless `static-debian13:nonroot`, `/data` volume, healthcheck, about 19 MB. Compose example. Trivy 0.77: 0 vulnerabilities.
- **Customer pull tokens.** `docs/registry.md`: one machine account per customer with Read on the GHCR package and a classic `read:packages` token (GHCR rejects fine-grained tokens).
- **Local rerank tier.** Optional `rerank*` keys; Text Embeddings Inference or Cohere-compatible endpoints; a failing reranker never fails a search. Prefix rule for `hs-embed-1` (no prefixes). Both Hindsight models verified MIT on Hugging Face.

### Crash-safe file writes (`internal/atomicfs`)

Persistent and user-visible files are now written atomically: temp file in the same directory, fsync, keep the existing mode, rename over the target, fsync the directory. A crash or power loss leaves the old file or the new one, never a truncated one, and temp files are removed on error. Own implementation of the atomicfs pattern (no dependency). Migrated: `INDEX.lnd` / `AGENTS.md` / `llms.txt` / `SKILL.md` and agent outputs (`generar.Escribir`), `fmt --canonical --write`, citations sidecars, inbox digest `.lnd` conversions, `schema apply` packs and `pack.lock`, pack installs and lock refresh, `schema.lnd` updates, workspace and server config, `init` files, `.paquidermus/log.lnd` rewrite, namespace `VFS.md`, inbox uploads (rename of the staged upload) and folder copies. On Windows a rename blocked by an open handle is retried briefly. `.paquidermus/log.lnd` is a full rewrite, so it is covered too. Append-only files (usage `.jsonl`, server config appends) and the SQLite index are unchanged.

### Ingest inbox: standalone command, Office formats, state ledger

Dropped files were already digested by `serve`; this makes the inbox usable in any workspace and observable. Originals are still only read, and digests are still rebuilt only when the sha256 changes.

- `paquidermus inbox [--agent NAME] [--watch [--poll 5s]] [--json]` and `inbox status [--json]`. `--agent` limits a run to `inbox/NAME` and `digest/NAME` (one folder per agent). `--watch` polls and skips files modified in the last 2 s (still being copied). Exit 1 if a file failed.
- State ledger `.paquidermus/inbox-state.json` (also written by `serve`): `processed` or `failed` per original, with sha256, time, attempts and error. A failed file with the same content is retried after 10 minutes, not on every poll; a changed original is retried at once; deleting the original removes its entry and digest.
- Provenance in each `@fuente` block: `modificado` (original's date) and `procesado` (digest date), next to `origen`, `sha256`, `mime`, `size`.
- Office text without external tools: `.docx`, `.xlsx`, `.pptx`, `.odt`, `.ods`, `.odp` (standard library `archive/zip` and `encoding/xml`, zip-bomb guard). A corrupt container is recorded as failed instead of silently indexed as metadata.

### 4-way Recall with RRF and a token budget (R1.5)

`paquidermus recall "QUESTION"` and MCP tool `recall`: four ranked lanes fused with Reciprocal Rank Fusion (k=60, score = Σ 1/(60 + rank), ties by path:line) and packed into `--max-tokens` / `max_tokens` (default 2000). Pure Go, no LLM, no clock.

- Lanes: `bm25` (FTS5), `vector` (sqlite-vec KNN; paquidermus-vec only, when the index has vectors of the configured model), `graph` (blocks one relation away from the top bm25/vector hits, by summed 1/rank of the hits they touch) and `temporal` (window from `--since`/`--until` or the ISO dates in the question, newest first; without a window, the dated candidates of the other lanes). `--lanes` runs a subset; every lane reports `ok`, `empty`, `unavailable` (with a reason) or `off`.
- Static build: the vector lane is `unavailable` and the other three are fused; with `embeddings: yes` the static binary hands `recall` to paquidermus-vec, like `query`.
- Budget packing is shared with `context` (same rules, now one function): greedy in fused order, a block that does not fit is cut with `… [truncated]` when at least 80 characters fit, else skipped. Output: blocks with ref, anchor, RRF score, per-lane ranks and date; `used`, `candidates`, `omitted`.
- Hidden blocks are filtered inside every lane (keyword, vector, graph neighbours, dated blocks) unless `--include-hidden` / `include_hidden`.
- Hybrid search now reuses the same vector-lane and RRF code (no behaviour change).

### Memory Defense: redact or block secrets and PII before indexing (R1.5)

Opt-in, per workspace (a server namespace has its own `config.lnd`), default **off**: nothing changes unless it is set. Pure Go, no LLM, no network.

```
memory_defense: off | redact | block            # inside @config in .paquidermus/config.lnd
memory_defense_kinds: all | secrets | pii | kind[, kind…]
```

- Detectors: secrets (`private_key`, `aws_key`, `github_token`, `slack_token`, `api_key`, `jwt`, `bearer_token`, `connection_string` (user:password@), `password` (also `token`, `secret`, `api_key`… as `key: value`)) and PII (`email`, `phone`, `card` (Luhn), `ssn`, `ip`). `secret://…` references, `sha256:` hashes, `${VAR}` and counters such as `max_tokens: 2000` are not findings.
- `redact`: each finding becomes `[REDACTED:kind]` in the text that is parsed, so block text, props, FTS, facets, relations, dates, anchors, recall and the text sent to the embeddings endpoint are all derived from the redacted text. Line numbers do not move.
- `block`: a block with any finding is not indexed (header lines with findings are dropped). Its relations become dangling.
- Ledger (table `defensa`): file, line, block id, action and counts per kind, never the value. `paquidermus defense [--json]`, `stats` / MCP `stats` (`memory_defense`), the scan summary and one `memory-defense-blocked` warning per blocked block.
- Changing the mode, the kinds or the rules re-reads every file once; when it is turned on, `index.db` is compacted (FTS5 optimize, VACUUM, WAL truncate) so text indexed earlier is gone from the SQLite files.
- Complements `oculto: si` (visibility, unchanged). `.lnd` files on disk are never modified.

### Memory Defense: Ecuador IDs, IBAN and IPv6 (R1.5)

- New PII kinds, all in `pii`: `cedula_ec` (10 digits, province 01–24 or 30, third digit below 6, modulo-10 check digit), `ruc_ec` (13 digits: natural person = valid cédula + establishment; private company = third digit 9, modulo 11 with 4,3,2,7,6,5,4,3,2; public entity = third digit 6, modulo 11 with 3,2,7,6,5,4,3,2 and check digit at position 9; establishment never 000/0000), `iban` (ISO 13616: per-country length table from the SWIFT IBAN registry, mod-97 = 1; plain or grouped in fours) and `ipv6` (`net/netip`; loopback, unspecified and mapped loopback are not findings; `std::x`-style code is not taken as an address).
- Numbers right after time-like keys (`time`, `ts`, `mtime`, `date`, `…_at`…) are not IDs. Rule version 2: enabled workspaces re-read their files once.
- Known false negatives, by design: some older company RUCs do not pass modulo 11 (the tax authority notes this) and are not detected.

### Integrity manifest, signed with Ed25519 (R1.5)

`paquidermus integrity build` writes `.paquidermus/integrity.json`: the sha256 of every indexed `.lnd` file and of every block (key, line, anchor), read from disk, signed with Ed25519 over the compact JSON of `manifest` (as license files are). `paquidermus integrity verify` checks the signature and then every file and block: `added`, `removed` and `modified` files and blocks. Exit codes: 0 ok, 3 bad or untrusted signature, 4 content differs, 2 usage.

- Private key: never in the workspace or the repository. `--key FILE` (base64 seed, as `integrity keygen --out FILE` writes it, mode 0600; a file inside the workspace is refused) or `secret://env/VAR`, also from `PAQUIDERMUS_INTEGRITY_KEY` or config `integrity_key: secret://env/VAR`.
- Trust: the public key is embedded, which alone only shows tampering (anyone can re-sign). Pin the signer with `--pub BASE64|FILE` or config `integrity_public_key` to require that key (`untrusted_key` otherwise).
- MCP `integrity_verify` (read level, verify only, never signs; manifest path must stay inside the workspace). Hidden block ids are shown as `(hidden)` unless `--include-hidden` / `include_hidden`.

### Meta: file metadata without content (R1.5)

`paquidermus meta [PATH...] [--json] [--include-hidden]` and MCP `meta`: path, size, mtime, MIME (`text/x-lnd; charset=utf-8` for `.lnd`), profile, sha256, block count and types, `hidden_blocks` (a count) and Memory Defense counts. No titles, text or block ids. Hidden blocks are counted, but their types are only added with `include_hidden`: the number is not secret, what they are about is.

### Extractive summaries; context --summaries (R1.5)

- Block summary: title, then the first sentence of its `summary` / `description` / `text`-like field or of its body (sentence ends at `. ! ?` + space or at `。！？`; headings, tables and code skipped; decimals kept); fallback: up to three short `key: value` facts. Each line capped at 160 characters, cut on a word boundary with `…`, rune-safe. File summary: file title, then visible block counts by type. Pure Go, no LLM, deterministic, built from the indexed (Memory Defense redacted) text.
- `paquidermus context "Q" --summaries` and MCP `context` `summaries: true`: each block packed as its summary within the same budget (`--max-tokens` / `max_tokens` accepted as alias of `budget`), then file summaries while they fit. Hidden blocks are filtered as before.
- `paquidermus summary [PATH...] [--blocks] [--json] [--include-hidden]` and MCP `summary`.
- AGENTS.md and the skill mention `--summaries`, `summary`, `meta` and `integrity_verify`.

### R1.5 validations C2, C6, C7 and a pack lock fix

- Tests for the cases in ROADMAP: C2 (four-party citation chain: 10 cross-folder citations; an ETA change makes exactly the 2 citations of that block stale, exit 5; re-citing with `current_anchor` gives 0; the timeline joins the four parties in date order; a deleted block is `missing` with a tombstone in `changes`), C6 (en/es/zh workspace: same blocks, relations and counts as English-only; `fmt --canonical --write` + `scan --fresh` keeps every value, comment and order; canonical → es → canonical byte for byte; draft zh names are left untouched) and C7 (logistics 0.1.0 → test 0.2.0 with a new field, a rename kept as alias and a closed set: no new diagnostics on old files, `fmt --canonical` renames only when run, stale lock flagged, clean rollback).
- Fix: a `pack.lock` that pins a pack at another version (0.2.0 installed, lock still at 0.1.0) was treated as «not locked» and the pack was validated; it is now `mismatch` (LND-PACK-002: indexed, not validated) until `schema lock`.
- CLI exit codes of `integrity verify` (0, 2, 3, 4) and `meta` are tested on a real process.

## v0.4.0 (2026-12-10)

### Incremental scan: same-size rewrites in one mtime tick

Incremental `scan` skips a file when its stored size and mtime match. Two rewrites of the same byte size inside one filesystem timestamp tick (about 4 ms on ext4, 2 s on FAT) looked identical, so the second edit was never indexed and `verify` diverged. A file whose mtime is less than 2 s older than the moment it is indexed is now stored with mtime 0 ("racily clean", as in git): the next scan re-hashes it, and stores the real mtime once it is no longer racy. Unchanged content is still not reindexed. No schema change; existing indexes keep working.

### Concurrent scans (C1)

Concurrent `scan` (and other write transactions) on the same `index.db` no longer fail with `database is locked` / `SQLITE_BUSY_SNAPSHOT`. Both drivers open the file with `_txlock=immediate`, so a transaction that reads and then writes takes the reserved lock at `BEGIN` instead of upgrading after another connection has committed. Implicit reads stay deferred. `busy_timeout` is still 5s.

### Hidden blocks (`oculto:` / `hidden:`)

Blocks marked `oculto: si` (or `hidden: yes` / `true` / `sí` — the same truthy forms as config flags) are omitted from reads by default. This is a visibility flag, not encryption: the text stays in the `.lnd` file and in the index.

- Filtered at the index read layer (`bloque.oculto`, default off): `query` / `search`, `get`, `context` (including lane 0), `rel`, `timeline`, `resolve`, `changes` (events of a live hidden block), and MCP `schema_impact` usage lists. New read paths that use `Consulta` / `GetOpts` / `ReadOpts` inherit the filter.
- Opt-in: CLI `--include-hidden` (Spanish alias `--incluir-ocultos`); MCP `include_hidden` (default false) on those tools.
- `get` (and a `get` of an anchor, `timeline`, `resolve`) of a hidden id without the flag behaves as not found: same error as a missing id, no hint that the block exists.
- `stats` still counts every indexed block (aggregates, no titles or bodies). Schema `apply` still sees hidden blocks so a retire-in-use check cannot be bypassed by hiding a note.
- Existing indexes gain the column on open and are backfilled from props; `FormatoDB` is unchanged.

### Schema changes as blocks (@schema-change)

A pack now changes through reviewed `@schema-change` blocks (Spanish alias `@cambio-esquema`) instead of hand edits. Closed op set, after the KGCL taxonomy (no KGCL syntax or dependency): `rename`, `add-alias`, `retire` (optional `replaced_by`), `move` (owner pack or family), `change-relation`. Status `proposed` (default), `approved`, `rejected`; `replaces:` supersedes an earlier change. Details and codes: `docs/schema_change.lnd`; minimal example: `docs/examples/schema_change_min.lnd`.

- `schema diff OLD NEW [--packs DIR] [--json]`: two versions of one pack (files or a built-in id; exactly one `@pack` each, same id, else LND-CHG-014) as proposed blocks with content ids. With the other packs (DIR, default the workspace's installed packs) a type that moved is a `move`, not a `retire`.
- `schema apply FILE [--dry-run] [--force] [--json]`: applies approved changes to the installed packs and their `pack.lock` lines. Atomic, idempotent (`applied: ID HASH8 · reason` in `@pack`; a reused id with other content is refused), never reverts (an applied change now rejected is LND-CHG-013), refuses a pack that already fails its hash or lock. Retiring a name still in use without `replaced_by` needs `--force`. Never rewrites user .lnd files; lists what `fmt --canonical` would migrate.
- `schema check --impact FILE [--json]`: blocks, files, packs, suggested views and citations per change (`stale_on_migrate`).
- `schema check --strict`: fails on uses of a name retired without replacement whose exact `PATH#HASH` (file path and anchor hash, recorded at apply) is not in the tombstone's `baseline:`, so a rebuilt index or a clone gives the same answer; an old block copied to another file, or a moved file, counts as a new use. Bare-hash baseline entries (5bb50cf) are still read and match by content; `schema check` warns about them (LND-CHG-017) and `schema apply` migrates each to `PATH#HASH` when its hash is in exactly one file, leaving ambiguous ones (several files) as they are.
- A type retired with `replaced_by` keeps its `fields:` in the tombstone: blocks written with its old names keep validating (`--impact` lists them as `inherited_keys`). A rename back to a deprecated name of the same type (the reverse change) applies. `--impact` chains the changes of the file in order, like apply. `schema diff --packs` proposes the alias and relation changes of a field that moved with its type.
- Readers: `deprecated:` on `@type`/`@field` and `replaced_by:` on `@retire` keep old names resolving; a tombstone keeps every name of what it retired. New warnings LND-CHG-101 (deprecated name), LND-CHG-102 (retired name) and LND-CHG-015 (move left a field behind), LND-CHG-017 (baseline entry without path); errors LND-CHG-001..014 and 016 for change files.
- **Behaviour change:** `schema check` exits 0 when the only diagnostics are LND-CHG-101/102 (LND-ESQ-020/021 and pack codes still exit 1).
- MCP: read-only `schema_diff` and `schema_impact` tools.
- Lexicon: new English keys `op`, `kind`, `new`, `replaced_by`, `reason`, `pack`, `deprecated`, `applied`, `baseline`, without Spanish aliases. The Spanish keys (operacion, clase, nuevo, reemplazado_por, motivo, obsoleto, aplicado) are read only inside `@schema-change` blocks, so existing user keys such as `motivo:` keep their meaning and `fmt --canonical` leaves them alone. `tipos-es-en.json` and `esquema/lnd-esquema.lnd` are unchanged.

### Breaking: JSON field names in English

Per the language decision (English canonical, Spanish and Chinese as aliases), the JSON keys and change values that were still in Spanish are now English. No compatibility with v0.3.0 output: update consumers.

Block objects (`indice.Resultado`):

| before | after |
|---|---|
| `ruta` | `path` |
| `linea` | `line` |
| `tipo` | `type` |
| `familia` | `family` |
| `titulo` | `title` |
| `extracto` | `excerpt` |
| `puntaje` | `score` |
| `texto` | `text` |

Change events (`indice.Evento`, embedded in `indice.Change`): `ruta` → `path`, `cambio` → `change`; `n`, `id`, `ts`, `tombstone`, `anchor`, `anchor_status` unchanged.

Values of `change`: `archivo_alta` → `file_added`, `alta` → `added`, `cambio` → `changed`, `baja` → `deleted`, `archivo_baja` → `file_deleted`, `tumba` → `tombstone`. The index stores events as before and maps them on read, so no rebuild is needed.

Affected JSON: CLI `query --json` / `--format json` (`results`), `get ID --json`, `get ANCHOR --json`, `resolve --json`, `resolve --all --json`, `changes --json`, `scan --json` (`events`), `export citations` (sidecar, `--stdout`); MCP tools `search`, `get`, `resolve`, `changes` (stdio and `serve` over HTTP). The text output of `changes`, `scan`, `watch` and `get` prints the new change values.

Round 2 (same release, also breaking): every other JSON object the CLI and MCP print.

| output | before | after |
|---|---|---|
| `rel --json`, MCP `rel` (`indice.Enlace`) | `sentido`, `tipo`, `campo`, `otro`, `ruta`, `linea`, `existe` | `direction`, `type`, `field`, `other`, `path`, `line`, `exists` |
| same, values of `direction` | `sale`, `entra` | `out`, `in` |
| `scan --json`, HTTP ingest `scan` (`indice.Resumen`, untagged before) | `Archivos`, `SinCambios`, `Cambiados`, `Nuevos`, `Borrados`, `Bloques`, `Eventos` | `files`, `unchanged`, `changed`, `new`, `deleted`, `blocks_reindexed`, `events` |
| `stats --json`, MCP `stats` (`indice.Estadisticas`) | `anclas_viejas`, `Archivos`, `Bloques`, `ConID`, `Relaciones`, `Facetas`, `Eventos`, `Rotas`, `PorTipo`, `PorFamilia`, `Desconocidos`, `BytesDB`, `EsquemaVersion`, `EsquemaHash`, `Build`, `Vectores` | `stale_anchors`, `files`, `blocks`, `blocks_with_id`, `relations`, `facets`, `events`, `dangling`, `by_type`, `by_family`, `unknown_types`, `db_bytes`, `schema_version`, `schema_hash`, `build`, `vectors` |
| counts in `by_type`, `by_family`, `unknown_types` | `nombre` | `name` |
| `context --lane 0 --json`: tasks in `state` | `ID`, `Doc`, `Titulo`, `Estado`, `Entrega`, `Prioridad`, `Fase` | `id`, `doc`, `title`, `status`, `due`, `priority`, `phase` |
| same: `decisions`, `open_decisions` | `pregunta`, `estado`, `elegida`, `puntaje`, `reabrir_si`, `opciones` (`opcion`, `puntaje`), `candidatas` | `question`, `status`, `chosen`, `score`, `reopen_if`, `options` (`option`, `score`), `candidates` |
| same: `conflicts` | `pregunta`, `respuestas` (`elegida`, `puntaje`) | `question`, `answers` (`chosen`, `score`) |
| same: `next`, `metrics`, `corpus` | `ID`, `Doc`, `Texto`, `URL`; `ID`, `Doc`, `Valor`, `Unidad`, `Etiqueta`; `Docs`, `Of`, `Blocks` | `id`, `doc`, `text`, `url`; `id`, `doc`, `value`, `unit`, `label`; `docs`, `of`, `blocks` |
| `embed --json` (`indice.ResumenEmb`) | `Total`, `Nuevos`, `Iguales`, `Borrados`, `Dim`, `Modelo`, `Duracion` | `total`, `embedded`, `unchanged`, `removed`, `dim`, `model`, `duration_ns` |
| MCP `verify` (`indice.Verificacion`) | `Incremental`, `DesdeCero`, `Iguales`, `Duracion` | `incremental`, `from_scratch`, `equal`, `duration_ns` |
| `esquema.Equivalencia` (library) | `origen`, `objetivo`, `relacion`, `nota` | `source`, `target`, `relation`, `note` |

Not changed, on purpose: values that come from the schema or the data (`family` names such as `productividad`, relation types such as `depende_de`, status values such as `hecho`, which are also the keys of lane 0 `state` and `counts`); there is no family name table in the lexicon yet. The conformance output (`conformance --json`: `packs.tipos`, `packs.errores`, `nombre`) keeps the keys of the shared fixtures. The per-file parse diagnostics stored inside the index (`linea`, `nivel`, `codigo`, `mensaje`) are storage, not output. New outputs (`timeline`, `open_decisions`, `schema check`, git `author`) were English from the start, except the lane 0 decision keys listed above.

### Added

- `fmt --canonical` also rewrites installed pack type and field names to their English canonical names (`@embarque` → `@shipment`, `destino:` → `destination:`), from the nearest workspace's `.paquidermus/packs/`; idempotent; the lexicon wins over a pack.
- Logistics pack scope: `milestone`, which the pack extends but does not own, is validated with the pack's fields only on blocks carrying `shipment:` (alias `embarque:`); project milestones elsewhere get no LND-ESQ-020/021.
- `paquidermus export citations [PATH...] [--out FILE | --stdout] [--check] [--as-of YYYY-MM-DD]`: writes `name.citations.json` next to each `.lnd` with every citation resolved, for offline viewers. Schema `paquidermus.citations/1`, English from its first version. Alias: `resolve --all [--json]`.
