## What and why

<!-- One paragraph. Link the issue or the .lnd block that motivates it. -->

## Checklist

- [ ] `go build ./...` and `go test ./...` pass locally
- [ ] If it changes the format or a rule: `lnd_check_v12.py --estricto-nuevo` passes
- [ ] No new secret, token, key or internal host in code, tests or docs
- [ ] If it changes a rule or a threshold: WHY is written in a `@decision`, not just the value
- [ ] Tests added for the new behaviour (or the bug that was fixed)

## Security

- [ ] This PR does **not** contain a security fix that must stay private
      (if it does: say nothing here, use the Security tab → Report a vulnerability)
