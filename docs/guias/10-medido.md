# 10 · Memoria: qué mide y cómo se compara

**Problema**: quieres saber si esto es bueno, sin que nadie te venda una tabla
que no se puede comparar.

## Qué se mide, exactamente

**Recuperación**, no respuesta. Paquidermus no genera: devuelve los bloques con
su cita. La pregunta que contesta el benchmark es:

> ¿El bloque que hace falta está en el top-k de lo que se le entrega al agente?

## LoCoMo: los números propios

Dataset público ([snap-research/locomo](https://github.com/snap-research/locomo),
`locomo10.json`): 10 conversaciones largas, **272 sesiones**, 1 982 preguntas
con su `evidence` (sesión y turno). Convertido a `.lnd` con el validador
limpio (0 errores).

| Granularidad | Bloques | Recall@5 | Recall@10 | Recall@20 | Latencia |
|---|---|---|---|---|---|
| sesión | 272 | **82,0 %** | 87,2 % | 91,2 % | 37 ms |
| ventana 4 turnos, solape 2 | 2 739 | **74,7 %** (turno exacto) | — | — | 28 ms |
| turno | 5 882 | 50,0 % | — | — | 69 ms |
| híbrido (e5-small) | 272 | 79,1 % | — | — | 91 ms |
| azar (5 de 272) | — | 1,8 % | 3,7 % | — | — |

Lee **5 de 272 bloques (1,8 % del corpus)**. El techo @20 (91,2 %) marca
cuánto se puede ganar con un buen reordenado — y el reranker, probado, lo
bajó: **medido y no adoptado**.

## Por qué NO se compara con Mem0 o Zep

Mem0 (~92,5 %), Zep (~94,7 %) y agentmemory (89,5 %) publican **precisión de
respuesta** medida por un **LLM juez** sobre un texto generado. Son sistemas de
memoria-QA: extraen hechos con un LLM y responden. Paquidermus **no responde**.
Ponerlas en la misma tabla sería mentir por presentación.

Lo que sí se puede comparar: azar (1,8 %) y un BM25 ingenuo (79,9 %). Contra
esos, la diferencia es la del sistema completo: filtros, campos, multilingüe,
citas.

## Reproducirlo

```bash
go build -o /tmp/locomobench ./bench/locomobench
/tmp/locomobench convertir locomo10.json /tmp/locomo10.lnd
/tmp/locomobench ventanas  locomo10.json /tmp/ventanas.lnd -ventana 4 -solape 2
paquidermus -C /tmp/locomo-ws init . && paquidermus -C /tmp/locomo-ws embed
/tmp/locomobench medir     locomo10.json /tmp/locomo-ws -k 5
/tmp/locomobench coste     locomo10.json /tmp/locomo-ws -k 5   # coste en texto
```

Todo en `bench/`, con `RESULTADOS-LOCOMO.lnd` al lado.

**Antes**: [09 · Embeddings](09-embeddings.md). **Después**:
[11 · Memory Defense](11-memory-defense.md).
