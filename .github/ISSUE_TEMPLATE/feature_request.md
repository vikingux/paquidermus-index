---
name: Feature request
about: Propose a capability, a rule or an integration
labels: enhancement
---

## The problem

<!-- Not "add X": what is failing today because X does not exist? -->

## What it would look like

If it is a format change, write the block as it would appear in a `.lnd`:

```lnd
@note ejemplo
campo: valor
@@
```

## Cost and risk

- Does it need a new dependency, a new language, or a new service?
- Does it change an existing rule (and would that break frozen files)?
- Can a document trigger it (prompt-injection surface)?
