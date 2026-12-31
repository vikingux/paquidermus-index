# 06 · Recuperación en 4 carriles (recall y RRF)

**Problema**: una sola consulta a veces no encuentra lo que hace falta. Hay
cuatro formas de mirar, y se pueden pedir juntas.

## Los cuatro carriles

| Carril | Qué usa | Encuentra |
|---|---|---|
| `bm25` | FTS5, tokenizador unicode61 sin diacríticos | el dato exacto con sus palabras |
| `vector` | embeddings locales (si están) | el sentido, aunque uses otras palabras |
| `graph` | relaciones del `.lnd` | lo que está conectado con lo encontrado |
| `temporal` | fechas del bloque | lo que pasó alrededor de una fecha |

```bash
paquidermus recall "¿qué plazos hay?" --lanes bm25,vector,graph,temporal
paquidermus recall "¿qué plazos hay?" --lanes bm25 --max 20 --max-tokens 2000
```

## Cómo se funden: RRF

Reciprocal Rank Fusion con `k = 60`: cada carril aporta `1/(k + posición)` y se
suma. Dos detalles que parecen menores y no lo son:

- **Aritmética exacta** (`big.Rat`), no `float64`: la puntuación es una suma de
  fracciones y se compara como fracción. Con float, dos bloques con los mismos
  rangos en distinto orden podían salir intercambiados por redondeo.
- **Empate roto por clave**, siempre: el orden es determinista.

Test: `TestRRF` y `TestRRFExacto`.

## La consulta se normaliza antes de buscar

El índice guarda los términos sin diacríticos (`remove_diacritics 2`), así que
la consulta se normaliza antes de partirla en términos. Si no, una tilde
descompuesta (NFD, típica de PDFs viejos) no es `IsLetter`: parte la palabra en
dos y la consulta degrada de **AND a OR** sin avisar, con resultados peores sin
decir nada. Test: `TestFtsQueryNFD`.

## Cuándo cada carril

- **Solo palabras exactas** → `--lanes bm25` (lo más rápido y determinista).
- **Pregunta en lenguaje natural** → `bm25,vector` si hay vectores del modelo
  configurado.
- **Un dato que está en un bloque vecino** → añade `graph`.
- **Lo que pasó en una fecha** → añade `temporal`.

## Lo que está medido

En LoCoMo (recuperación pura, sin LLM): BM25 **82,0 %** Recall@5 por sesión;
el híbrido con e5-small **79,1 %** — baja, porque un vector de 384d por sesión
entera la aplasta. Con ventanas de 4 turnos y solape 2, el turno exacto sube al
**74,7 %** con 4,3× menos texto.

**Un reranker cross-encoder se probó y no se adoptó**: bajó el recall (70 %→50 %
en la misma muestra) a 28-70× más latencia. El detalle está en
`Paquidermus-Full/HOJA-DE-RUTA-LOCOMO.lnd`.

**Antes**: [05 · Cambios](05-cambios.md). **Después**:
[07 · Servidor](07-servidor.md).
