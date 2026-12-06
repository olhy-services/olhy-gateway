# Olhy Gateway

Gateway de APIs modular no estilo Kong: um proxy HTTP no centro, rotas e serviços
como recursos de primeira classe, e plugins (auth, cache, logging, rate limit)
ligados por um plugin engine. Base atual em Fastify.

> **Status: esqueleto congelado.** Este repositório preserva o código do antigo
> `tiny-tunnel-api` (branch `developer`, commit `fb10784`, abril de 2026). Nada
> aqui está em produção: o plugin engine e o proxy são protótipos e a base
> precisa de reescrita antes de qualquer uso real. Não trate rotas, plugins ou
> formatos de configuração como contrato.

## Origem

- Extraído de `olhy-services/olhy-tiny-tunnel`, preservado na tag `archive/api-gateway`.
- O `olhy-tiny-tunnel` hoje é um broker de mensagens em Go. Gateway e broker são
  produtos separados e não compartilham código.

## O que existe hoje

| Caminho | Papel |
|---|---|
| `src/core/proxy/` | proxy HTTP (protótipo) |
| `src/core/plugin-engine/` | registro e ciclo de vida dos plugins |
| `src/modules/routes/`, `src/modules/services/` | rotas e upstreams |
| `src/modules/plugins/`, `src/modules/consumers/` | catálogo de plugins e consumidores |
| `src/plugins/auth/`, `cache/`, `logging/`, `rate-limit/` | plugins de exemplo |
| `src/public/` | console mínimo servido pelo próprio gateway |
| `prisma/schema.prisma` | modelo de dados (SQLite no desenvolvimento) |
| `docker-compose.yml` | gateway + Redis para desenvolvimento |

## Pendências conhecidas

- Três lockfiles conviventes (`package-lock.json`, `pnpm-lock.yaml`,
  `yarn.lock`): escolher um gerenciador ao retomar.
- `package.json` ainda se chama `tiny-tunnel`.
- Prisma com adapters de SQLite, PostgreSQL e libSQL ao mesmo tempo: decidir um.
- Proxy e plugin engine não têm testes.
- `docker-compose.yml` exige `JWT_SECRET` no ambiente (não há mais valor fixo).

## Próximo passo (recomendação, não decisão registrada)

Reescrever em Go, reaproveitando `auth`, `audit` e `/metrics` do broker, e definir
o contrato público (rotas, upstreams, plugins) antes de escrever código. Enquanto
isso, o projeto ativo é o [`olhy-tiny-tunnel`](https://github.com/olhy-services/olhy-tiny-tunnel).

## Licença

MIT — ver `LICENSE`.
