# Olhy Gateway

[English](README.md) · **Português**

**Site:** [gateway.olhy.com.br](https://gateway.olhy.com.br) — simulador de requisição, plugins e início rápido.

API Gateway em Go, open source (MIT), para qualquer time que precise colocar um
único binário no caminho do tráfego. Roteia por método, host, caminho, header e
prioridade, balanceia entre alvos com health check, aplica autenticação e limites
por rota e oferece um painel administrativo embutido com telemetria de erros.

Sem plataforma obrigatória: um binário, um arquivo de configuração e,
opcionalmente, Redis. Serve tanto para um projeto pessoal quanto para uma
plataforma com várias equipes e serviços.

> **Status:** pré-1.0, em desenvolvimento ativo. A configuração e a admin API
> podem mudar entre versões; não há compromisso de compatibilidade com formatos
> antigos. Contribuições são bem-vindas — veja [`CONTRIBUTING.pt-BR.md`](CONTRIBUTING.pt-BR.md).
>
> **Ambiente de produção/regulado:** leia [`PRODUCTION-READINESS.md`](PRODUCTION-READINESS.md)
> e [`THREAT-MODEL.md`](THREAT-MODEL.md) antes de expor o gateway. Eles listam o
> que está garantido no código e quais controles (WAF/DDoS de borda, KMS/HSM,
> SIEM/WORM, coordenação multi-réplica, pentest/compliance) precisam existir fora
> do binário.

A landing page fica em [`site/`](site/README.md) e é publicada no GitHub Pages
por [`.github/workflows/pages.yml`](.github/workflows/pages.yml) em
`https://olhy-services.github.io/olhy-gateway/`.

## Recursos

**Tráfego**
- Roteamento por método, host (com curinga), caminho (`/prefixo`, `=/exato`, `~regex`), headers e prioridade.
- `strip_path` e `preserve_host` por rota.
- Balanceamento `round_robin`, `weighted_round_robin`, `least_connections`, `random`, `consistent_hash` e `ip_hash`.
- Retries com nova escolha de alvo, timeouts de conexão/leitura e conexões keep-alive por serviço.
- Streaming de resposta e WebSocket.
- Health check ativo (HTTP periódico) e passivo (ejeção por falhas).
- Limite global de requisições em voo (`max_in_flight`) e limite de concorrência por rota.

**Segurança**
- Rotas marcadas como `private` exigem um plugin de autenticação; a configuração é recusada se não houver.
- `key-auth`, `basic-auth`, `jwt` (HS/RS/ES, JWKS), `hmac-auth` (verificação e assinatura de saída, com corpo assinado), `mtls-auth` e `ip-acl`.
- Comunicação de saída assinada com HMAC-SHA256 e janela de tempo.
- TLS nos listeners, TLS mútuo opcional (`client_ca`) e verificação de TLS do upstream.
- Cache por rota com TTL, em memória ou Redis.
- Anonimização configurável de campos do JSON de resposta (`mask`, `remove`, `hash`).
- Criptografia de resposta com chave pública RSA: o cliente descriptografa com a chave privada (envelope RSA-OAEP + AES-256-GCM).
- Assinatura de resposta com HMAC para o cliente validar integridade.

**Controle**
- Admin API REST com token Bearer comparado em tempo constante.
- Console web embutido (sem build, sem CDN) com login por token em `sessionStorage`.
- Criar, editar e excluir rotas, serviços e consumidores por diálogos guiados; a configuração inteira é validada e aplicada em quente.
- Sidebar recolhível (preferência salva localmente) e visão de topologia consumidores → rotas → serviços → upstreams → alvos.
- Sem diálogos nativos do navegador: confirmações e formulários usam o diálogo acessível do próprio painel.
- Troca de configuração em quente: a nova configuração só entra no ar se compilar; a antiga continua atendendo em caso de erro.
- Persistência atômica em YAML/JSON com permissão `0600` (pode ser desligada com `-persist=false`).
- CLI `olhyctl` para status, configuração, rotas, erros e rotação de token.
- Métricas Prometheus em `/metrics`.
- Telemetria de erros 4xx/5xx com ring buffer em memória e arquivo JSONL rotativo.
- Branding do painel (título, logotipo e cor de destaque) editável no console.

## Instalação

### Binários prontos

Baixe o arquivo do seu sistema/arquitetura na
[página de releases](https://github.com/olhy-services/olhy-gateway/releases),
confira contra `checksums.txt` e instale:

```bash
tar -xzf olhy-gateway_*_linux_amd64.tar.gz
sudo install -m 0755 olhy-gateway olhyctl /usr/local/bin/
olhy-gateway -version
```

Cada arquivo inclui SBOM (CycloneDX/SPDX) e checksum SHA-256. Os artefatos da
release têm atestação de proveniência do GitHub, verificável com
`gh attestation verify <arquivo> --repo olhy-services/olhy-gateway`.

### go install

```bash
go install github.com/olhy-services/olhy-gateway/cmd/gateway@latest
go install github.com/olhy-services/olhy-gateway/cmd/olhyctl@latest
```

### Imagem de container

```bash
docker run --rm \
  -p 8080:8080 -p 8001:8001 \
  -e OLHY_ADMIN_TOKEN="troque-este-token" \
  -v olhy-gateway-data:/data \
  ghcr.io/olhy-services/olhy-gateway:latest
```

As imagens são publicadas para `linux/amd64` e `linux/arm64`, com labels OCI,
atestação de SBOM e manifesto multi-arquitetura.

## Início rápido

Requisitos: Go 1.26+ (ou Docker).

```bash
cp config/gateway.example.yaml config/gateway.yaml
# ajuste o upstream em config/gateway.yaml (o exemplo aponta para 127.0.0.1:9000)

export OLHY_ADMIN_TOKEN="troque-este-token"
go run ./cmd/gateway -config config/gateway.yaml
```

- Proxy: `http://localhost:8080`
- Painel: `http://localhost:8001`
- Métricas: `http://localhost:8001/metrics` (exige token)

### Docker Compose

Sobe o gateway e um upstream de demonstração (`traefik/whoami`):

```bash
OLHY_ADMIN_TOKEN="troque-este-token" docker compose up --build
```

```bash
curl http://localhost:8080/public/
curl -H "X-API-Key: demo-key-change-me" http://localhost:8080/api/
```

O volume `gateway-data` guarda `gateway.yaml` e a telemetria. Na primeira subida o arquivo é semeado pela imagem.

### Build local

```bash
make build          # bin/olhy-gateway e bin/olhyctl
make test           # go test ./...
make check          # gofmt + go vet + testes
```

## Configuração

A configuração é um único documento YAML (ou JSON). A referência completa está em [`config/gateway.example.yaml`](config/gateway.example.yaml). O plugin `request-id` é injetado globalmente por padrão e pode ser sobrescrito por `plugins`.

```yaml
version: "1"

gateway:
  proxy_listen: ":8080"
  admin_listen: ":8001"
  max_body_bytes: 10485760
  max_request_bytes: 10485760
  max_in_flight: 4096
  trusted_proxies:
    - 10.0.0.0/8
  access_log: true

admin:
  # defina por OLHY_ADMIN_TOKEN / OLHY_ADMIN_TOKEN_FILE em produção
  audit_file: .data/admin-audit.jsonl
  require_approval: false

telemetry:
  enabled: true
  file: .data/telemetry.jsonl
  max_entries: 1000
  max_file_mb: 16
  capture_4xx: true
  retention_days: 30

upstreams:
  - name: orders
    algorithm: least_connections
    targets:
      - url: http://10.0.0.11:8080
      - url: http://10.0.0.12:8080
    health_checks:
      active:
        path: /health
        interval: 10s
        timeout: 2s

services:
  - name: orders-api
    upstream: orders
    retries: 2

routes:
  - name: orders
    service: orders-api
    paths: ["/orders"]
    methods: [GET, POST]
    strip_path: true
    visibility: private
    plugins:
      - name: key-auth
        config:
          key_names: [X-API-Key]
          hide_credentials: true
      - name: rate-limit
        config:
          limit: 120
          window: 1m
          key: consumer
```

### Variáveis de ambiente

| Variável | Efeito |
|---|---|
| `OLHY_CONFIG` | Caminho do arquivo de configuração (padrão `config/gateway.yaml`) |
| `OLHY_ADMIN_TOKEN` | Token administrativo; sobrepõe o valor do arquivo |
| `OLHY_PROXY_LISTEN` | Endereço do proxy |
| `OLHY_ADMIN_LISTEN` | Endereço do painel |
| `OLHY_REDIS_URL` | URL do Redis (rate limit/cache compartilhados) |
| `OLHY_PERSIST` | `false` desliga a persistência de mudanças feitas no painel |
| `OLHY_LOG_LEVEL` | `debug`, `info`, `warn`, `error` |
| `OLHY_LOG_FORMAT` | `json` (padrão) ou `text` |

O plano de controle é fail-closed e exige `admin.token`, `admin.tokens` (papéis `viewer`/`operator`/`admin`) ou `admin.oidc` (JWT com issuer/audience/JWKS e MFA opcional). `admin.allow_insecure` é rejeitado. Use `admin.require_approval: true` para mudanças em quatro olhos; as versões ficam versionadas com ator/hash e aceitam rollback. Ações administrativas vão para um diário encadeado (`/api/v1/audit`). Veja `THREAT-MODEL.md` para riscos residuais.

### Rotas públicas e privadas

`visibility: public` é o padrão. `visibility: private` obriga a presença de ao menos um plugin de autenticação (`key-auth`, `basic-auth`, `jwt`, `hmac-auth` ou `mtls-auth`) na rota, herdado do serviço/global ou declarado nela. Rotas privadas sem autenticação impedem a aplicação da configuração.

### Métodos aceitos

Use `methods` para restringir a rota. Sem `methods`, qualquer método é aceito pelo roteador (os plugins ainda podem recusar). Para CORS, inclua `OPTIONS` na rota ou trate o preflight em um serviço anterior.

## Plugins

Ordem de execução por prioridade (requisição) e a mesma ordem em sentido inverso para a resposta quando aplicável.

| Plugin | Principais campos |
|---|---|
| `request-id` | `header` |
| `ip-acl` | `allow`, `deny` (CIDRs) |
| `key-auth` | `key_names`, `query_param`, `hide_credentials` |
| `basic-auth` | `realm`, `hide_credentials` |
| `jwt` | `secret` ou `public_key` ou `jwks_url`, `algorithm`, `issuer`, `audience`, `require_exp`, `leeway` |
| `hmac-auth` | `mode` (`verify`, `sign`, `both`), `header`, `key_header`, `timestamp_header`, `clock_skew`, `sign_body`, `key_id`, `secret` |
| `mtls-auth` | `require_consumer`, `trust_forwarded_header` |
| `rate-limit` | `limit`, `window`, `key` (`ip`, `header`, `consumer`), `policy` (`local`, `redis`), `fail_open` |
| `concurrency-limit` | `limit`, `wait` |
| `circuit-breaker` | `failure_threshold`, `success_threshold`, `timeout`, `half_open_max`, `status_codes` |
| `cors` | `origins`, `methods`, `headers`, `expose_headers`, `credentials`, `max_age` |
| `cache` | `ttl`, `strategy` (`memory`, `redis`), `methods`, `status_codes`, `vary_headers`, `cache_control`, `cache_authorized` |
| `response-redact` | `fields` (`password`, `user.cpf`, `items[].token`), `mode` (`mask`, `remove`, `hash`), `replacement` |
| `response-encryption` | `public_key` (PEM RSA), `key_id`, `content_types`, `min_length` |
| `response-signature` | `secret`, `header`, `timestamp_header` |

Consumidores guardam credenciais:

```yaml
consumers:
  - username: app-mobile
    custom_id: app-001
    key_auth: ["chave-1"]
    basic_auth:
      - username: app
        password: segredo
    jwt:
      - key: issuer-1
        secret: segredo-hs256
    hmac:
      - key_id: billing-v1
        secret: segredo-hmac
    plugins:
      - name: rate-limit
        config: { limit: 300, window: 1m, key: consumer }
```

### Assinatura HMAC de saída

Com `hmac-auth` em `mode: sign`, o gateway assina a requisição para o upstream:

- `X-Gateway-Key-Id`: identificador da chave;
- `X-Gateway-Timestamp`: epoch em segundos;
- `X-Gateway-Signature`: `sha256=` + HMAC-SHA256 hexadecimal.

String canônica: `MÉTODO\nCAMINHO\nQUERY\nTIMESTAMP\nSHA256(corpo)`. O caminho é o da requisição recebida pelo gateway (antes de `strip_path`). Com `sign_body: true` o corpo é lido e assinado.

### Criptografia de resposta

`response-encryption` gera uma chave AES-256 por resposta, criptografa o corpo em GCM e encripta a chave AES com RSA-OAEP usando a chave pública configurada. O cliente recebe um envelope JSON:

```json
{
  "alg": "RSA-OAEP-256+A256GCM",
  "key_id": "cliente-1",
  "encrypted_key": "base64",
  "iv": "base64",
  "data": "base64"
}
```

O cliente descriptografa `encrypted_key` com a chave privada RSA e `data` com AES-256-GCM usando `iv`. Guarde a chave privada no cliente, nunca no gateway.

## Painel administrativo

Abra `http://localhost:8001`, informe o token e use as seções: visão geral, rotas, serviços, upstreams, consumidores, plugins, erros, topologia, configuração e aparência.

- O token fica apenas em `sessionStorage` da aba; não é gravado pelo servidor.
- **Rotas**, **Serviços** e **Consumidores** têm ações de criar, editar e excluir. Cada formulário valida os campos antes de salvar e aplica a configuração inteira por `PUT /api/v1/config`; se não compilar, o gateway rejeita a mudança e continua atendendo com a configuração anterior.
- Os segredos do consumidor são somente escrita no formulário: usuários e key IDs aparecem, mas senha/JWT/HMAC ficam em branco e são mantidos quando o campo é salvo sem alteração.
- **Topologia** desenha o caminho real da requisição. Arraste os nós para reorganizar, use a roda ou os botões +/− para zoom, `Ajustar` para enquadrar e abra a lista em texto para a versão acessível. Em telas estreitas a lista já abre por padrão.
- A sidebar recolhe para ícones; a escolha fica no `localStorage`.
- A configuração é editada como YAML, validada e aplicada em quente. O token administrativo e a senha do Redis são preservados quando o campo vai vazio.
- A seção **Erros** mostra as capturas de telemetria com status, rota, alvo, request id e headers sensíveis mascarados.
- **Aparência** altera título, logotipo e cor de destaque do console (a cor é aplicada como variável CSS).
- A troca de token invalida o token anterior imediatamente; o novo valor aparece uma única vez.
- Sem `window.alert`, `confirm` ou `prompt`: confirmações e formulários usam o `<dialog>` do painel, com foco preso e suporte a ESC.

### API administrativa

Todas as rotas abaixo exigem `Authorization: Bearer <token>` (exceto `/health`, `/ready` e `/api/v1/public/ui`).

| Método | Caminho | Descrição |
|---|---|---|
| GET | `/health` | liveness sem autenticação |
| GET | `/ready` | readiness com build atual |
| GET | `/metrics` | métricas Prometheus |
| GET | `/api/v1/overview` | resumo com contadores |
| GET | `/api/v1/status` | estado do controle |
| GET | `/api/v1/config` | configuração atual (segredos mascarados) |
| PUT/POST | `/api/v1/config` | valida, aplica e persiste |
| POST | `/api/v1/config/validate` | valida sem aplicar |
| POST | `/api/v1/config/reload` | recarrega o arquivo do disco |
| GET | `/api/v1/config/export` | exporta YAML (`?secrets=1` inclui segredos) |
| GET | `/api/v1/routes` | rotas e plugins efetivos |
| GET | `/api/v1/services` | serviços e alvos |
| GET | `/api/v1/upstreams` | upstreams, alvos e health checks |
| GET | `/api/v1/consumers` | consumidores (sem credenciais) |
| GET | `/api/v1/plugins` | plugins disponíveis e em uso |
| GET | `/api/v1/telemetry/errors` | lista com `q`, `status`, `route`, `level`, `since`, `limit` |
| GET | `/api/v1/telemetry/errors/{id}` | detalhe de um erro |
| DELETE | `/api/v1/telemetry/errors` | limpa a telemetria |
| GET | `/api/v1/telemetry/summary` | agregados |
| POST | `/api/v1/ui` | título, logotipo e cor |
| POST | `/api/v1/admin/token/rotate` | gera novo token |

### CLI

```bash
export OLHY_ADMIN_URL="http://127.0.0.1:8001"
export OLHY_ADMIN_TOKEN="..."

olhyctl status
olhyctl routes
olhyctl upstreams
olhyctl errors -status 502 -limit 20
olhyctl config get > backup.yaml
olhyctl config validate -f gateway.yaml
olhyctl config apply -f gateway.yaml
olhyctl config reload
olhyctl ui -title "Gateway Olhy" -logo OLHY -accent "#1d4ed8"
olhyctl token rotate
```

## Operação

- `SIGINT`/`SIGTERM`: shutdown gracioso respeitando `gateway.shutdown_timeout`.
- `SIGHUP`: recarrega o arquivo de configuração do disco.
- Mudanças em `proxy_listen`, `admin_listen` ou TLS são aplicadas apenas após reinício; o painel avisa.
- A configuração aplicada em quente nunca derruba requisições em andamento: cada snapshot tem contagem de referências e só libera conexões/health checks quando o último request termina.
- Sem Redis, rate limit e cache são locais ao processo. Com múltiplas réplicas, use `redis.url` e `policy: redis`.

Próximos passos (teste de carga publicado, configuração distribuída entre réplicas, tracing) estão em [docs/ROADMAP.md](docs/ROADMAP.md).

## Telemetria

Erros 4xx (opcional) e 5xx são gravados em memória (máximo `max_entries`) e em JSONL com rotação por tamanho (`max_file_mb`). O arquivo é `0600`. Headers como `Authorization`, `Cookie` e `X-API-Key` são substituídos por `[redacted]`. Query strings com `token`, `apikey`, `secret`, `password` e `signature` são mascaradas no caminho registrado.

## Comparação com Kong

| Aspecto | Olhy Gateway | Kong |
|---|---|---|
| Linguagem | Go, binário único | Lua/OpenResty |
| Configuração | arquivo YAML/JSON + admin API | banco ou declarativa (decK) |
| Plugins | embutidos, sem runtime externo | ecossistema grande, plugins Lua/Go |
| Painel | console embutido em português | Kong Manager (Enterprise) ou externo |
| Dependências | nenhuma obrigatória; Redis opcional | PostgreSQL/Redis/conforme uso |
| Extensibilidade | interface Go compilada no binário | plugins carregados em runtime |

O objetivo não é compatibilidade com o formato do Kong, e sim entregar o caminho
crítico de um gateway com menos peças móveis e operação simples.

## Estrutura

```
cmd/gateway          binário principal
cmd/olhyctl          CLI administrativa
internal/config      modelo, defaults e validação
internal/router      correspondência de rotas
internal/balancer    algoritmos e saúde passiva
internal/health      health checks ativos
internal/plugin      contrato, cadeia, consumidores e helpers
internal/plugins     implementações dos plugins
internal/runtime     compilação da config e troca de snapshots
internal/proxy       data plane HTTP
internal/telemetry   captura e persistência de erros
internal/admin       API e console embutido
internal/control     aplicação/validação/persistência
internal/server      listeners, TLS e shutdown
internal/{cache,redis,ratelimit,jwt,metrics,store,logging,version}
config/              exemplos de configuração
```

## Desenvolvimento

```bash
gofmt -w .
go vet ./...
go test ./...
go test -race ./...
```

Testes de integração cobrem proxy, autenticação por chave, rate limit, cache, redaction, HMAC, telemetria, admin API, rotação de token e troca de configuração.

### Release

Releases são criadas a partir de uma tag semântica e construídas pelo GoReleaser
na CI:

```bash
make release-check          # valida .goreleaser.yaml
make snapshot               # build local em dist/ (sem publicar)
git tag -a v0.1.1 -m "v0.1.1"
git push origin v0.1.1
```

O workflow de release gera binários Linux, macOS e Windows para `amd64` e
`arm64`, publica checksums e SBOMs e envia a imagem multi-arquitetura para
`ghcr.io/olhy-services/olhy-gateway`.

## Contribuindo

O projeto é aberto a qualquer pessoa: issues com bug ou proposta, pull request
com correção, plugin novo ou melhoria de documentação. Antes de abrir um PR:

```bash
make check     # gofmt + go vet + go test
make test-race # quando mexer em concorrência
```

Mantenha o estilo do código existente, escreva teste para o comportamento novo e
não inclua segredo real em configuração, teste ou exemplo. Mudanças de contrato
(configuração, admin API, headers de plugin) precisam atualizar o README e
`config/gateway.example.yaml` na mesma tarefa.

Para vulnerabilidades, siga o [`SECURITY.pt-BR.md`](SECURITY.pt-BR.md) — não abra issue
pública. Este projeto segue o [`CODE_OF_CONDUCT.md`](CODE_OF_CONDUCT.md).

## Segurança

Leia [`SECURITY.pt-BR.md`](SECURITY.pt-BR.md). Em resumo: rode o painel em rede privada ou atrás de mTLS, use token forte, mantenha o arquivo de configuração em `0600`, configure `trusted_proxies` apenas com redes confiáveis e nunca commite `config/gateway.yaml`.

## Licença

MIT. Veja [`LICENSE`](LICENSE).
