# 12 · Integridad y firmas

**Problema**: alguien tocó un documento y quieres saber que no fue así, o
quieres poder decir «esto lo produje yo».

Tres niveles, de más flojo a más fuerte:

| Nivel | Mecanismo | Qué prueba |
|---|---|---|
| 1 | ancla `archivo#id@hash` | **si cambió** (no quién) |
| 2 | manifiesto + HMAC (`header_hmac_sha256`) | que quien emitió tenía la clave compartida |
| 3 | firma **Ed25519** | que lo firmó una clave pública concreta, sin compartir el secreto |

## Anclas (nivel 1)

Ya está en [04 · Citas](04-citas.md): `resolve` dice `ok` / `stale` /
`missing`. Barato y suficiente para que un agente no cite datos muertos.

## HMAC y Ed25519 (niveles 2 y 3)

```bash
lnd verify-header --hmac-key keyfile archivo.lnd
lnd verify-header --pub-key public.pem archivo.lnd
lnd sign --case ID --commit SHA --ed25519-key clave.pem -w archivo.lnd
```

`lnd sign` deja constancia de **caso** y **commit**; `lnd verify-header`
comprueba la cabecera de un documento ya firmado. Las claves **no se guardan en
el `.lnd`**: se pasan por fichero (o por gestor de secretos).

## Deltas auditables

Cada delta por bloque lleva **autor, motivo, fecha ISO y el hash previo**
(`ParentHash`) y su firma UCAN. `lnd delta diff` y `lnd delta reconcile`
trabajan sobre eso; ver [14 · Deltas](14-deltas.md). Es lo que permite
reconstruir quién cambió qué y por qué.

## Lo que no es

- **No es una cadena de bloques**: no hay red ni consenso. Es un registro
  verificable localmente.
- **No sustituye un control de acceso**: ver `@baul` y la proyección por perfil
  en `lnd project`.

## Error típico

- **Reguardar un `.lnd` con un editor y esperar que la firma siga**: tocar el
  fichero invalida el HMAC/la firma. Hay que volver a firmar (y la cita queda
  `stale`, que es lo correcto).

**Antes**: [11 · Memory Defense](11-memory-defense.md). **Después**:
[13 · Baul](13-baul.md).
