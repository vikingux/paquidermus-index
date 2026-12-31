# 14 · Deltas, outbox y reconciliación

**Problema**: dos sitios editan el mismo documento sin red, o un nodo envía
cambios por un canal que se corta. Hay que converger sin perder trabajo.

## El delta

Un delta es el cambio de **un bloque**, identificado por su id:

```
@delta id: …, parent_hash: …, autor: …, motivo: …, fecha: …, ucan: …
```

Campos que importan:

| Campo | Para qué |
|---|---|
| `ParentHash` | el hash del bloque **antes** del cambio: detecta ediciones concurrentes |
| `Autor`, `Motivo`, `FechaISO` | auditoría: quién, por qué y cuándo |
| firma UCAN | que el cambio lo hizo quien podía |

## El outbox (y su idempotencia)

Cuando no hay conectividad, el cambio se encola como `@tarea` en un
`outbox.lnd`. La cola es **idempotente**: `AppendOutboxLND` rechaza otra
entrada con el mismo `id` o la misma `idempotency_key`
(`ErrOutboxDuplicado`). Sin eso, un reintento tras un corte entregaba el mismo
delta dos veces. Test: `TestOutboxIdempotente`.

Campos de una entrada: `id`, `endpoint`, `transport` (nats, http…),
`idempotency_key`, `snapshot_hash`, `estado` (`pendiente` por defecto),
`reintentos_max` (5), `autor`, `motivo`.

## Converger: `delta reconcile`

```bash
lnd delta diff antes.lnd despues.lnd
lnd delta reconcile base.lnd local.lnd remoto.lnd --out resultado.lnd
```

Con tres versiones (la base común, la local y la remota) se obtiene un
resultado que conserva los dos cambios cuando no chocan, y deja marcado el
conflicto cuando chocan. Es el clásico tres vías, con la diferencia de que
aquí cada bloque tiene id, así que no hay que alinear líneas.

## Error típico

- **Reintentar un envío sin `idempotency_key`**: si el consumidor no tiene
  clave, dos intentos son dos entregas. La clave se genera **antes** del primer
  intento, no después.
- **Reconciliar sin base**: con solo dos versiones no se sabe quién cambió qué;
  el resultado es un «elijo uno». Hace falta la base.

**Antes**: [13 · Baul](13-baul.md). **Después**: [15 · Lenguaje](15-lenguaje-esquema.md).
