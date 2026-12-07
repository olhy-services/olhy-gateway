# DESIGN.md — Olhy Gateway

[English](DESIGN.md) · **Português**

Documento de design do produto e do console administrativo embutido. Vale para
qualquer alteração visual no painel (`internal/admin/web`) e para a experiência
de operação do gateway.

## 1. Princípios

1. **Operação antes de estética.** O painel existe para responder "o que está no
   ar, o que falhou e o que eu mudo agora". Nada compete com essas respostas.
2. **Subtração primeiro.** Antes de adicionar card, gráfico ou animação, procurar
   o que remover. Uma tela de operação melhor tem menos elementos.
3. **Dado real ou nada.** Sem métrica fictícia, depoimento, logo de cliente ou
   gráfico decorativo. Se não há dado, mostrar estado vazio com a ação possível.
4. **Uma cor de destaque.** A cor configurável (`ui.accent`) marca prioridade,
   ação primária e seleção. Não é decoração.
5. **Segurança é visual também.** O painel não sugere que algo é seguro se não
   for: token não é exibido de volta, segredos aparecem mascarados, ações
   destrutivas pedem confirmação.
6. **Português do Brasil.** Toda a interface, mensagens de erro e textos de
   ajuda.

## 2. Público e tarefas

| Público | Tarefa principal |
|---|---|
| Engenharia de plataforma | Ver se o tráfego está saudável, achar o erro e corrigir a configuração |
| Suporte / plantão | Identificar qual rota/serviço falhou e desde quando |
| Desenvolvimento de produto | Conferir se a rota do seu serviço está pública/privada e com os plugins certos |

Tarefas, em ordem de frequência:

1. Ver visão geral: rotas, serviços, alvos saudáveis, requisições, erros recentes.
2. Investigar um erro: status, rota, serviço, alvo, request id, headers.
3. Criar ou editar uma rota, serviço ou consumidor por formulário; validar antes de
   aplicar.
4. Entender como consumidores, rotas, serviços e alvos se conectam.
5. Editar/aplicar a configuração completa com segurança (validar antes de aplicar).
6. Ajustar aparência (título, logotipo, cor) quando o gateway é usado por mais de
   uma marca ou equipe.
7. Rotacionar o token administrativo.

## 3. Arquitetura de informação

Navegação lateral recolhível, uma seção por vez:

1. **Visão geral** — saúde, contadores e últimos erros.
2. **Rotas** — rota, caminho, métodos, visibilidade, serviço, plugins efetivos e
   ações por linha (editar, excluir).
3. **Serviços** — serviço, upstream/URL, timeouts, retries e ações por linha.
4. **Upstreams** — algoritmo, alvos, saúde e ejeção.
5. **Consumidores** — username, custom id, credenciais cadastradas (só chaves e
   usuários; segredos são somente escrita) e ações por linha.
6. **Plugins** — disponíveis e em uso, por escopo.
7. **Erros** — telemetria com filtros.
8. **Topologia** — grafo do caminho da requisição: consumidores → rotas → serviços
   → upstreams → alvos, com estado de saúde.
9. **Configuração** — YAML completo, validar, aplicar, recarregar, exportar.
10. **Aparência** — título, logotipo e cor de destaque.

Fora da navegação: login, indicador de conexão/versão e ação de sair.

## 4. Layout

- Sidebar com largura fixa em desktop e controle explícito de recolher/expandir; a
  preferência fica salva localmente. Recolhida, mantém os ícones com tooltip
  nativo. Em telas estreitas vira faixa superior com navegação horizontal rolável
  (sem drawer escondido).
- Conteúdo em coluna única, largura máxima confortável para leitura de tabela.
- Cabeçalho de página: título, uma linha de contexto e no máximo uma ação
  primária.
- Tabelas usam o padrão do produto: cabeçalho discreto, linhas com separador de
  1 px, alinhamento numérico à direita, paginação quando necessário e uma coluna
  final de ações.
- Tabela vazia mostra a ação que resolve ("Nenhuma rota" + "Criar rota").
- Formulários agrupados por assunto, rótulo acima do campo, ajuda curta apenas
  quando o campo não é óbvio.
- A topologia usa a largura disponível e mantém uma lista em texto de todas as
  conexões para leitores de tela e telas estreitas. Abaixo de 640 px a lista em
  texto abre por padrão e o canvas fica como visão geral; a versão legível nunca
  fica escondida.

## 5. Tokens

Definidos em `internal/admin/web/styles.css` como variáveis CSS. O tema é claro,
neutro e de baixo ruído.

| Token | Uso |
|---|---|
| `--bg` | fundo da aplicação |
| `--surface` / `--surface-2` | cartões, tabelas, sidebar / superfícies internas |
| `--line` / `--line-strong` | separadores / contornos de controle |
| `--ink` / `--ink-2` / `--ink-3` | texto principal / secundário / apagado |
| `--accent` | cor de marca configurável; ação primária, seleção e foco |
| `--ok` / `--warn` / `--danger` | estado de saúde e severidade |
| `--radius` / `--radius-sm` | os únicos dois raios da escala |
| `--shadow` | a única elevação usada por cartões e diálogos |

Regras:

- A cor de destaque vem de `ui.accent` e é aplicada em `--accent` por
  `document.documentElement.style.setProperty`. Nunca hardcode a cor em
  componente.
