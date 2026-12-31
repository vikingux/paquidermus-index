# 11 · Memory Defense: secretos y PII

**Problema**: antes de indexar te das cuenta de que en la carpeta hay claves,
DNI, correos o teléfonos. Si entran al índice, un agente los puede devolver en
una respuesta.

## Activarlo (viene apagado a propósito)

En `config.lnd`, dentro del `@config`:

```
memory_defense: redact
memory_defense_kinds: all
```

Dos modos:

| Modo | Qué hace |
|---|---|
| `redact` | sustituye el valor por una marca antes de indexar (el fichero original no se toca) |
| `block` | no indexa el bloque que contiene el secreto |

Cada **clase** de secreto se puede elegir (`memory_defense_kinds`): tokens y
claves, correos, teléfonos, IBAN, identificadores… `all` las activa todas.

## Qué NO hace

- **No cifra el fichero**. Si el `.lnd` tiene el secreto en claro, sigue
  estando en claro (eso es `@baul`: [13 · Baul](13-baul.md)).
- **No decide por ti los umbrales**: si un patrón es demasiado agresivo y
  redacta algo que no es un secreto, se quita esa clase, no se baja el listón
  global.
- **No es un antivirus ni un DLP de red**: es higiene del índice.

## Otro lado: los diagnósticos no hablan del valor

En el validador, `LND-SEC-005` dice **qué clave** tiene un valor con pinta de
secreto, nunca el valor. Y `LND-SEC-004` quita caracteres de control, de ancho
cero y bidireccionales (los que se usan para ocultar texto a un humano y no a
un parser). Un mensaje de error no debe filtrar el secreto que intentaba
proteger.

## Error típico

- **Activarlo después de indexar** y esperar que se limpie solo: hay que
  reindexar (`paquidermus scan --fresh`) para que el índice pase por el filtro.

**Antes**: [10 · Medido](10-medido.md). **Después**:
[12 · Integridad](12-integridad.md).
