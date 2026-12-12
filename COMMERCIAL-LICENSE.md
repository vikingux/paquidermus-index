# Licencias de Paquidermus

**English summary.** Paquidermus is open source with two tiers. The `.lnd` format and schemas, the CLI, the MCP servers, the core engine and the examples are **Apache-2.0** (`LICENSE`). `memoria-server` (`deploy/memoria-server/`) is dual-licensed: **AGPL-3.0** (`LICENSE-AGPL-3.0`) or a **Commercial License**. You need the commercial license to embed the server in a closed-source product, to offer it as a hosted/SaaS service without publishing your changes, or to get offline Ed25519 production licenses, multi-tenant support and an SLA. To ask for one, open a GitHub Discussion or Issue in this repository or contact the maintainer at GitHub [@vikingux](https://github.com/vikingux).

## Modelo de dos niveles

| Nivel | Qué cubre | Licencia |
|---|---|---|
| **Base** | Formato `.lnd` y esquemas (`esquema/`), CLI (`cmd/paquidermus/`), MCP (stdio y HTTP), motor del índice (`internal/`), ejemplos (`ejemplos/`), documentación | **Apache-2.0** (`LICENSE`) |
| **Servidor** | `memoria-server` (`deploy/memoria-server/`) y despliegues del servidor como servicio alojado/SaaS o dentro de productos cerrados | **AGPL-3.0** (`LICENSE-AGPL-3.0`) **o** Licencia Comercial |

### Nivel base: Apache-2.0

Úsalo, modifícalo y distribúyelo, también en productos comerciales y cerrados. Solo conserva el aviso de copyright y la licencia (ver `NOTICE`). Esto incluye leer, escribir e indexar `.lnd`, usar el CLI y conectar agentes por MCP.

### Servidor: AGPL-3.0 o comercial

- **AGPL-3.0, gratis.** Puedes usar, auditar y modificar `memoria-server`. Si lo ofreces a terceros por red (SaaS) o lo distribuyes, debes publicar tu código modificado bajo AGPL-3.0.
- **Licencia Comercial.** Para empresas que no pueden o no quieren cumplir la AGPL: integrarlo en un producto cerrado, ofrecer un servicio alojado sin abrir sus cambios, o necesitar garantías:
  - licencias de producción offline firmadas con Ed25519 (se comprueban sin red; ver `docs/licenses.md`);
  - soporte multi-tenant (varios espacios de nombres con límites por licencia);
  - SLA y soporte directo.

Las licencias comerciales se emiten caso por caso, con cliente, vigencia y límites.

## Cómo pedir una licencia comercial

Abre una **Discussion** o un **Issue** en este repositorio (sin datos sensibles) o escribe al mantenedor por GitHub: [@vikingux](https://github.com/vikingux).

## Contribuciones

Al enviar una contribución aceptas que se publique bajo la licencia del directorio que modifica (Apache-2.0, o AGPL-3.0 y comercial en `deploy/memoria-server/`).

Este documento es un resumen práctico, no asesoría legal. Los textos que valen son `LICENSE` y `LICENSE-AGPL-3.0`.
