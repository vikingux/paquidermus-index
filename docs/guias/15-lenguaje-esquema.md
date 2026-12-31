# 15 · Lenguajes y esquema

**Problema**: escribes documentos en español (o inglés, o chino) y quieres que
el motor los entienda igual, sin renombrar nada a mano.

## Tres léxicos, un solo formato

Los tipos de bloque y las claves existen en **es / en / zh-CN**. El mismo
documento se puede escribir con los nombres de tu idioma:

```lnd
@tarea construir-indice
estado: pendiente
encargado: yo
@@
```

```lnd
@task construir-indice
status: pending
owner: me
@@
```

Ambos son **el mismo bloque**: el parser los normaliza a un nombre canónico en
inglés (`task`), y además guarda el tipo crudo (`tarea`). Por eso
`--type tarea` y `--type task` funcionan igual.

Nota de estado: el léxico **zh-CN está provisional** (`review: pending-eval`) —
el validador lo reconoce pero todavía no se acepta como definitivo.

## Verlo en tu idioma

```bash
paquidermus query "…" --format lnd      # la salida como .lnd
paquidermus get ID --json               # props con el nombre crudo y el canónico
```

## El esquema es un dato

El esquema no está escondido en el código: es un `.lnd` que el propio motor lee
(`esquema/lnd-esquema.lnd` más los **packs** de dominio, como `logistics` y
`kit`). Un pack declara tipos, campos y valores cerrados:

```lnd
@type incoterm
name: incoterm
family: logistics
fields: code, place, shipment
facet: code
@@
```

Los packs llevan su propio **hash** (calculado con `HashPack` sobre el archivo
sin la línea `hash:`), y el motor no carga un pack cuyo hash no coincide:
el esquema no puede cambiarse a escondidas.

Se pueden añadir campos cerrados (`closed: first-word`), facetas (para
filtros `--facet`) y relaciones (`relation:`, `mode: lista|id`).

## Errores típicos

- **Dos bloques con el mismo id**: un `@type` y un `@field` con el mismo
  identificador son un **P0** (pasó de verdad en el pack `logistics`: los
  `@field` pasaron a `incoterm-valor` y `shipment-id`, sin cambiar `name:`).
- **Editar un pack y no recalcular su hash**: el motor deja de cargarlo
  (`LND-PACK-002`). Hay que recalcular el hash.
- **Mezclar idiomas en un mismo documento sin querer**: se permite, pero
  `fmt --canonical` existe para dejarlo todo en los nombres canónicos.

**Antes**: [14 · Deltas](14-deltas.md). **Después**:
[16 · Validador](16-validador.md).
