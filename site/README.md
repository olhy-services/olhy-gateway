# Landing page — Olhy Gateway

Site institucional estático (sem build, sem dependências, sem CDN de código) para
publicar em GitHub Pages, Netlify, Vercel, Cloudflare Pages ou qualquer host
estático.

## Pré-visualizar localmente

```bash
python3 -m http.server 4173 --directory site
# abra http://127.0.0.1:4173/
```

Parâmetros e preferências:

- Idioma inicial: `?lang=pt` ou `?lang=en` (também detecta `navigator.language`
  e guarda a escolha em `localStorage`).
- Tema: cor cheia por seção (`.w-gold`, `.w-cream`, `.w-night`, `.w-rust` em
  `styles.css`); menu e rodapé pretos da Olhy; janelas de código sempre escuras.
- `prefers-reduced-motion`: todas as cenas em canvas viram um quadro parado.

## Estrutura

```
site/
  index.html                  marcação e textos em EN + PT-BR (data-en / data-pt)
  styles.css                  tokens, layout, componentes, responsivo (390px+)
  guara-sprite.js             sprite do lobo-guará (sentado, apontando, correndo)
  app.js                      i18n, menus, abas, copiar e as cenas em canvas
  fonts/                      Host Grotesk, Archivo e Geist Mono (OFL), sem CDN
  tools/pixel-assets.mjs      gera os SVGs do mascote a partir do sprite
  README.md
  assets/
    favicon.svg / icon.svg    cabeça do lobo-guará (gerados)
    guara-point.svg           lobo-guará apontando, na instalação (gerado)
    icon-160/192/512.png      ícones PNG exportados do icon.svg
    og-cover.png              capa 1200×630 para Open Graph / X
    console-topology.png      captura real do console embutido (topologia)
```

Mudou o sprite? Rode `node site/tools/pixel-assets.mjs` e exporte de novo os
PNGs (`icon-*.png`, `og-cover.png`) a partir dos SVGs.

## Mascote e direção de arte

- **Lobo-guará**, o guardião do portão. Cores do bicho de verdade: pelagem
  vermelho-dourada, crina e pernas pretas e compridas, garganta e forro das
  orelhas claros, focinho preto, olho âmbar.
- Pixel art com `image-rendering: pixelated`, cara de jogo 2D: céu pontilhado,
  serra e Cerrado em paralaxe, placar em fonte pixel, seções como fases (`LV.01`).
- Toda animação mostra um comportamento real do gateway; o texto em volta diz o
  mesmo para quem não vê o canvas.

| Local | O que acontece |
|---|---|
| Cabeçalho | barra de XP segmentada mostra quanto da página já foi lida |
| Herói (céu) | estrelas, lua, estrela cadente, serra e Cerrado com árvores em paralaxe |
| Herói (placar) | números reais do código: 15 plugins, 6 balanceadores, 1 binário, 0 dependências obrigatórias |
| Herói (`request-flow.log`) | o pacote segue o caminho, os plugins acendem dentro do gateway, a resposta volta verde; as linhas do terminal acendem junto; o status só aparece quando a resposta chega |
| Fundo de cada seção (`data-stage`) | uma fase por seção: Chapada ao entardecer (LV.01), ruínas com runas (LV.02), caverna com cristais e gotas (LV.03), placa de circuito com pulsos (LV.04), fábrica com esteira de pacotes (LV.05), cidade à noite (LV.06), cume com bandeira de chegada (LV.07) |
| Faixa após `LV.01` | capim do Cerrado e o lobo galopando atrás de um 401 |
| `LV.02 · O guardião` | requisição chega ao portal; com permissão o lobo aponta e a cancela abre, sem chave a cancela fica fechada (401); `access.log` registra cada uma |
| `routing-brain.px` | cérebro em pixel com pulsos entre auth, rota, limite, cache e assinatura |
| `LV.03 · Recursos` | o rate limit enche como barra de vida até o 429; os alvos saudáveis piscam a cada checagem |
| `LV.05 · Plugins` | ordem de execução real (prioridades de `internal/plugins`), com o plugin escolhido em destaque |
| Instalação e rodapé | lobo-guará apontando para os comandos e sentado de guarda no rodapé |

Os botões das cenas são controles reais (teclado e `aria-pressed`); os canvas são
visuais e têm equivalente em texto no terminal, no status, no log e nos rótulos.

## Instalação mostrada na página

Ainda não há versão publicada (tag/release) nem imagem no GHCR, então a página
mostra `docker compose up --build` a partir do repositório e `go run` do código.
Quando sair a primeira tag, dá para voltar com a aba de binário e o link de
releases.

## Publicação (GitHub Pages)

O workflow [`.github/workflows/pages.yml`](../.github/workflows/pages.yml)
publica a pasta `site/` a cada push em `main` que altere `site/**`.

1. No GitHub, abra **Settings → Pages** e selecione **Source: GitHub Actions**.
2. Envie um commit em `main` ou rode o workflow `pages` manualmente em
   **Actions**.
3. O endereço padrão fica `https://olhy-services.github.io/olhy-gateway/`.

Os metadados `og:url`, `og:image` e `twitter:image` em `index.html` apontam para
esse endereço. Se usar domínio próprio (ex.: `gateway.olhy.dev`), atualize esses
três campos.

Em hosts alternativos (Netlify, Vercel, Cloudflare Pages), use `site/` como
diretório de publicação, sem comando de build.

## Checagens antes de publicar

```bash
node --check site/app.js
python3 -m http.server 4173 --directory site
# validar em 1440px e 390px: sem overflow horizontal, menu mobile, abas,
# troca de idioma, copiar comando, cenários do simulador e cena do guardião
```

## Publicação

O site sai em dois lugares a cada push no `main`:

- **https://gateway.olhy.com.br** — Cloudflare Workers Builds ligado a este
  repositório (diretório raiz `site`, sem build, deploy `npx wrangler deploy`).
  `wrangler.jsonc` publica a pasta como assets estáticos; `.assetsignore` deixa
  de fora este README, `tools/` e a própria config.
- **GitHub Pages** — `.github/workflows/pages.yml`.

