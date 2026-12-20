# Política de Segurança

[English](SECURITY.md) · **Português**

## Escopo

Este documento cobre o `olhy-gateway`, o binário que fica entre a internet e os
seus serviços. O gateway é o principal ponto de exposição: tudo que ele aceita,
encaminha ou registra precisa ser tratado como fronteira de confiança.

## Reportar uma vulnerabilidade

Não abra issue pública. Use um dos canais privados:

1. Aba **Security** do repositório no GitHub → **Report a vulnerability**.
2. E-mail para `security@olhy.com.br` com o assunto
   `olhy-gateway: vulnerabilidade`.

Inclua versão/commit, configuração relevante (sem segredos), passos de
reprodução e impacto esperado. Confirmamos o recebimento e combinamos o prazo de
correção conforme a severidade. Pedimos que a divulgação seja coordenada.

## Modelo de ameaças

Ativos protegidos:

- **Credenciais de consumidores**: chaves de API, senhas de basic auth, segredos
  HMAC, chaves JWT.
- **Token administrativo**: dá controle total da configuração e do painel.
- **Configuração**: define rotas, upstreams e plugins; um erro aqui expõe
  serviços internos.
- **Tráfego**: headers de autenticação, cookies, corpos com dados pessoais.
- **Telemetria**: erros com caminho, headers e identificadores de requisição.

Fronteiras:

- Internet → listener de proxy (`proxy_listen`).
- Rede administrativa → listener do painel (`admin_listen`).
- Gateway → upstreams.
- Gateway → Redis (quando habilitado).

Adversários considerados: cliente anônimo na internet, cliente autenticado com
credencial de baixo privilégio, atacante com acesso à rede interna, e erro
operacional (configuração aplicada errada).

## Controles implementados

### Plano de controle

- Toda rota `/api/v1/*` e `/metrics` exige `Authorization: Bearer <token>`
  (exceto `/health`, `/ready` e `/api/v1/public/ui`).
- O token é comparado em tempo constante (`crypto/subtle`); tentativas inválidas
  são limitadas por IP para dificultar força bruta.
- Credenciais são fail-closed: `admin.token` legado, `admin.tokens` nomeados com
  papéis `viewer`/`operator`/`admin`, ou JWT OIDC (`admin.oidc`) com issuer,
  audience, JWKS e MFA opcional (`acr`/`amr`). `admin.allow_insecure` é rejeitado.
- `admin.require_approval` exige aprovação de outro principal para mudanças de
  configuração; versões aceitas ficam versionadas com ator/hash e permitem
  rollback. Ações administrativas são gravadas em diário encadeado por SHA-256
  (`admin-audit.jsonl`, `0600`) e expostas em `/api/v1/audit`.
- O console guarda o token apenas em `sessionStorage` da aba; o servidor nunca o
  devolve em `/api/v1/config` (campo vem vazio e `token_configured` indica se há
  segredo).
- Exportação de configuração (`/api/v1/config/export`) omite o token e a senha
  do Redis por padrão; `?secrets=1` é explícito e deve ser usado com cuidado.
- Ao aplicar uma configuração vinda do painel, o token administrativo e a senha
  do Redis são preservados quando o campo vem vazio, evitando bloqueio
  acidental.
- Respostas do painel enviam `Content-Security-Policy` restritiva
  (`default-src 'self'`, sem `unsafe-inline`), `X-Frame-Options: DENY`,
  `X-Content-Type-Options: nosniff`, `Referrer-Policy` e HSTS quando TLS.
- CORS do painel é fechado por padrão (`admin.cors_origins` vazio).
- O console é servido de assets embutidos, sem CDN e sem script de terceiros.

### Plano de dados

- Rotas `visibility: private` exigem um plugin de autenticação na própria rota,
  no serviço ou global. Configuração sem autenticação é recusada antes de entrar
  no ar.
- Plugins de autenticação: `key-auth`, `basic-auth`, `jwt` (HS/RS/ES e JWKS),
  `hmac-auth` (verificação e assinatura de saída) e `mtls-auth`.
