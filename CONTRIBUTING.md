# Cómo contribuir a Paquidermus

Gracias por aportar. La regla de oro: **lo que no se puede reproducir, no se
acepta**; y nada de lo que entra toca un umbral o un baseline sin decir por qué.

## Antes de abrir un PR

- Un problema concreto, con el `.lnd` que lo demuestra y el comando tal cual.
  Sin reproducción, no hay PR.
- Si ya existe un issue, el PR lo cita (`Fixes #123`).
- **Si es un fallo de seguridad, no abras un issue ni un PR público**: usa la
  pestaña **Security** → **Report a vulnerability**. Ver
  [SECURITY.md](SECURITY.md). El aviso se publica cuando ya hay arreglo.

## Lo que se espera de un PR

1. **Rama** derivada de `main`. Historial lineal: sin merge de `main` al revés.
2. **Un cambio por PR.** Un renombrado y una regla nueva, en dos PRs.
3. **Pruebas.** Un test que falle antes del cambio y pase después (o el nombre
   de la prueba que ya cubre el caso).
4. **Formato.** Si tocas el formato o una regla:
   `python3 ../lnd-format/tools/lnd_check_v12.py --estricto-nuevo` sobre los
   `.lnd` que toques, y `go test ./...` en verde.
5. **Umbrales y baselines.** No se editan para pasar el lint. Si una regla
   molesta, se cambia en un `@decision` con la opción elegida y el criterio
   para reabrirla.
6. **Dependencias.** Se justifican en el PR: qué resuelve y por qué no se puede
   hacer con la librería estándar. Nada de licencias pagas.

## Lo que no se acepta

- Reescrituras masivas de estilo sin motivación.
- Un cambio que quite un error del validador para "arreglar" un documento: la
  regla es la regla; el documento es lo que se corrige.
- PRs que solo tocan el CI o el README con más de 50 % de contenido generado
  sin revisar. Un PR es una promesa de mantenimiento.
- Commits con secretos, tokens, rutas internas de un servidor, IP privadas.

## El CI que se ejecuta

`ci.yml` corre `go build ./...`, `go test ./internal/lnd ./internal/indice` y
el validador con trinquete. `main` está protegido: PR + 1 aprobación + CI en
verde, historial lineal, sin force-push y sin borrar ramas. Las revisiones
obsoletas se descartan solas.

## Licencia

Al contribuir aceptas que tu aportación se publique con la licencia del repo
(Apache-2.0) y que se te acredite en el historial del PR.
