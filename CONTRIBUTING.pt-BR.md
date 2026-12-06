# Contribuindo

[English](CONTRIBUTING.md) · **Português**

Obrigado pelo interesse. O Olhy Gateway é open source (MIT) e aceita contribuição
de qualquer pessoa: correção de bug, plugin novo, melhoria de documentação,
exemplo de configuração ou revisão de segurança.

## Antes de abrir uma issue

- Procure uma issue existente com o mesmo assunto.
- Para vulnerabilidade, **não** abra issue pública: use o
  [`SECURITY.md`](SECURITY.md).
- Inclua versão/commit, sistema operacional, configuração mínima (sem segredos),
  o que esperava e o que aconteceu.

## Fluxo de pull request

1. Faça um fork e crie uma branch a partir da `main`.
2. Escreva o código no estilo existente (Go idiomático, erros com contexto,
   sem `panic` no data plane).
3. Adicione teste para o comportamento novo. Teste de integração do proxy fica em
   `internal/proxy`; admin em `internal/admin`; telemetria em
   `internal/telemetry`.
4. Rode:

   ```bash
   gofmt -w .
   go vet ./...
   go test ./...
   go test -race ./...
   ```

5. Atualize `README.md` e `config/gateway.example.yaml` se o contrato mudou
   (campo de configuração, rota da admin API, header de plugin).
6. Abra o PR descrevendo o problema, a solução e como testar.

## Regras de código

- Um binário, sem dependência de runtime externo além do Redis opcional.
- Não introduza dependência nova sem justificar no PR.
- Segredos nunca em log, teste, exemplo ou mensagem de erro.
- Configuração inválida deve falhar no build do snapshot, não em tempo de
  requisição.
- Nova rota da admin API exige autenticação; nova rota `private` exige plugin de
  autenticação.
- Mudança de UI do console segue o [`DESIGN.md`](DESIGN.md): sem emoji, sem
  gradiente decorativo, uma cor de destaque, estados de carregando/vazio/erro.
- Compatibilidade: o projeto não tem legado a preservar. Se um contrato está
  errado, troque e ajuste todos os consumidores na mesma tarefa.

## Commits

Mensagens curtas no imperativo, com escopo quando fizer sentido:

```text
proxy: corrigir timeout em resposta em streaming
plugins: adicionar cache redis com ttl por rota
docs: documentar assinatura hmac de saída
```

## Licença

Ao contribuir, você concorda que a contribuição é licenciada sob a licença MIT
do projeto.
