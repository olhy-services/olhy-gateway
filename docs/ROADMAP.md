# Roadmap — Olhy Gateway

Lista do que está planejado, em ordem. Nada aqui é promessa de data.

## Onde o gateway está

O gateway está mais perto de "projeto grande" que o Tiny Tunnel, porque **não
guarda estado**: escala colocando mais instâncias atrás de um balanceador. O
rate limit e o cache já têm modo Redis (`redis.url` com `policy: redis`) para
funcionar entre réplicas; sem Redis, ficam locais a cada processo.

As prioridades são as mesmas do Tiny Tunnel: **estabilidade, velocidade,
resiliência e confiabilidade** antes de recursos novos.

## Foco atual

| # | Avanço | O que resolve | Estado |
|---|---|---|---|
| 1 | Teste de carga publicado e reproduzível (requisições/s e latência p50/p99 por plugin, com e sem Redis) | saber o teto real de uma instância e o custo de cada plugin | próximo |
| 2 | Configuração distribuída entre instâncias | hoje cada nó lê o próprio arquivo e recebe `config apply`/`reload` separadamente; com várias réplicas, uma pode ficar com configuração diferente das outras | planejado |
| 3 | Métricas por rota em escala (cardinalidade controlada) e tracing (OpenTelemetry) | descobrir qual rota ou upstream está lento sem olhar log por log | planejado |
| 4 | Telemetria de erros compartilhada entre réplicas | hoje os erros ficam em memória e em JSONL de cada processo | em estudo |

### Critérios de pronto

- **1**: script no repositório que sobe gateway e upstream de teste e mede com e
  sem plugins; resultados com ambiente descrito em `docs/BENCHMARK.md`, refeitos a
  cada mudança no caminho do proxy.
- **2**: uma fonte de verdade para a configuração (Redis já usado pelo gateway,
  ou arquivo versionado com push para todas as réplicas); cada instância informa
  a versão aplicada em `/healthz` e no painel; aplicar em N réplicas é um comando.
- **3**: histogramas por rota com limite de rotas rastreadas; spans de entrada,
  plugins e upstream exportados por OTLP; desligados por padrão.

## Futuro distante

Registrado para não perder o rastro; não está em planejamento:

- **Anos de prova**: uso em produção de terceiros, testes de caos e relatos
  públicos. Empresa grande não adota gateway sem histórico.
- Plano de controle separado do plano de dados, com várias equipes publicando
  rotas com permissões por domínio.
- Descoberta de serviços (Kubernetes, Consul) no lugar de upstreams fixos.
- Plugins de terceiros carregados com isolamento (WASM).
