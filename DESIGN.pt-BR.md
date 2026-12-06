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
3. Editar/aplicar configuração com segurança (validar antes de aplicar).
4. Ajustar aparência (título, logotipo, cor) quando o gateway é usado por mais de
   uma marca ou equipe.
5. Rotacionar o token administrativo.

## 3. Arquitetura de informação

Navegação lateral fixa, uma seção por vez:

1. **Visão geral** — saúde, contadores e últimos erros.
2. **Rotas** — rota, caminho, métodos, visibilidade, serviço e plugins efetivos.
3. **Serviços** — serviço, upstream/URL, timeouts, retries.
4. **Upstreams** — algoritmo, alvos, saúde e ejeção.
5. **Consumidores** — username, custom id, credenciais cadastradas (sem exibir
   segredo).
6. **Plugins** — disponíveis e em uso, por escopo.
7. **Erros** — telemetria com filtros.
8. **Configuração** — YAML completo, validar, aplicar, recarregar, exportar.
9. **Aparência** — título, logotipo e cor de destaque.

Fora da navegação: login, indicador de conexão/versão e ação de sair.

## 4. Layout

- Sidebar com largura fixa em desktop; em telas estreitas vira faixa superior
  com navegação horizontal rolável (sem drawer escondido).
- Conteúdo em coluna única, largura máxima confortável para leitura de tabela.
- Cabeçalho de página: título, uma linha de contexto e no máximo uma ação
  primária.
- Tabelas usam o padrão do produto: cabeçalho discreto, linhas com separador de
  1 px, alinhamento numérico à direita, paginação quando necessário.
- Formulários agrupados por assunto, rótulo acima do campo, ajuda curta apenas
  quando o campo não é óbvio.

## 5. Tokens

Definidos em `internal/admin/web/styles.css` como variáveis CSS. O tema é claro,
neutro e de baixo ruído.

| Token | Uso |
|---|---|
| `--bg` | fundo da aplicação |
| `--surface` | cartões, tabelas, sidebar |
| `--border` | separadores e contornos |
| `--text` | texto principal |
| `--muted` | texto secundário e rótulos |
| `--accent` | cor de marca configurável; ação primária, seleção e foco |
| `--ok` / `--warn` / `--danger` | estado de saúde e severidade |
| `--radius` | raio único da escala (6 px) |
| `--space-*` | escala de espaçamento em múltiplos de 4 px |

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
  rota" + "Aplicar configuração").
- **Toast**: confirmação discreta de ação concluída; erro de ação aparece no
  contexto, não só no toast.
- **Diálogo**: só para confirmação destrutiva ou rotação de token; foco preso e
  retorno ao gatilho.

## 8. Estados obrigatórios

Toda tela que carrega dado da API cobre:

1. **Carregando** — esqueleto ou texto curto; sem spinner girando eternamente.
2. **Vazio** — explica o que falta e qual ação resolve.
3. **Erro** — mensagem do que falhou e como tentar de novo; nunca engolir erro.
4. **Sucesso** — o dado aparece e ações confirmam com feedback.
5. **Conteúdo de pior caso** — nome de rota longo, serviço com 12 plugins, status
   de 3 dígitos, request id de 32 caracteres, tabela em 390 px de largura.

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
- [ ] Todos os segredos mascarados e token nunca ecoado.
- [ ] Navegação completa por teclado e foco visível.
- [ ] Testado em 390 px, 768 px e 1280 px.
- [ ] Dito explicitamente o que não foi testado.
