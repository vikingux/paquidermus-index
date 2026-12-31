# Security policy · Paquidermus

## Reporting a vulnerability

**Do not open a public issue for a security problem.** Report it privately:

1. Go to the **Security** tab of this repository → **Report a vulnerability**
   (GitHub private vulnerability reporting is enabled for this repo).
2. Or email: **security@vikingux.dev** with a subject starting `[paquidermus]`.

Please include: affected version/commit, a minimal reproducer (a `.lnd` file,
a query, a request), and how you believe it should behave.

**What happens next.** We acknowledge within 5 working days. We work on a fix
in a private fork, keep you posted, and coordinate publication: the advisory
and the CVE (if any) are published **only after a fixed release exists**. You
are credited unless you ask not to be.

## Scope

In scope (this repository):

- The index and search engine (`internal/indice`): FTS5 query construction,
  SQL handling, path traversal when reading workspaces, zip import.
- The `.lnd` parser and validator (`internal/lnd`): parser crashes, rules that
  can be bypassed, `@baul` secret handling and its HMAC.
- The HTTP server and MCP tools (`internal/server`, `internal/mcp`): auth,
  upload (ingest), path handling, privilege boundaries, prompt-injection
  surfaces that make an agent do what the document asks rather than what the
  operator asked.
- Secret redaction (`internal/indice/defensa.go`): a secret that still reaches
  a log, an error message, the environment, or an LLM context.

Out of scope:

- Findings that need a compromised host: `.lnd` files are plain text by design
  and the index is local. `@baul` is not an HSM (see `docs/lnd/es/SPEC.lnd`).
- Missing hardening headers on a static demo page.
- Denial of service through a deliberately gigantic file unless it also
  corrupts data or bypasses a gate.
- Reports produced only by a scanner without a working reproduction.

## Supported versions

| Version | Supported |
|---|---|
| `main` (v0.6.x-dev) | yes |
| anything older | no |

## Safe harbour

We will not pursue legal action for good-faith research that respects the
scope above, does not access other people's data, does not degrade the service
for others, and gives us a reasonable window to fix before publishing.

## What is already in place

- Private vulnerability reporting enabled; advisories are published only after
  a fix.
- Secret scanning and push protection enabled; Dependabot alerts and security
  updates enabled; dependency updates are proposed by pull request with CI.
- `main` is protected: pull request + 1 approval + green CI (`validate`,
  `format`), linear history, no force-push, no branch deletion, stale reviews
  dismissed, conversations resolved. Direct pushes are reserved to the
  maintainer.
- CI runs on every push and pull request with read-only permissions
  (`contents: read`), so a PR cannot use the workflow token to write.
- P0 gate on ingest: a `.lnd` with any error-level diagnostic is rejected
  before it enters the index.
