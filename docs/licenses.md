# Server licenses (offline, Ed25519)

Paquidermus is open source (Apache-2.0; `memoria-server` under AGPL-3.0 or a Commercial License, see `COMMERCIAL-LICENSE.md`). On top of that, `paquidermus serve` in a **licensed build** needs a signed production license. The check is offline: the server only needs the license file and the vendor public key compiled into the binary.

A build without `PQ_LICENSE_PUBKEY` is a development build: it warns and does not check licenses. That is the default when you build from source.

## License file

JSON, `paquidermus.license/1`:

```json
{
  "license": {"format": "paquidermus.license/1", "id": "acme-2027", "customer": "Acme",
              "issued": "2026-12-10", "expires": "2027-12-31",
              "features": ["server"], "limits": {"namespaces": 5}},
  "signature": "BASE64 Ed25519 signature of the compact JSON of «license»"
}
```

- `expires` is valid through the end of that day (UTC).
- `features` must include `server`.
- `limits.namespaces` (optional, 0 = no limit) is checked at start.
- Errors are explicit and stop the start: no license found, invalid signature (altered or issued for another build), expired, missing `server`, too many namespaces.

The server looks, in order, at `--license FILE`, env `PAQUIDERMUS_LICENSE` (the JSON itself), env `PAQUIDERMUS_LICENSE_FILE`, then `ROOT/license.json`.

## Licensed builds

Production licenses are issued by the maintainer under the Commercial License. A licensed build embeds the vendor **public** key (not a secret):

```sh
PQ_LICENSE_PUBKEY="BASE64_PUBLIC_KEY" VERSION=v0.5.1 tools/build.sh
docker build -f deploy/memoria-server/Dockerfile --build-arg PQ_LICENSE_PUBKEY="BASE64_PUBLIC_KEY" -t memoria-server:v0.5.1 .
```

`.gitignore` and `.dockerignore` exclude `*.key`, `vendor.pub` and `license.json`. Never commit a license file or a private key.