- `--danger` só para erro/destrutivo; `--ok` só para saudável; `--warn` só para
  degradado ou atenção.
- Um raio, uma sombra sutil. Sem `border-radius: 9999px` em cards/inputs.
- Contraste mínimo AA (4.5:1 para texto normal).

## 6. Tipografia

- Fonte do sistema (`ui-sans-serif`, `system-ui`, `Segoe UI`, `Roboto`), sem
  webfont externa — o console precisa abrir offline e sem CDN.
- Escala curta: título de página, título de seção, corpo, rótulo, legenda.
- Números em tabela com `font-variant-numeric: tabular-nums`.
- Textos técnicos (YAML, headers, IDs) em monoespaçada do sistema.

## 7. Componentes

- **Botão primário**: fundo `--accent`, texto claro, uma única ação por tela.
- **Botão secundário**: contorno `--border`, fundo transparente.
- **Ação destrutiva**: contorno/`--danger`, sempre com confirmação.
- **Campo**: borda `--border`, foco visível com anel `--accent`, erro abaixo do
  campo com `aria-invalid`.
- **Badge de estado**: saudável, degradado, fora do ar, público, privado. Texto
  curto, sem emoji.
- **Tabela**: vazia mostra estado vazio com a ação que resolve (ex.: "Nenhuma
  rota" + "Criar rota").
- **Toast**: confirmação discreta de ação concluída; erro de ação aparece no
  contexto, não só no toast.
- **Diálogo**: usado para confirmação, rotação de token e formulários de recurso.
  `<dialog>` nativo com foco preso, ESC, botão explícito de fechar e retorno do
  foco ao gatilho. Nunca `window.alert/confirm/prompt`.
- **Formulário em diálogo**: lista de campos vinda do mesmo esquema do backend;
  cada campo mostra o próprio erro, o botão desabilita ao salvar e erro de
  validação do servidor permanece no diálogo.
- **Nó de topologia**: pílula compacta com rótulo e, para alvos, ponto de saúde.
  As arestas seguem o sentido da requisição. Arraste para reorganizar, use roda ou
  botões para zoom, "Ajustar" para enquadrar e a lista em texto como equivalente
  acessível. Em telas estreitas a lista abre por padrão e o canvas mostra a visão
  geral.

## 8. Estados obrigatórios

Toda tela que carrega dado da API cobre:

1. **Carregando** — esqueleto ou texto curto; sem spinner girando eternamente.
2. **Vazio** — explica o que falta e qual ação resolve.
3. **Erro** — mensagem do que falhou e como tentar de novo; nunca engolir erro.
4. **Sucesso** — o dado aparece e ações confirmam com feedback.
5. **Conteúdo de pior caso** — nome de rota longo, serviço com 12 plugins, status
   de 3 dígitos, request id de 32 caracteres, tabela em 390 px de largura, diálogo
   maior que a viewport, URL longa sem quebra.
6. **Formulário ocupado** — o botão de envio desabilita enquanto a requisição está
   em voo e o diálogo permanece aberto com o erro se a validação falhar.

## 9. Movimento

Padrão: **não animar**. Só há movimento com função:

- feedback de carregamento (indicador discreto);
- transição de foco em campo;
- abertura/fechamento de diálogo com duração curta e `ease-out`.

Proibido: animação de entrada de seção, parallax, shimmer, pulse decorativo,
hover em tudo, `float`. Respeitar `prefers-reduced-motion`.

## 10. Acessibilidade

- Navegação por teclado em sidebar, tabelas, formulários e diálogos.
- Foco visível em todos os controles.
- Rótulo associado a campo; erro anunciado com `role="alert"`.
- Contraste AA; estado nunca só por cor (badge tem texto).
- HTML semântico (`nav`, `main`, `table`, `th scope`), sem `div` clicável.

## 11. Conteúdo

- Título de página curto; contexto em uma linha.
- Erro: o que aconteceu, o que fazer, sem culpar o usuário.
- Ação: verbo no infinitivo/imperativo ("Aplicar", "Rotacionar token").
- Segredos nunca aparecem; se precisam ser mostrados uma vez (token rotacionado),
  avisar que não serão exibidos de novo.

## 12. Anti-padrões proibidos

- Gradiente, glow, orbe, glassmorphism, sombra colorida.
- Emoji como ícone, ilustração ou estrutura.
- Ícone decorativo sem significado.
- Card dentro de card dentro de card.
- Gráfico sem dado real.
- Cor hardcoded fora dos tokens.
- `window.alert/confirm/prompt`.
- Texto em inglês na interface.

## 13. Finish gate

Antes de considerar o painel pronto:

- [ ] Uma só cor de destaque, vinda de `ui.accent`.
- [ ] Um raio da escala; zero `9999px` em containers.
- [ ] Zero emoji, zero gradiente sem motivo de marca.
- [ ] Todo controle tem ação; todo dado tem carregando/vazio/erro.
- [ ] Zero `window.alert/confirm/prompt`; toda confirmação e formulário é diálogo.
- [ ] Rotas, serviços e consumidores podem ser criados, editados e excluídos pelo
      console sem editar YAML.
- [ ] A topologia desenha a configuração ativa e abre em 390 px.
- [ ] Todos os segredos mascarados e token nunca ecoado.
- [ ] Navegação completa por teclado e foco visível.
- [ ] Testado em 390 px, 768 px e 1280 px.
- [ ] Dito explicitamente o que não foi testado.
