# Olhy Gateway — Threat Model (resumo operacional)

Este documento descreve o modelo de ameaças do `olhy-gateway` e separa o que
é controle implementado no código do que depende de infraestrutura, processo e
auditoria independente. Para uso em instituição financeira, o modelo deve ser
revisado pelo time de segurança e validado por pentest/auditoria externa.

## Ativos protegidos

- Credenciais de consumidores: API keys, senhas basic-auth, segredos HMAC,
  chaves JWT, certificados mTLS.
- Credenciais do plano de controle: tokens nomeados, token legado, tokens OIDC
  com papéis e claims de MFA.
- Configuração: rotas, serviços, upstreams, plugins e consumidores.
- Tráfego: headers de autenticação, cookies, corpos com dados pessoais/transacionais.
- Auditoria e telemetria: ações administrativas, erros, paths, IPs e request IDs.

## Fronteiras de confiança

1. Internet/cliente → listener do proxy (`proxy_listen`).
2. Rede administrativa → console/API de controle (`admin_listen`).
3. Gateway → upstreams (HTTP/HTTPS/mTLS).
4. Gateway → Redis (rate limit/cache compartilhados).
5. Gateway → provedor OIDC (JWKS) e arquivos de segredo/CRL/auditoria.

## Adversários considerados

- Cliente anônimo da internet (inclui abuso automatizado/DDoS na borda).
- Cliente autenticado de baixo privilégio tentando escalar ou acessar dados de outro consumidor.
- Atacante na rede interna / lateral movement.
- Operador com credencial de controle tentando ação não autorizada ou erro operacional.

## Controles implementados no código

### Plano de controle

- Autenticação fail-closed: `admin.token` legado, `admin.tokens` nomeados com
  papéis `viewer`/`operator`/`admin`, ou JWT OIDC (`admin.oidc`) com validação
  de issuer/audience/JWKS e exigência opcional de MFA (`acr`/`amr`).
- Autorização por papel por rota da API administrativa.
- Rate limit de falhas de autenticação por IP e contador Prometheus de falhas.
- Regra dos quatro olhos (`admin.require_approval`): propostas de configuração
  ficam pendentes e exigem aprovação de um principal diferente.
- Histórico versionado de configurações aceitas com ator, hash e rollback.
- Diário de auditoria encadeado por SHA-256 (`admin-audit.jsonl`, `0600`),
  com verificação de integridade via API.
- Exportação de segredos (`?secrets=1`) restrita ao papel `admin` e auditada.
- Console mantém token apenas em `sessionStorage`; CSP restritiva sem `unsafe-inline`.
- Segredos aceitam montagem por arquivo (`OLHY_ADMIN_TOKEN_FILE`,
  `OLHY_REDIS_PASSWORD_FILE`) e falham fechado se o arquivo não puder ser lido.
- `admin.allow_insecure` é rejeitado; não existe modo aberto.

### Plano de dados

- Rotas `private` exigem plugin de autenticação na rota/serviço/global.
- Auth: `key-auth`, `basic-auth`, `jwt` (HS/RS/ES/JWKS, revogação por `jti`),
  `hmac-auth` (com nonce e janela anti-replay), `mtls-auth`.
- Spoofing prevention: `X-Forwarded-For` resolvido apenas a partir de
  `trusted_proxies`; `Forwarded` e cadeia do cliente são descartados; headers
  de identidade de consumidor são limpos antes dos plugins.
- Controles de tráfego: `ip-acl`, `rate-limit` (local ou Redis atômico via
  EVAL), `concurrency-limit`, `circuit-breaker`, `cors`, `waf` (regras regex
  para path/query/header/user-agent), `request-validation` (subconjunto JSON Schema).
- Integridade/idempotência: `idempotency` por `Idempotency-Key` com replay de
  resposta e bloqueio de duplicata em voo; `response-signature`,
  `response-encryption` (RSA-OAEP-256 + AES-256-GCM), `response-redact`.
- Cache isolado por consumidor e por hash de `Authorization`/`Cookie`/`X-API-Key`.
- TLS de listeners com versão mínima configurável, mTLS opcional e checagem de
  CRL (`client_crl`) fail-closed para certificados revogados/CRL expirada.
- Limites de corpo, headers, timeouts, in-flight, circuit breaker e shutdown gracioso.

### Observabilidade

- Propagação W3C `traceparent` com geração de `trace_id`/`span_id`, correlação em
  logs/telemetria e header `X-Trace-Id`.
- Métricas Prometheus por rota/serviço/status/latência/bytes, erros de upstream,
  rate limit, circuit breaker, recargas de config e falhas de auth admin.
- Telemetria de erros com redaction de headers/query sensíveis, retenção
  configurável (`telemetry.retention_days`), rotação e arquivo `0600`.

### Supply chain e garantia

- CI: `gofmt`, `go vet`, `go test -race`, `govulncheck`, `gosec`, fuzzing curto
  em parser/router/redaction/JWT/plugins e geração de SBOM CycloneDX.
- Build FIPS 140-3 disponível via `make build-fips` (`GOFIPS140=latest`).
- Testes de unidade para store/control/histórico/rollback, audit hash-chain,
  health checks ativos, cliente Redis (AUTH/SELECT/EVAL), CRL de mTLS, RBAC,
  aprovação em quatro olhos, OIDC/MFA, plugins de validação/idempotência/WAF,
  nonce HMAC e propagação de trace.

## Riscos residuais e itens que dependem de infraestrutura/processo

- **WAF/DDoS/bot de borda**: o plugin `waf` é defesa em profundidade simples
  (regex); não substitui WAF gerenciado, proteção DDoS, rate limit de rede e
  bot management na borda/cloud.
- **KMS/HSM**: segredos em memória/arquivo `0600`/secret mount; rotação deve ser
  automatizada por KMS/HSM/Vault e integrada ao deploy. O binário FIPS usa o
  módulo criptográfico do Go; validação formal do ambiente é responsabilidade
  do operador.
- **Coordenação entre réplicas**: configuração/histórico/auditoria são locais
  por instância; o gateway não descobre Sentinel/Cluster Redis (aceita
  `redis://`/`rediss://` com ACL, use endpoint gerenciado/HA na frente). Em
  multi-réplica, use GitOps/volume compartilhado + reload coordenado e
  storage compartilhado para histórico/auditoria. Veja
  [`PRODUCTION-READINESS.md`](PRODUCTION-READINESS.md).
- **Auditoria imutável**: o diário é append-only com hash chain local; para
  conformidade, envie para SIEM/WORM com retenção e alerta de integridade.
- **Canary/chaos/SLO**: o gateway expõe métricas e trace IDs, mas rollout
  canário, testes de carga/caos, dashboards, alertas e SLOs pertencem à
  plataforma/observabilidade (Prometheus/Grafana/OpenTelemetry Collector).
- **Compliance**: PCI DSS, LGPD, normas do Bacen, ISO 27001/SOC 2 exigem
  pentest independente, threat model revisado, gestão de vulnerabilidades,
  resposta a incidentes, DPO/DPIA e evidências organizacionais — não são
  obtidos apenas por código.
- **Persistência de revogações JWT**: com `redis.url` configurado as revogações
  são compartilhadas entre réplicas em sorted set (`prefix:jwt:revoked`), com
  falha fechada por padrão no plugin JWT (`revocation_fail_open: false`). Sem
  Redis, o store é em memória por processo. Detalhes em
  [`PRODUCTION-READINESS.md`](PRODUCTION-READINESS.md).
