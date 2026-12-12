---
name: lnd-paquidermus
description: Read and edit this folder's .lnd memory through the Paquidermus index, without opening whole files. Use it before looking for context, tasks, decisions or sources in .lnd files.
---

# .lnd memory with Paquidermus

0. Start here: `paquidermus context "question" [--budget 2000] [--json]` (best blocks + 1-hop relations within the budget); `--summaries` to skim first, `paquidermus summary PATH --blocks` for one file.
1. Search: `paquidermus query "words" [--type T] [--status S] [--file FOLDER] [--max 10] [--json]` (hybrid when vectors exist; `--keyword` forces BM25).
2. Read the exact block: `paquidermus get ID` (or `doc#ID`). Use `--format lnd` to get raw .lnd text.
3. Relations: `paquidermus rel ID`. Cite by `anchor` (PATH#ID@HASH) and verify with `paquidermus resolve ANCHOR...`. Changes: `paquidermus changes --since CURSOR` (use the `cursor` from the previous call; tombstones = deleted).
4. After editing a .lnd: `paquidermus scan`; to check the index: `paquidermus verify`.

Format rules: `@type id` opens, `@@` closes, `---` separates sections; `key: value` right after opening; `key::` … `::` multiline; blank line = Markdown body; `// ` comment; `.@@` escapes; `@(id)` reference; `rel: type @(target)` relation. An unknown type is not an error. Secrets only as `secret://…`. Do not edit INDEX.lnd, AGENTS.md or llms.txt: they are generated.
