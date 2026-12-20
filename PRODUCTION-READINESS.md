# Produção / ambiente regulado — guia de prontidão e itens externos

Este guia é para quem vai operar o `olhy-gateway` em produção, especialmente em
ambientes com exigências regulatórias (bancos/fintechs). Ele lista o que já está
implementado no binário e o que **precisa** existir fora dele. O modelo de
ameaças detalhado fica em [`THREAT-MODEL.md`](THREAT-MODEL.md).

## 1. O que o gateway já cobre

### Plano de controle
- Autenticação fail-closed: `admin.token`, `admin.tokens` nomeados
  (`viewer`/`operator`/`admin`) ou `admin.oidc` (JWT/issuer/audience/JWKS com
  `require_mfa` via `acr`/`amr`). `admin.allow_insecure` é rejeitado.
- RBAC por rota da API admin e rate limit de tentativas falhas por IP.
- Aprovação em quatro olhos (`admin.require_approval: true`) para configuração.
- Histórico versionado com rollback (`/api/v1/config/history`,
  `/api/v1/config/rollback/{id}`).
- Diário de auditoria encadeado por SHA-256 (`admin.audit_file` /
  `OLHY_ADMIN_AUDIT_FILE`), verificado em `/api/v1/audit`.
- Segredos por secret mount: `OLHY_ADMIN_TOKEN_FILE`,
  `OLHY_REDIS_PASSWORD_FILE` (falha fechada se o arquivo não puder ser lido).

### Plano de dados
- Autenticação: `key-auth`, `basic-auth`, `jwt` (JWKS, `require_jti`, revogação
  por `jti` local e **compartilhada via Redis** quando `redis.url` está
  configurado), `hmac-auth` (nonce anti-replay; `require_nonce` padrão `true`),
  `mtls-auth` (com `trust_forwarded_header` só aceito de `trusted_proxies`).
- Controles: `ip-acl`, `waf` (regex em path/query/header/user-agent),
  `request-validation` (subconjunto JSON Schema), `idempotency`,
  `rate-limit` (local ou Redis atômico via EVAL), `concurrency-limit`,
  `circuit-breaker`, `cache` isolado por credencial/consumidor, `cors`.
- Integridade/resposta: `response-redact`, `response-signature`,
  `response-encryption` (RSA-OAEP-256 + AES-256-GCM).
- TLS com `min_version`, mTLS com `client_ca` e CRL fail-closed
  (`client_crl`).
- Limites de corpo/header, timeouts, in-flight, shutdown gracioso.

### Observabilidade e supply chain
- Métricas Prometheus em `/metrics` (protegido por credencial admin): requests,
  latência, bytes, erros de upstream, cache, rate limit, circuit breaker, recarga
  de config, falhas de auth admin. Exemplo de alertas em
  [`config/prometheus-alerts.example.yml`](config/prometheus-alerts.example.yml).
- Propagação W3C `traceparent`, `trace_id`/`span_id` em logs/telemetria e
  `X-Trace-Id` na resposta.
- Telemetria de erros com redaction, rotação e `telemetry.retention_days`.
- CI: `go vet`, `go test -race`, `govulncheck`, `gosec`, fuzzing curto e SBOM
  CycloneDX ([`.github/workflows/security.yml`](.github/workflows/security.yml)).
- Build FIPS 140-3 do Go: `make build-fips` (`GOFIPS140=latest`).

## 2. O que depende de infraestrutura ou processo (atenção!)

