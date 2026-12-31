# 13 · `@baul`: bloques cifrados y agilidad criptográfica

**Problema**: hay datos que no deben verse en claro ni en el índice ni en el
repositorio, pero el documento tiene que seguir siendo legible y verificable.

## Qué es un `@baul`

Un bloque cuyo cuerpo va cifrado (age / X25519), con un identificador y una
política explícita:

```lnd
@baul secreto
handle: vault://prod/api-key
politica: solo-operaciones
recipient: age1…
@@
```

El **handel** dice de dónde sale el secreto; el `recipient` a quién se cifra. La
clave nunca vive en el `.lnd`.

## Agilidad: no quedarse en un algoritmo

Desde las fases 2-4 del plan, el `@baul` lleva:

| Campo | Para qué |
|---|---|
| `perfil_cripto` | `age-x25519-v1` o `age-hybrid-x25519mlkem-v1` (pos-cuántico) |
| `kid` | el identificador de la clave, para poder rotar |
| `rot_epoch` | la época de rotación: cuándo se cambió la clave |
| `aad_binding` | ata los metadatos (que no se puedan cambiar sin romper el cifrado) |

Diagnósticos:

| Código | Qué detecta |
|---|---|
| `LND-BAUL-006` | `kid` sin `perfil_cripto`: no se puede saber con qué algoritmo se verificó |
| `LND-BAUL-007` | híbrido sin época de rotación (aviso) |
| `LND-BAUL-008` | **downgrade**: el perfil dice híbrido y el AAD no lo ata |

Un documento no puede «rebajarse» de híbrido a clásico sin que salte. Test:
`TestBaulAgilidadCriptografica`.

## Herramientas

```bash
lnd baul seal --id ID --handle vault://… --politica "…" --recipient age1… --hmac-key keyfile
lnd baul verify --hmac-key keyfile archivo.lnd
```

`lnd render chat-cards` **redacta siempre** las cargas de `@baul` antes de
mandarlas a Slack o Teams. Un `@baul` no se filtra por un render.

## Lo que esto NO es

- **No es un HSM**: si el host está comprometido, el secreto está comprometido.
  El formato no pretende ser una cámara acorazada.
- **No es un cifrado del documento entero**: el resto del `.lnd` sigue en claro
  (y ese es el punto: el documento se lee).

## Errores típicos

- **Poner el cifrado con la clave en el propio `.lnd`**: la clave va por
  fichero o gestor, nunca en el texto.
- **Rotar la clave sin `rot_epoch`**: el aviso `LND-BAUL-007` te lo dice; con
  un híbrido hay que ponerla.

**Antes**: [12 · Integridad](12-integridad.md). **Después**:
[14 · Deltas](14-deltas.md).
