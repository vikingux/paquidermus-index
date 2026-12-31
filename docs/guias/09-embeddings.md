# 09 · Embeddings y modo híbrido

**Problema**: quieres que la búsqueda entienda sinónimos y preguntas en
lenguaje natural, pero sin depender de una API de pago.

## Ponerlos (local y gratis)

```bash
# TEI con un modelo libre (MIT) en 127.0.0.1:8099
docker run -d --name tei-pq -p 127.0.0.1:8099:80 \
  -v "$HOME/.cache/huggingface":/data \
  ghcr.io/huggingface/text-embeddings-inference:cpu-1.9.3 \
  --model-id intfloat/multilingual-e5-small --dtype float32
```

En `.paquidermus/config.lnd`, **dentro del bloque `@config`**:

```
embeddings: yes
embeddings_url: http://127.0.0.1:8099/v1
embeddings_model: intfloat/multilingual-e5-small
```

```bash
paquidermus embed                # incremental: solo lo nuevo o cambiado
paquidermus embed --regenerate   # todo de nuevo (cambio de modelo o de URL)
```

Y ya está: `query` usa híbrido por defecto si hay vectores. `query --keyword`
lo salta.

## La identidad del vector incluye la URL

`emb_modelo` se guarda como `modelo@url`. Cambiar la URL (o el modelo, o la
dimensión) **no** reutiliza los vectores: pq te lo dice y pide
`embed --regenerate`. Es a propósito: dos URLs sirven modelos distintos aunque
se llamen igual.

## Coste y límites

```bash
paquidermus usage --since 2026-12-01 --json
```

Saca peticiones, entradas y tokens por día y por proveedor. Con TEI local es
0 €, pero el contador dice cuánto trabajo se ha hecho.

Claves útiles: `embeddings_batch` (8 por defecto), `embeddings_timeout`,
`embeddings_max_chars` (2000), `embeddings_concurrency`, `embeddings_rate`, y
`embeddings_fallback` (servidor de respaldo del **mismo** modelo).

## Cuándo ayuda y cuándo no

Medido en LoCoMo (identificación pura, 1982 preguntas):

| Modo | Recall@5 |
|---|---|
| `--keyword` (BM25) | **82,0 %** |
| híbrido (BM25 + e5-small 384d) | 79,1 % |

**El híbrido baja**, y se explica: el bloque de sesión es larguísimo y un solo
vector de 384d lo aplasta. Con bloques del tamaño correcto (ventanas de 4
turnos) el vector tiene algo que promediar; ahí sí es donde se espera que
ayude.

Regla práctica: si tus bloques son bloques de trabajo (una tarea, una decisión,
un párrafo), el híbrido ayuda. Si son documentos enteros, `--keyword` es más
fiable y más rápido.

## Errores típicos

- **Poner las claves fuera del `@config`**: se ignoran (con un aviso).
- **Cambiar `embeddings_url` y no regenerar**: no busca; avisa.
- **Usar otro modelo con la misma dimensión**: no lo detecta por la forma, pero
  sí por `emb_modelo` (`modelo@url`).

**Antes**: [08 · Ingesta](08-ingesta.md). **Después**: [10 · Medido](10-medido.md).