- `hide_credentials` remove a credencial antes de encaminhar ao upstream.
- `hmac-auth` valida janela de tempo (`clock_skew`), assina o corpo quando
  configurado e usa comparação em tempo constante.
- `ip-acl` permite/nega por CIDR.
- Rate limit por IP, header ou consumidor, local ou via Redis; limite de
  concorrência e circuit breaker por rota.
- `response-redact` mascara, remove ou faz hash de campos do JSON de resposta.
- `response-encryption` entrega o corpo cifrado (RSA-OAEP + AES-256-GCM) para que
  só o cliente com a chave privada leia.
- `response-signature` permite ao cliente validar integridade da resposta.
- TLS opcional nos listeners com `min_version` configurável e mTLS de cliente via
  `client_ca`; verificação de TLS do upstream configurável por serviço.

### Segredos e arquivos

- Configuração persistida de forma atômica com permissão `0600`.
- Telemetria em arquivo `0600`, com rotação por tamanho.
- Headers sensíveis (`Authorization`, `Cookie`, `X-API-Key`, `X-Gateway-Signature`,
  etc.) são gravados como `[redacted]`; parâmetros de query sensíveis (`token`,
  `apikey`, `secret`, `password`, `signature`) são mascarados no caminho
  registrado.
- O token administrativo pode ser rotacionado pelo painel ou por
  `olhyctl token rotate`; o token anterior deixa de valer imediatamente.

### Disponibilidade

- Limite de corpo (`max_body_bytes`, `max_request_bytes`), de headers e de
  requisições em voo (`max_in_flight`).
- Timeouts de conexão, leitura e escrita por serviço.
- Retries limitados e nova escolha de alvo; circuit breaker para não insistir em
  alvo degradado.
- Health check ativo/passivo com ejeção de alvos.
- Aplicação de configuração em quente é transacional: se a nova configuração não
  compilar, a antiga continua atendendo.
- `SIGTERM`/`SIGINT` fazem shutdown gracioso com prazo configurável.

## Operação segura

1. **Rode o painel em rede privada.** `admin_listen` deve escutar em interface
   interna ou ser acessível só por VPN/bastion. Não exponha `:8001` na internet.
2. **Defina o token pelo ambiente** (`OLHY_ADMIN_TOKEN`), não no arquivo
   versionado. Use pelo menos 32 bytes aleatórios.
3. **Use tokens nomeados ou OIDC com MFA** no plano de controle e habilite
   `admin.require_approval` para mudanças em quatro olhos.
4. **Nunca commite** `config/gateway.yaml`, `.data/` ou a chave privada usada
   para descriptografar respostas.
5. **Configure `trusted_proxies`** apenas com as redes dos balanceadores. Fora
   delas, `X-Forwarded-For` é ignorado.
6. **Use TLS** no proxy e no painel em produção. Para mTLS de clientes, defina
   `client_ca` e a política de verificação.
7. **Prefira Redis** para rate limit e cache quando houver mais de uma réplica;
   sem Redis, os limites são por processo.
8. **Proteja o arquivo de configuração** com `0600` e o diretório com permissão
   restrita. Quem escreve nele controla o gateway.
9. **Trate a telemetria como dado sensível**: ela contém caminhos, IPs de cliente
   e headers (mesmo mascarados) e deve ter retenção limitada.
10. **Acompanhe `/metrics`** e os erros do painel; picos de 401/429/502 são sinal
    de ataque, configuração errada ou upstream degradado.

## Fora de escopo / limitações conhecidas

- Não há RBAC: um único token administrativo tem acesso total.
- Rate limit e cache locais não são compartilhados entre réplicas.
- HTTP/2 em texto claro (h2c) não é suportado; HTTP/2 apenas sobre TLS.
- A configuração é um arquivo, não um banco com histórico/auditoria de mudanças.
- Não há validação de assinatura de plugins de terceiros: os plugins são
  compilados no binário.

## Versões suportadas

O projeto ainda não tem releases públicas. Correções de segurança são aplicadas
na branch principal e divulgadas no changelog quando houver versionamento.
