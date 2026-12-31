# 05 · Qué cambió: changes y cursores

**Problema**: un agente ya leyó el proyecto; hoy quiere saber qué se movió
**sin releerlo entero**.

## El cursor

```bash
paquidermus changes                       # desde el último cursor
paquidermus changes --since CURSOR        # desde uno concreto
paquidermus changes --since 2026-12-31T00:00:00Z   # o desde una fecha RFC3339
```

Devuelve los eventos (altas, cambios, borrados) y el **cursor siguiente**. El
agente guarda el cursor y en la próxima visita pide solo lo nuevo. Es la
diferencia entre releer 117 000 tokens y leer 640.

## Quién cambió qué

```bash
paquidermus scan --git-blame             # guarda último commit, autor y fecha de cada bloque
paquidermus scan --git-blame --git-email # también el correo (opt-in)
```

Con eso, `get --json`, `changes` y MCP muestran la autoría por bloque. Fuera de
un repo git, avisa y sigue.

## Línea de tiempo de un bloque

```bash
paquidermus timeline ID                # eventos con fecha, en orden
paquidermus timeline ID --changes       # añade los eventos del índice
```

Útil en una entidad que tiene fechas propias (un envío con `etd`/`eta`, un
hito, una alerta): junta lo que el bloque dice con lo que apunta a él.

## Concurrencia y deltas

Para trabajo sin red o para varios nodos hay un mecanismo aparte:
[14 · Deltas y reconciliación](14-deltas.md). Aquí basta con saber que
`changes` es **de lectura**: no modifica nada.

## Errores típicos

- **No guardar el cursor**: el agente vuelve a pedir todo desde el principio y
  el ahorro desaparece.
- **Pasarle a `--since` algo que no es ni cursor ni RFC3339**: el cursor es la
  cadena que devolvió la llamada anterior; una fecha va en RFC3339
  (`2026-12-31T00:00:00Z`). `--as-of` es de `context`, no de `changes`.
- **Esperar autoría sin git**: el `git blame` es lo que la da; sin repo no
  hay autor.

**Antes**: [04 · Citas](04-citas.md). **Después**:
[06 · Recall 4 carriles](06-recall-4-carriles.md).