| Item | O que significa | O que fazer fora do gateway |
|---|---|---|
| **WAF/DDoS/bot na borda** | O plugin `waf` é regex simples; não segura volume, L7 bot ou abuso distribuído. | Colocar Cloudflare/AWS WAF+Shield/load balancer na frente; bloquear acesso direto ao proxy; definir rate limit de borda, geo/ASN, CAPTCHA/challenge. |
| **KMS/HSM e rotação gerenciada** | Segredos ficam em env/arquivo `0600` e memória; não há envelope encryption nem chaves em hardware. | Usar KMS/Vault/HSM para guardar segredos, gerar/enviar via secret mount (`*_FILE`) e rotacionar periodicamente; validar o binário/ambiente FIPS com segurança/auditoria. |
| **SLO, alertas, dashboards e canary/chaos** | O gateway expõe métricas e trace IDs, mas não decide SLO nem faz rollout/chaos. | Configurar Prometheus/Alertmanager/Grafana (alertas de exemplo em `config/prometheus-alerts.example.yml`), SLO/error budget, dashboards, deploy canário (peso no LB/serviço) e testes de caos (queda de Redis/upstream, kill de réplica). |
| **Coordenação de config entre réplicas** | Cada processo tem config/histórico/auditoria locais; `PUT /api/v1/config` altera só a instância que atendeu. | Usar GitOps/ConfigMap/volume compartilhado + `SIGHUP`/reload coordenado em todas as réplicas, ou automação que aplique e aprove em cada instância; centralizar histórico/auditoria em storage compartilhado. |
| **Revogações JWT compartilhadas** | Com Redis configurado, a revogação é compartilhada (chave `prefix:jwt:revoked`, sorted set com score de expiração). **Sem Redis**, fica só na memória da instância. | Em múltiplas réplicas, configurar `redis.url` (e TLS `rediss://`) ou usar tokens curtos. `jwt` tem `revocation_fail_open` (padrão `false`: se o Redis falhar, token com `jti` é rejeitado). |
| **Redis Sentinel/Cluster** | `redis.url` aceita `redis://`/`rediss://` com usuário/senha ACL; não há descoberta Sentinel/Cluster no cliente. | Usar endpoint gerenciado com proxy/roteamento único (ex.: ElastiCache Serverless/proxy, Redis Cloud endpoint) ou DNS/HA na frente; não expor Redis sem TLS/ACL. |
| **OCSP** | CRL já é verificada (`client_crl`); OCSP online não está implementado. | Fazer validação OCSP/stapling no load balancer/terminador TLS ou implementar responder OCSP como próximo passo; manter CRL atualizada (CRL expirada falha fechado). |
| **SIEM/WORM externo** | O hash chain local detecta adulteração, mas o arquivo pode ser apagado por quem tem acesso ao host. | Enviar `admin-audit.jsonl`, logs e telemetria para SIEM/storage WORM (ex.: S3 Object Lock) com retenção, segregação de acesso e alerta de quebra de cadeia/ausência de logs. |
| **Pentest e compliance formal** | Código e testes ajudam controles técnicos, mas não emitem certificação. | Pentest independente e recorrente, DAST, revisão de threat model, plano de resposta a incidentes/BCDR, gestão de vulnerabilidades/terceiros, DPIA/DPO (LGPD), evidências para PCI DSS, normas do Bacen, ISO 27001/SOC 2 conforme escopo. |

## 3. Configuração recomendada para ambiente exposto/regulado

```yaml
gateway:
  proxy_listen: ":8080"
  admin_listen: "127.0.0.1:8001"   # nunca expor o admin na internet
  proxy_tls:
    cert_file: /run/secrets/proxy.crt
    key_file: /run/secrets/proxy.key
    client_ca: /run/secrets/client-ca.crt
    client_crl: /run/secrets/client-ca.crl
    min_version: "1.3"
  trusted_proxies: []               # só IPs/CIDRs reais do LB/WAF
  max_body_bytes: 10485760
  max_request_bytes: 10485760
  max_in_flight: 4096

admin:
  # token via OLHY_ADMIN_TOKEN_FILE (secret montado)
  audit_file: /data/admin-audit.jsonl
  require_approval: true
  tokens:
    - name: alice
      role: operator
      token: "${OLHY_ALICE_TOKEN}"
    - name: bob
      role: admin
      token: "${OLHY_BOB_TOKEN}"
  # ou admin.oidc com issuer/audience/jwks_url e require_mfa: true

telemetry:
  enabled: true
  file: /data/telemetry.jsonl
  retention_days: 30

redis:
  url: "rediss://redis.internal:6379/0"
  prefix: "olhy-gateway"

plugins:
  - name: waf
    config:
      rules:
        - name: traversal
          target: path
          pattern: '\\.\\./'
        - name: sqli
          target: query
          pattern: '(?i)(union.*select|sleep\\(|benchmark\\()'
```

Plugins por rota recomendados em rotas de pagamento/transferência:
`key-auth`/`jwt` (com `require_jti: true`), `rate-limit`, `idempotency`,
`request-validation`, `response-redact`, `response-signature` e, quando aplicável,
`response-encryption`.

## 4. Checklist antes de go-live

- [ ] Admin em rede privada/VPN e com TLS (`admin_tls`); tokens nomeados ou OIDC+MFA; `require_approval: true`.
- [ ] `trusted_proxies` contém apenas o LB/WAF; proxy só acessível pela borda.
- [ ] TLS 1.3 no proxy; mTLS + CRL quando houver clientes certificados; OCSP/stapling decidido.
- [ ] WAF/DDoS/bot gerenciados na borda; rate limit de borda + gateway.
- [ ] Segredos em KMS/Vault montados via `*_FILE`; rotação definida; Redis com TLS/ACL.
- [ ] Redis configurado para rate limit/cache/revogações JWT compartilhados; plano para falha do Redis (`fail_open`/`revocation_fail_open` revisados).
- [ ] Config versionada em Git/GitOps; rollout coordenado entre réplicas; rollback testado.
- [ ] Métricas coletadas, alertas e SLOs ativos; trace IDs correlacionados em logs/APM.
- [ ] Auditoria enviada para SIEM/WORM; retenção e restore de config/audit testados.
- [ ] Pentest/DAST, revisão de threat model, gestão de vulnerabilidades, plano de incidentes/BCDR e evidências de compliance aprovados pelo time de segurança/auditoria.
