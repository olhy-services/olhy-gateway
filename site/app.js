/* Olhy Gateway landing page — vanilla JS, no dependencies, no build. */
(() => {
  "use strict";

  const $ = (sel, root = document) => root.querySelector(sel);
  const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));
  const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)");
  const LANG_KEY = "olhy_lp_lang";

  /* ------------------------------- Language ------------------------------- */

  function detectLang() {
    try {
      const q = new URLSearchParams(window.location.search).get("lang");
      if (q === "pt" || q === "en") return q;
      const saved = localStorage.getItem(LANG_KEY);
      if (saved === "pt" || saved === "en") return saved;
    } catch (_) { /* storage or URL unavailable */ }
    return (navigator.language || "en").toLowerCase().startsWith("pt") ? "pt" : "en";
  }

  let currentLang = detectLang();
  let simApi = null;
  let guardianApi = null;
  let pluginApi = null;

  function t(en, pt) {
    return currentLang === "pt" ? pt : en;
  }

  function escapeHtml(value) {
    return String(value ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;")
      .replaceAll("'", "&#39;");
  }

  function applyLang(lang, opts = {}) {
    currentLang = lang;
    document.documentElement.lang = lang === "pt" ? "pt-BR" : "en";

    $$("[data-en]").forEach((el) => {
      const value = lang === "pt" ? el.dataset.pt : el.dataset.en;
      if (value !== undefined) el.textContent = value;
    });
    $$("[data-en-html]").forEach((el) => {
      const value = lang === "pt" ? el.dataset.ptHtml : el.dataset.enHtml;
      if (value !== undefined) el.innerHTML = value;
    });
    $$("[data-content-en]").forEach((el) => {
      const value = lang === "pt" ? el.dataset.contentPt : el.dataset.contentEn;
      if (value !== undefined) el.setAttribute("content", value);
    });
    $$("[data-aria-en]").forEach((el) => {
      const value = lang === "pt" ? el.dataset.ariaPt : el.dataset.ariaEn;
      if (value !== undefined) el.setAttribute("aria-label", value);
    });
    $$("[data-alt-en]").forEach((el) => {
      const value = lang === "pt" ? el.dataset.altPt : el.dataset.altEn;
      if (value !== undefined) el.setAttribute("alt", value);
    });
    $$(".lang-btn").forEach((btn) => {
      btn.setAttribute("aria-pressed", btn.dataset.lang === lang ? "true" : "false");
    });

    try { localStorage.setItem(LANG_KEY, lang); } catch (_) { /* ignore */ }

    renderTicker();
    if (simApi) simApi.refresh();
    if (guardianApi) guardianApi.refresh();
    if (pluginApi) pluginApi.refresh();

    $$(".copy-btn").forEach((btn) => {
      if (btn.classList.contains("is-copied")) return;
      const label = $(".copy-text", btn);
      if (label) label.textContent = t("copy", "copiar");
    });

    if (!opts.initial) {
      try {
        const url = new URL(window.location.href);
        if (lang === "pt") url.searchParams.set("lang", "pt");
        else url.searchParams.delete("lang");
        window.history.replaceState(null, "", url);
      } catch (_) { /* ignore */ }
    }
  }

  /* ---------------------------------- Ticker -------------------------------- */

  const TICKER = {
    en: [
      "single Go binary",
      "regex routes",
      "key-auth",
      "jwt + jwks",
      "hmac in / out",
      "rate-limit in redis",
      "circuit breaker",
      "cache with ttl",
      "rsa-oaep + aes-256-gcm",
      "json redaction",
      "hot reload",
      "prometheus metrics",
      "jsonl telemetry",
      "embedded console",
      "MIT license",
    ],
    pt: [
      "binário Go único",
      "rotas com regex",
      "key-auth",
      "jwt + jwks",
      "hmac entrada / saída",
      "rate-limit no redis",
      "circuit breaker",
      "cache com ttl",
      "rsa-oaep + aes-256-gcm",
      "redação de json",
      "hot reload",
      "métricas prometheus",
      "telemetria jsonl",
      "console embutido",
      "licença MIT",
    ],
  };

  function renderTicker() {
    const track = $("#ticker-track");
    if (!track) return;
    const items = TICKER[currentLang] || TICKER.en;
    const group = `<div class="ticker-group">${items.map((item) => `<span class="ticker-item">${escapeHtml(item)}</span>`).join("")}</div>`;
    track.innerHTML = group + group;
  }

  /* ---------------------------------- Menu ---------------------------------- */

  function initMenu() {
    const btn = $(".menu-btn");
    const nav = $("#site-nav");
    if (!btn || !nav) return;

    const setOpen = (open) => {
      nav.classList.toggle("is-open", open);
      btn.setAttribute("aria-expanded", String(open));
    };

    btn.addEventListener("click", () => setOpen(!nav.classList.contains("is-open")));
    nav.addEventListener("click", (event) => {
      if (event.target.closest("a")) setOpen(false);
    });
    document.addEventListener("keydown", (event) => {
      if (event.key === "Escape" && nav.classList.contains("is-open")) {
        setOpen(false);
        btn.focus();
      }
    });
    document.addEventListener("click", (event) => {
      if (!nav.classList.contains("is-open")) return;
      if (event.target.closest("#site-nav") || event.target.closest(".menu-btn")) return;
      setOpen(false);
    });
    window.addEventListener("resize", () => {
      if (window.innerWidth > 1020) setOpen(false);
    });
  }

  /* ---------------------------------- Tabs ---------------------------------- */

  function initTabs(container) {
    const tabs = $$('[role="tab"]', container);
    if (!tabs.length) return;
    const panels = tabs.map((tab) => document.getElementById(tab.getAttribute("aria-controls")));

    const activate = (tab) => {
      tabs.forEach((item, index) => {
        const active = item === tab;
        item.classList.toggle("is-active", active);
        item.setAttribute("aria-selected", active ? "true" : "false");
        item.tabIndex = active ? 0 : -1;
        const panel = panels[index];
        if (panel) panel.hidden = !active;
      });
    };

    tabs.forEach((tab, index) => {
      tab.addEventListener("click", () => activate(tab));
      tab.addEventListener("keydown", (event) => {
        let next = index;
        if (event.key === "ArrowRight") next = (index + 1) % tabs.length;
        else if (event.key === "ArrowLeft") next = (index - 1 + tabs.length) % tabs.length;
        else if (event.key === "Home") next = 0;
        else if (event.key === "End") next = tabs.length - 1;
        else return;
        event.preventDefault();
        tabs[next].focus();
        activate(tabs[next]);
      });
    });
  }

  function initAllTabs() {
    $$(".tabs").forEach((list) => {
      const win = list.closest(".window");
      if (win) initTabs(win);
    });
  }

  /* ---------------------------------- Copy ---------------------------------- */

  function copyText(text, button) {
    const finish = (ok) => {
      const status = $("#copy-status");
      if (!ok) {
        if (status) status.textContent = t("Could not copy. Select the text manually.", "Não foi possível copiar. Selecione o texto manualmente.");
        return;
      }
      button.classList.add("is-copied");
      const label = $(".copy-text", button);
      if (label) label.textContent = t("copied", "copiado");
      if (status) status.textContent = t("Copied to clipboard.", "Copiado para a área de transferência.");
      clearTimeout(button._copyTimer);
      button._copyTimer = setTimeout(() => {
        button.classList.remove("is-copied");
        if (label) label.textContent = t("copy", "copiar");
      }, 1800);
    };

    const fallback = () => {
      try {
        const area = document.createElement("textarea");
        area.value = text;
        area.setAttribute("readonly", "");
        area.style.position = "fixed";
        area.style.top = "-1000px";
        area.style.opacity = "0";
        document.body.appendChild(area);
        area.select();
        const ok = document.execCommand("copy");
        area.remove();
        finish(Boolean(ok));
      } catch (_) {
        finish(false);
      }
    };

    if (navigator.clipboard && window.isSecureContext) {
      navigator.clipboard.writeText(text).then(() => finish(true), fallback);
    } else {
      fallback();
    }
  }

  function resolveCopyText(button) {
    if (button.dataset.copyText) return button.dataset.copyText;
    const group = button.dataset.copyActive;
    if (!group) return "";
    const win = button.closest(".window");
    if (!win) return "";
    const panel = $$(".tab-panel", win).find((item) => !item.hidden);
    const code = panel && panel.querySelector("code");
    if (!code) return "";
    return code.dataset.raw || code.textContent || "";
  }

  function initCopy() {
    $$(".copy-btn").forEach((button) => {
      button.addEventListener("click", () => copyText(resolveCopyText(button), button));
    });
  }

  /* ------------------------------ YAML highlighting ------------------------------ */

  function highlightValue(raw) {
    let out = "";
    let i = 0;
    const numberLike = /^(?:\d+(?:\.\d+)?(?:ns|us|ms|s|m|h)?|true|false|null)(?![\w.:/-])/;
    while (i < raw.length) {
      const ch = raw[i];
      if (ch === '"' || ch === "'") {
        let j = i + 1;
        while (j < raw.length && raw[j] !== ch) {
          if (raw[j] === "\\") j += 1;
          j += 1;
        }
        const end = Math.min(raw.length, j + 1);
        out += `<span class="y-str">${escapeHtml(raw.slice(i, end))}</span>`;
        i = end;
        continue;
      }
      if (ch === "#" && (i === 0 || /\s/.test(raw[i - 1]))) {
        out += `<span class="y-comment">${escapeHtml(raw.slice(i))}</span>`;
        break;
      }
      if ((i === 0 || !/[\w.:/-]/.test(raw[i - 1])) && /[0-9tfn]/.test(ch)) {
        const match = raw.slice(i).match(numberLike);
        if (match) {
          out += `<span class="y-num">${escapeHtml(match[0])}</span>`;
          i += match[0].length;
          continue;
        }
      }
      out += escapeHtml(ch);
      i += 1;
    }
    return out;
  }

  function highlightLine(line) {
    const indentMatch = line.match(/^(\s*)(.*)$/);
    const indent = indentMatch[1];
    let rest = indentMatch[2];
    if (!rest) return "";
    if (rest.startsWith("#")) return `${indent}<span class="y-comment">${escapeHtml(rest)}</span>`;

    let out = indent;
    const dash = rest.match(/^(-\s+)(.*)$/);
    if (dash) {
      out += `<span class="y-comment">${escapeHtml(dash[1])}</span>`;
      rest = dash[2];
    }
    const kv = rest.match(/^([A-Za-z0-9_.-]+)(:)(.*)$/);
    if (kv) {
      out += `<span class="y-key">${escapeHtml(kv[1])}</span>${escapeHtml(kv[2])}${highlightValue(kv[3])}`;
    } else {
      out += highlightValue(rest);
    }
    return out;
  }

  function highlightYaml(source) {
    return String(source).split("\n").map(highlightLine).join("\n");
  }

  function initStaticYaml() {
    $$("code[data-yaml]").forEach((code) => {
      if (code.closest("#plugin-detail")) return;
      if (!code.dataset.raw) code.dataset.raw = code.textContent || "";
      code.innerHTML = highlightYaml(code.dataset.raw);
    });
  }

  /* -------------------------------- Simulator -------------------------------- */

  const SCENARIOS = {
    public: {
      color: "#7CE7FF",
      client: 0,
      upstream: 0,
      blocked: false,
      en: {
        canvas: "Simulated request from the web client through olhy-gateway to the catalog upstream.",
        summary: "Public route: GET /catalog/items passed through request-id and rate-limit to catalog-1, returning 200.",
        log: [
          ["> GET /catalog/items HTTP/1.1", "is-strong"],
          ["> route ........ catalog · prefix /catalog", ""],
          ["> request-id ... 7f3a9c2e…", "is-dim"],
          ["> rate-limit ... ip · 42/120", "is-dim"],
          ["> upstream ..... catalog-1 → 200", ""],
          ["< 200 OK", "is-ok"],
        ],
      },
      pt: {
        canvas: "Requisição simulada do cliente web atravessando o olhy-gateway até o upstream catalog.",
        summary: "Rota pública: GET /catalog/items passou por request-id e rate-limit até catalog-1, retornando 200.",
        log: [
          ["> GET /catalog/items HTTP/1.1", "is-strong"],
          ["> rota ......... catalog · prefixo /catalog", ""],
          ["> request-id ... 7f3a9c2e…", "is-dim"],
          ["> rate-limit ... ip · 42/120", "is-dim"],
          ["> upstream ..... catalog-1 → 200", ""],
          ["< 200 OK", "is-ok"],
        ],
      },
      chain: [
        { name: "request-id" },
        { name: "rate-limit", note: "120/m · ip" },
        { name: "catalog-1", note: "upstream", colored: true },
      ],
    },
    private: {
      color: "#C9B8FF",
      client: 1,
      upstream: 1,
      blocked: false,
      en: {
        canvas: "Simulated request from the mobile client through olhy-gateway to the orders upstream.",
        summary: "Private route: GET /orders/42 authenticated consumer mobile-app, applied 59 of 60 rate-limit hits, masked fields and signed the response.",
        log: [
          ["> GET /orders/42 HTTP/1.1", "is-strong"],
          ["> key-auth ..... ok · consumer mobile-app", ""],
          ["> rate-limit ... consumer · 59/60", "is-dim"],
          ["> upstream ..... orders-1 → 200", ""],
          ["> response ..... 3 fields masked · sha256=…", "is-dim"],
          ["< 200 OK", "is-ok"],
        ],
      },
      pt: {
        canvas: "Requisição simulada do cliente mobile atravessando o olhy-gateway até o upstream orders.",
        summary: "Rota privada: GET /orders/42 autenticou o consumidor mobile-app, aplicou 59 de 60 no rate-limit, mascarou campos e assinou a resposta.",
        log: [
          ["> GET /orders/42 HTTP/1.1", "is-strong"],
          ["> key-auth ..... ok · consumidor mobile-app", ""],
          ["> rate-limit ... consumidor · 59/60", "is-dim"],
          ["> upstream ..... orders-1 → 200", ""],
          ["> response ..... 3 campos mascarados · sha256=…", "is-dim"],
          ["< 200 OK", "is-ok"],
        ],
      },
      chain: [
        { name: "key-auth", note: "mobile-app" },
        { name: "rate-limit", note: "consumer" },
        { name: "response-redact", note: "mask" },
        { name: "response-signature", note: "hmac" },
        { name: "orders-1", note: "upstream", colored: true },
      ],
    },
    limit: {
      color: "#F5C84B",
      client: 1,
      upstream: null,
      blocked: true,
      en: {
        canvas: "Simulated request from the mobile client blocked at olhy-gateway by the rate limit, returning 429.",
        summary: "Rate limited: GET /orders/42 authenticated as mobile-app but hit 61 of 60 requests; the upstream was never called and the gateway returned 429.",
        log: [
          ["> GET /orders/42 HTTP/1.1", "is-strong"],
          ["> key-auth ..... ok · consumer mobile-app", ""],
          ["> rate-limit ... 61/60 · exceeded", "is-warn"],
          ["> X-RateLimit-Remaining: 0", "is-dim"],
          ["< 429 Too Many Requests", "is-err"],
          ["  upstream ..... not called", "is-dim"],
        ],
      },
      pt: {
        canvas: "Requisição simulada do cliente mobile bloqueada no olhy-gateway pelo rate limit, retornando 429.",
        summary: "Rate limit atingido: GET /orders/42 autenticou como mobile-app mas chegou a 61 de 60 requisições; o upstream não foi chamado e o gateway respondeu 429.",
        log: [
          ["> GET /orders/42 HTTP/1.1", "is-strong"],
          ["> key-auth ..... ok · consumidor mobile-app", ""],
          ["> rate-limit ... 61/60 · excedido", "is-warn"],
          ["> X-RateLimit-Remaining: 0", "is-dim"],
          ["< 429 Too Many Requests", "is-err"],
          ["  upstream ..... não chamado", "is-dim"],
        ],
      },
      chain: [
        { name: "request-id" },
        { name: "key-auth", note: "mobile-app" },
        { name: "rate-limit", note: "61/60", colored: true },
        { name: "429", note: "blocked", colored: true },
      ],
    },
    signed: {
      color: "#FF8B5E",
      client: 2,
      upstream: 2,
      blocked: false,
      en: {
        canvas: "Simulated signed request from the billing client through olhy-gateway to the ledger upstream.",
        summary: "Signed service call: POST /internal/sync arrived with HMAC headers, passed verification with a 5 minute clock skew and signed body, and reached ledger-1.",
        log: [
          ["> POST /internal/sync HTTP/1.1", "is-strong"],
          ["> hmac-auth .... X-Gateway-Key-Id: billing-v1", ""],
          ["> verify ....... ok · clock skew 5m · body signed", ""],
          ["> upstream ..... ledger-1 → 200", ""],
          ["< 200 OK", "is-ok"],
        ],
      },
      pt: {
        canvas: "Requisição assinada simulada do cliente billing atravessando o olhy-gateway até o upstream ledger.",
        summary: "Chamada assinada entre serviços: POST /internal/sync chegou com headers HMAC, passou na verificação com janela de 5 minutos e corpo assinado, e alcançou ledger-1.",
        log: [
          ["> POST /internal/sync HTTP/1.1", "is-strong"],
          ["> hmac-auth .... X-Gateway-Key-Id: billing-v1", ""],
          ["> verify ....... ok · janela 5m · corpo assinado", ""],
          ["> upstream ..... ledger-1 → 200", ""],
          ["< 200 OK", "is-ok"],
        ],
      },
      chain: [
        { name: "request-id" },
        { name: "hmac-auth", note: "verify · body" },
        { name: "ledger-1", note: "upstream", colored: true },
      ],
    },
  };

  const SCENARIO_ORDER = ["public", "private", "limit", "signed"];
  const CLIENTS = ["web", "mobile", "billing"];
  const UPSTREAMS = ["catalog", "orders", "ledger"];

  // Pixel-art maned wolf beside the portal (64 × 40 cells; water is drawn live).
  const GUARA_SCENE = [
    "................................................................",
    "................................................................",
    "..................................................gg............",
    "................................................cccccccc........",
    "..............................................CCCCCCCCCCCC......",
    "............................................CcppppppppppppcC....",
    "...........................................CcppppppppppppppcC...",
    "......................KK....KK.............CcDppppppppppppDcC...",
    ".....................KRK...KRK.............CcDpppppPPpppppDcC...",
    ".....................KrRK.KrRK.............CcDpppppPPpppppDcC...",
    "....................KRrRK.KRrRK............CcDpppCpPPpppppDcC...",
    "....................KRRrK.KRrRK............CcDpppppPPpppppDcC...",
    "....................KRRrRKKRrRRK...........CcDpDpppPPpgpppDcC...",
    "....................KRRrRRRRrRRK...........CcDpppppPPpppppDcC...",
    "...................KRRrRRRRRRrRRK..........CcDpppppPPpppppDcC...",
    "...................KRRRRRRRRRRRRRK.........CcDpppppPPppgppDcC...",
    "...................KRRKKRRRRRRRRRRK........CcDppDppPPpppppDcC...",
    "..................KKRRKRERRRRRKEKrRK.......CcDpppppPPpppppDcC...",
    "..................KKRRRKKRRRRRKkKRRK.......CcDpppppPPpppCpDcC...",
    "..................KKRRRRRRRWWWRRKKKK.......CcDpppppPPpppppDcC...",
    "..................KKRRRRRRWWWWWWRRRNN......CCDpppppPPpCpppDcC...",
    ".................KKKKRRRWWWWWWWWWRwRNNN....CCDpppgpPPpppppDcC...",
    ".................KKKKRRWWWWWWWwWWKKwKN.....CcDpppppPPpppppDcC...",
    "................KKKKKKKWWWWWWWWWWWWKKK.....CcDpppppPPpppppDcC...",
    "...............RKKkKKKKKkwWWWWWWWWWWK......CcDpppppPPppDppDcC...",
    ".............RrRKKKkKRRwwWWWWWWWWW...RRRRRKKcDpppppPPpppppDcC...",
    "...........RrRRRRKKKKRwwwWWWWWWWRRRRRRRRRRKKcDpppppPPpppppDcC...",
    "..........RrRRRRRRKKKRwWWWWWWWWRRRRRR......CcDpppppPPpppppDcC...",
    ".........RrRRRRRRRRRRRwwWWwWWWWRRR.........CcDpDpppPPpppppDcC...",
    "........RrRRRRRRRRRRRRwwWWWWWWWWW..........CcDpppppPPpppCpDcC...",
    "......RRRrRRRRRRRRRRRRwwwwWWWWWW...........CcDppppgPPTppppDcC...",
    "....RRRRRRRRRRRRRRRRRRRwwwWWWWWRRRR........CcDppppTPPTppppDcC...",
    "..RRRRRRRRRRRRRRRRRRRRRwwwwwWW.RRRR........CcDppppTPPTppppDcC...",
    ".WWRRRRRRRRRRRRRRRRRRRRR.RRRR..RRRR........CcDppppDPPDppppDcC...",
    ".WWRRRRRRRRRRRRRRRRRRRRR.KKKK..KKKK........CcDppppTPPTppppDcC...",
    "..WWRRRRRRRdRRRRRRRRRRRR.KKKK..KKKK........CcDpppDPPPPDpppDcC...",
    "....RRRRRRRRRdKKKKKKKKKK.KKKK..KKKK........CcDppppTPPTppppDcC...",
    "......RRRRRRRR.KKKKKKKKKKKKKK..KKKK........CcDppDPTPPTPDppDcC...",
    "......k........KKKKKKKKKKKKKKKKKKKKKK.g....CcDppppTPPTppppDcCk..",
    "YYYYYYYYYkYYYYYYYYYyYYYYYYYyYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYY",
  ];

  const GUARA_COLORS = {
    p: "#0C2028", P: "#123440", T: "#1D5262", D: "#1D4E5D",
    c: "#3E93A5", C: "#7CE7FF", g: "#3DDC97",
    R: "#D9772F", r: "#F0A050", d: "#A8501D",
    K: "#1B1411", k: "#3A2A1F", W: "#F4E4C5", w: "#C7AE88",
    E: "#FFD04A", N: "#120D0B", Y: "#3B2A1E", y: "#241C15",
  };

  const GUARDIAN_ROUTES = {
    public: {
      color: "#7CE7FF",
      allowed: true,
      status: {
        en: "200 OK · public boat sails through the portal",
        pt: "200 OK · barco público navega pelo portal",
      },
    },
    key: {
      color: "#C9B8FF",
      allowed: true,
      status: {
        en: "200 OK · key checked, boat passes",
        pt: "200 OK · chave conferida, barco passa",
      },
    },
    denied: {
      color: "#FF8B5E",
      allowed: false,
      status: {
        en: "401 · no key, blocked at the gate",
        pt: "401 · sem chave, barrado no portão",
      },
    },
  };

  const BOAT_PIXELS = ["..SSS...", ".SSSSS..", "HHHHHHHH", ".KKKKKK."];
  const BOAT_HULL = { S: "sail", H: "#E9D7B4", K: "#1B1411" };

  function hexToRgba(hex, alpha) {
    const clean = hex.replace("#", "");
    const n = parseInt(clean, 16);
    return `rgba(${(n >> 16) & 255},${(n >> 8) & 255},${n & 255},${alpha})`;
  }

  function cubicPoint(path, t) {
    const u = 1 - t;
    const a = u * u * u;
    const b = 3 * u * u * t;
    const c = 3 * u * t * t;
    const d = t * t * t;
    return {
      x: a * path.p0.x + b * path.c1.x + c * path.c2.x + d * path.p3.x,
      y: a * path.p0.y + b * path.c1.y + c * path.c2.y + d * path.p3.y,
    };
  }

  function initSimulator() {
    const canvas = $("#sim-canvas");
    if (!canvas) return null;
    const ctx = canvas.getContext("2d");
    const wrap = canvas.parentElement;
    const logNode = $("#sim-log");
    const chainNode = $("#sim-chain");
    const statusNode = $("#sim-status");
    const tabs = $$(".sim-tab");

    let current = "public";
    let width = 0;
    let height = 0;
    let dpr = 1;
    let raf = 0;
    let loopStart = 0;
    let switchAt = 0;
    let manual = false;
    let visible = true;
    let paused = false;
    let progress = 0.36;

    const AUTO_MS = 7200;
    const LOOP_MS = 4200;
    const MONO = "'Geist Mono', ui-monospace, monospace";

    function measure() {
      const rect = wrap.getBoundingClientRect();
      width = Math.max(280, Math.round(rect.width));
      height = Math.max(170, Math.round(rect.height));
      dpr = Math.min(2, window.devicePixelRatio || 1);
      canvas.width = Math.round(width * dpr);
      canvas.height = Math.round(height * dpr);
    }

    function layoutBox() {
      const compact = width < 520;
      const nodeW = compact ? Math.max(68, Math.min(88, width * 0.225)) : 112;
      const nodeH = compact ? 28 : 32;
      const centerW = compact ? 98 : 132;
      const centerH = compact ? 52 : 58;
      const leftX = compact ? 8 : 14;
      const rightX = width - leftX - nodeW;
      const topY = compact ? 40 : 46;
      const bottom = 20;
      const gap = (height - topY - bottom - nodeH) / 2;
      const cx = width / 2;
      const cy = height * 0.54;
      return {
        compact, nodeW, nodeH, centerW, centerH, leftX, rightX, topY, cx, cy,
        gx: cx - centerW / 2,
        gy: cy - centerH / 2,
        rowTop: (i) => topY + i * gap,
        rowCenter: (i) => topY + i * gap + nodeH / 2,
      };
    }

    function clientEdge(L, i) {
      const sx = L.leftX + L.nodeW;
      const sy = L.rowCenter(i);
      const ex = L.gx;
      const ey = L.cy - L.centerH / 2 + ((i + 1) * L.centerH) / 4;
      const midX = Math.round((sx + ex) / 2);
      return [
        { x: Math.round(sx), y: Math.round(sy) },
        { x: midX, y: Math.round(sy) },
        { x: midX, y: Math.round(ey) },
        { x: Math.round(ex), y: Math.round(ey) },
      ];
    }

    function upstreamEdge(L, j) {
      const sx = L.gx + L.centerW;
      const sy = L.cy - L.centerH / 2 + ((j + 1) * L.centerH) / 4;
      const ex = L.rightX;
      const ey = L.rowCenter(j);
      const midX = Math.round((sx + ex) / 2);
      return [
        { x: Math.round(sx), y: Math.round(sy) },
        { x: midX, y: Math.round(sy) },
        { x: midX, y: Math.round(ey) },
        { x: Math.round(ex), y: Math.round(ey) },
      ];
    }

    function strokePath(points, color, lineWidth, alpha) {
      ctx.save();
      ctx.globalAlpha = alpha;
      ctx.strokeStyle = color;
      ctx.lineWidth = lineWidth;
      ctx.lineJoin = "miter";
      ctx.beginPath();
      points.forEach((pt, index) => {
        const x = pt.x + 0.5;
        const y = pt.y + 0.5;
        if (index === 0) ctx.moveTo(x, y);
        else ctx.lineTo(x, y);
      });
      ctx.stroke();
      ctx.restore();
    }

    function pathPoint(points, t) {
      const clamped = Math.max(0, Math.min(1, t));
      let total = 0;
      const lens = [];
      for (let i = 1; i < points.length; i += 1) {
        const len = Math.hypot(points[i].x - points[i - 1].x, points[i].y - points[i - 1].y);
        lens.push(len);
        total += len;
      }
      let distance = clamped * total;
      for (let i = 0; i < lens.length; i += 1) {
        if (distance <= lens[i] || i === lens.length - 1) {
          const f = lens[i] ? Math.min(1, distance / lens[i]) : 0;
          return {
            x: points[i].x + (points[i + 1].x - points[i].x) * f,
            y: points[i].y + (points[i + 1].y - points[i].y) * f,
          };
        }
        distance -= lens[i];
      }
      const last = points[points.length - 1];
      return { x: last.x, y: last.y };
    }

    function drawNode(L, x, y, w, h, label, active, color, dim) {
      ctx.save();
      ctx.globalAlpha = dim ? 0.58 : 1;
      ctx.fillStyle = active ? hexToRgba(color, 0.09) : "#101014";
      ctx.fillRect(Math.round(x) + 0.5, Math.round(y) + 0.5, Math.round(w) - 1, Math.round(h) - 1);
      ctx.strokeStyle = active ? color : "#26262E";
      ctx.lineWidth = active ? 1.4 : 1;
      ctx.strokeRect(Math.round(x) + 0.5, Math.round(y) + 0.5, Math.round(w) - 1, Math.round(h) - 1);
      if (active) {
        ctx.fillStyle = color;
        ctx.fillRect(Math.round(x) + 8, Math.round(y + h / 2) - 2, 4, 4);
      }
      ctx.fillStyle = active ? "#F4F4F7" : "#9A9AA5";
      ctx.font = `${L.compact ? 9.5 : 10.5}px ${MONO}`;
      ctx.textAlign = "center";
      ctx.textBaseline = "middle";
      ctx.fillText(label, x + w / 2 + (active ? 4 : 0), y + h / 2 + 0.5);
      ctx.restore();
    }

    const BOAT_SPRITE = ["..SSS...", ".SSSSS..", "HHHHHHHH", ".KKKKKK."];
    const BOAT_COLORS = { H: "#E9D7B4", K: "#1B1411" };

    function drawBoat(points, t, sailColor, flip, unit, alpha) {
      if (t < 0 || t > 1) return;
      const pos = pathPoint(points, t);
      ctx.save();
      // wake pixels behind the boat
      const behind = Math.max(0, Math.min(1, t + (flip ? 0.07 : -0.07)));
      if (behind !== t) {
        const bp = pathPoint(points, behind);
        ctx.globalAlpha = alpha * 0.4;
        ctx.fillStyle = sailColor;
        ctx.fillRect(Math.round(bp.x / unit) * unit, Math.round((bp.y + 5) / unit) * unit, unit, unit);
      }
      ctx.globalAlpha = alpha;
      const ox = Math.round((pos.x - (BOAT_SPRITE[0].length * unit) / 2) / unit) * unit;
      const oy = Math.round((pos.y - unit * 1.6) / unit) * unit;
      BOAT_SPRITE.forEach((row, ry) => {
        for (let rx = 0; rx < row.length; rx += 1) {
          const ch = row[rx];
          if (ch === ".") continue;
          ctx.fillStyle = ch === "S" ? sailColor : BOAT_COLORS[ch];
          const col = flip ? row.length - 1 - rx : rx;
          ctx.fillRect(ox + col * unit, oy + ry * unit, unit, unit);
        }
      });
      ctx.restore();
    }

    function drawBurst(x, y, color) {
      const pattern = ["X.....X", ".X...X.", "..X.X..", "...X...", "..X.X..", ".X...X.", "X.....X"];
      const cell = 2;
      ctx.save();
      ctx.fillStyle = color;
      pattern.forEach((row, ry) => {
        for (let rx = 0; rx < row.length; rx += 1) {
          if (row[rx] === "X") {
            ctx.fillRect(Math.round(x + (rx - 3) * cell), Math.round(y + (ry - 3) * cell), cell, cell);
          }
        }
      });
      ctx.restore();
    }

    function drawWaves(p) {
      const drift = Math.floor(p * 40);
      for (let row = 0; row < 2; row += 1) {
        const y = height - 5 + row * 3;
        ctx.fillStyle = row ? "rgba(124,231,255,.10)" : "rgba(124,231,255,.16)";
        for (let i = 0; i < 12; i += 1) {
          const span = width + 24;
          const x = (((i * 53 + row * 29 - drift * (row ? -1 : 1)) % span) + span) % span - 12;
          ctx.fillRect(Math.round(x), y, 7, 1);
          ctx.fillRect(Math.round(x) + 2, y + 1, 3, 1);
        }
      }
    }

    function draw(p) {
      if (!width || !height) return;
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, width, height);

      const sc = SCENARIOS[current];
      const L = layoutBox();
      const activeUpstream = sc.upstream;
      const blocked = sc.blocked;

      // Animated pixel water strip under the traffic.
      drawWaves(p);

      // Column headings.
      ctx.font = `9.5px ${MONO}`;
      ctx.fillStyle = "#6B6B77";
      ctx.textBaseline = "middle";
      ctx.textAlign = "left";
      ctx.fillText(t("CLIENTS", "CLIENTES"), L.leftX, 20);
      ctx.textAlign = "center";
      ctx.fillText("GATEWAY", L.cx, 20);
      ctx.textAlign = "right";
      ctx.fillText("UPSTREAMS", L.rightX + L.nodeW, 20);

      // Base connections, drawn as stepped pixel traces.
      for (let i = 0; i < CLIENTS.length; i += 1) {
        strokePath(clientEdge(L, i), "#FFFFFF", 1, 0.075);
      }
      for (let j = 0; j < UPSTREAMS.length; j += 1) {
        strokePath(upstreamEdge(L, j), "#FFFFFF", 1, 0.075);
      }

      // Active path.
      const e1 = clientEdge(L, sc.client);
      const e2 = activeUpstream === null ? null : upstreamEdge(L, activeUpstream);
      strokePath(e1, sc.color, 1.4, 0.85);
      if (e2) strokePath(e2, sc.color, 1.4, 0.85);

      // Client and upstream nodes.
      CLIENTS.forEach((name, i) => {
        const active = i === sc.client;
        drawNode(L, L.leftX, L.rowTop(i), L.nodeW, L.nodeH, name, active, sc.color, !active);
      });
      UPSTREAMS.forEach((name, j) => {
        const active = activeUpstream === j;
        const dim = activeUpstream === null ? true : !active;
        drawNode(L, L.rightX, L.rowTop(j), L.nodeW, L.nodeH, name, active, sc.color, dim);
      });

      // Pixel portal at the centre of the board.
      const flash = blocked ? Math.max(0, 1 - Math.abs(p - 0.66) / 0.16) : 0;
      const px = Math.round(L.gx);
      const py = Math.round(L.gy);
      const pw = Math.round(L.centerW);
      const ph = Math.round(L.centerH);
      const notch = 4;
      ctx.save();
      // Dark inner doorway with stepped corners.
      ctx.fillStyle = "#0E222A";
      ctx.fillRect(px + notch, py, pw - notch * 2, ph);
      ctx.fillRect(px, py + notch, pw, ph - notch * 2);
      ctx.fillRect(px + 2, py + 2, pw - 4, ph - 4);
      // Inner glow band.
      ctx.fillStyle = blocked && flash > 0.18 ? hexToRgba(sc.color, 0.14) : "#123743";
      ctx.fillRect(Math.round(L.cx - 15), py + 7, 30, ph - 13);
      // Frame in cyan (or scenario colour while blocking).
      ctx.fillStyle = blocked && flash > 0.18 ? sc.color : "#7CE7FF";
      ctx.fillRect(px + notch, py, pw - notch * 2, 2);
      ctx.fillRect(px + notch, py + ph - 2, pw - notch * 2, 2);
      ctx.fillRect(px, py + notch, 2, ph - notch * 2);
      ctx.fillRect(px + pw - 2, py + notch, 2, ph - notch * 2);
      ctx.fillRect(px + 2, py + 2, 2, 2);
      ctx.fillRect(px + pw - 4, py + 2, 2, 2);
      ctx.fillRect(px + 2, py + ph - 4, 2, 2);
      ctx.fillRect(px + pw - 4, py + ph - 4, 2, 2);
      // Keystone.
      ctx.fillStyle = "#3DDC97";
      ctx.fillRect(Math.round(L.cx - 4), py - 4, 8, 4);
      // Twinkling pixels inside the portal.
      ctx.fillStyle = blocked && flash > 0.18 ? sc.color : "#7CE7FF";
      const sparkX = px + 7;
      const sparkR = px + pw - 11;
      const sparks = [
        [sparkX, py + 11],
        [sparkR, py + 17],
        [sparkX + 1, py + ph - 13],
        [sparkR - 1, py + ph - 9],
        [px + Math.round(pw / 2) - 1, py + 5],
      ];
      sparks.forEach(([sx, sy], index) => {
        if ((Math.floor(p * 12) + index) % 3 !== 0) ctx.fillRect(sx, sy, 2, 2);
      });
      ctx.fillStyle = "#F4F4F7";
      ctx.textAlign = "center";
      ctx.textBaseline = "middle";
      ctx.font = `500 ${L.compact ? 9.5 : 10.5}px ${MONO}`;
      ctx.fillText("olhy-gateway", L.cx, L.cy + 3);
      ctx.restore();

      // Result badge above the gateway.
      const statusLabel = blocked ? "429" : "200 OK";
      const badgeColor = blocked ? sc.color : "#3DDC97";
      ctx.font = `10px ${MONO}`;
      const tw = ctx.measureText(statusLabel).width + 14;
      const bh = 18;
      const bx = L.cx - tw / 2;
      const by = L.gy - 29;
      ctx.fillStyle = "#0B0B0E";
      ctx.fillRect(Math.round(bx), Math.round(by), Math.round(tw), bh);
      ctx.strokeStyle = badgeColor;
      ctx.lineWidth = 1;
      ctx.strokeRect(Math.round(bx) + 0.5, Math.round(by) + 0.5, Math.round(tw) - 1, bh - 1);
      ctx.fillStyle = badgeColor;
      ctx.fillText(statusLabel, L.cx, by + bh / 2 + 0.5);

      // Pixel boats navigating the active route.
      const boatUnit = L.compact ? 2 : 3;
      if (blocked) {
        if (p < 0.55) {
          drawBoat(e1, p / 0.55, sc.color, false, boatUnit, 1);
        } else if (p < 0.9) {
          const fade = Math.max(0.15, 1 - (p - 0.55) * 1.6);
          drawBoat(e1, 1, sc.color, false, boatUnit, fade);
          const end = e1[e1.length - 1];
          if (p > 0.6) drawBurst(end.x + 13, end.y - 1, sc.color);
        }
      } else if (e2) {
        if (p < 0.42) drawBoat(e1, p / 0.42, sc.color, false, boatUnit, 1);
        else if (p < 0.68) drawBoat(e2, (p - 0.42) / 0.26, sc.color, false, boatUnit, 1);
        if (p >= 0.68 && p < 0.84) drawBoat(e2, 1 - (p - 0.68) / 0.16, "#3DDC97", true, boatUnit, 0.95);
        else if (p >= 0.84 && p < 0.98) drawBoat(e1, 1 - (p - 0.84) / 0.14, "#3DDC97", true, boatUnit, 0.95);
      }
    }

    function renderScenarioText() {
      const sc = SCENARIOS[current];
      const data = sc[currentLang] || sc.en;
      tabs.forEach((tab) => {
        const active = tab.dataset.scenario === current;
        tab.classList.toggle("is-active", active);
        tab.setAttribute("aria-pressed", active ? "true" : "false");
      });
      if (logNode) {
        logNode.innerHTML = data.log
          .map(([text, cls], index) => `<span class="log-line ${cls}" style="--i:${index}">${escapeHtml(text)}</span>`)
          .join("");
      }
      if (chainNode) {
        chainNode.innerHTML = sc.chain
          .map((item, index) => {
            const arrow = index ? '<span class="chain-arrow" aria-hidden="true">→</span>' : "";
            const style = item.colored ? ` style="--chip-color:${item.color || sc.color}"` : "";
            const note = item.note ? `<span class="chain-note">${escapeHtml(item.note)}</span>` : "";
            return `${arrow}<span class="chain-chip${item.colored ? " is-colored" : ""}"${style}>${escapeHtml(item.name)}${note}</span>`;
          })
          .join("");
      }
      canvas.setAttribute("aria-label", data.canvas);
      if (statusNode) statusNode.textContent = data.summary;
    }

    function selectScenario(id, byUser) {
      if (!SCENARIOS[id]) return;
      current = id;
      if (byUser) manual = true;
      loopStart = 0;
      switchAt = 0;
      renderScenarioText();
      if (reduceMotion.matches) {
        progress = 0.6;
        draw(progress);
      } else if (!raf) {
        startLoop();
      }
    }

    function nextScenario() {
      const index = SCENARIO_ORDER.indexOf(current);
      selectScenario(SCENARIO_ORDER[(index + 1) % SCENARIO_ORDER.length], false);
    }

    function frame(now) {
      if (!visible || document.hidden) {
        raf = 0;
        return;
      }
      if (!loopStart) {
        loopStart = now;
        switchAt = now + AUTO_MS;
      }
      progress = ((now - loopStart) % LOOP_MS) / LOOP_MS;
      draw(progress);
      if (!manual && !paused && now >= switchAt) {
        nextScenario();
      }
      raf = window.requestAnimationFrame(frame);
    }

    function startLoop() {
      if (raf || reduceMotion.matches) return;
      raf = window.requestAnimationFrame(frame);
    }

    function stopLoop() {
      if (raf) {
        window.cancelAnimationFrame(raf);
        raf = 0;
      }
    }

    // Interactions.
    tabs.forEach((tab) => {
      tab.addEventListener("click", () => selectScenario(tab.dataset.scenario, true));
    });
    const simWindow = $(".sim-window");
    if (simWindow) {
      simWindow.addEventListener("pointerenter", () => { paused = true; });
      simWindow.addEventListener("pointerleave", () => { paused = false; });
      simWindow.addEventListener("focusin", () => { paused = true; });
      simWindow.addEventListener("focusout", (event) => {
        if (!simWindow.contains(event.relatedTarget)) paused = false;
      });
    }

    if ("IntersectionObserver" in window) {
      const io = new IntersectionObserver((entries) => {
        visible = entries[0].isIntersecting;
        if (visible) startLoop();
        else stopLoop();
      }, { threshold: 0.12 });
      io.observe(simWindow || wrap);
    }

    if ("ResizeObserver" in window) {
      const ro = new ResizeObserver(() => {
        measure();
        draw(progress);
      });
      ro.observe(wrap);
    } else {
      window.addEventListener("resize", () => { measure(); draw(progress); });
    }

    if (typeof reduceMotion.addEventListener === "function") {
      reduceMotion.addEventListener("change", () => {
        if (reduceMotion.matches) {
          stopLoop();
          draw(progress);
        } else {
          startLoop();
        }
      });
    }

    measure();
    renderScenarioText();
    if (reduceMotion.matches) {
      draw(progress);
    } else {
      startLoop();
    }

    return {
      refresh() {
        renderScenarioText();
        draw(progress);
      },
    };
  }

  /* ---------------------------- Guardian (pixel) ---------------------------- */

  function initGuardian() {
    const canvas = $("#guardian-canvas");
    if (!canvas) return null;
    const ctx = canvas.getContext("2d");
    const wrap = canvas.parentElement;
    const statusNode = $("#guara-status");
    const controls = $(".guardian-controls");
    const buttons = controls ? $$(".pixel-btn", controls) : [];
    const S = 4;
    canvas.width = 64 * S;
    canvas.height = 44 * S;

    const eyeCells = [];
    for (let y = 0; y < GUARA_SCENE.length; y += 1) {
      for (let x = 0; x < 64; x += 1) {
        if (GUARA_SCENE[y][x] === "E") eyeCells.push([x, y]);
      }
    }

    // Cache the static pixel scene once (without eye pixels, drawn live for blinking).
    const scene = document.createElement("canvas");
    scene.width = canvas.width;
    scene.height = canvas.height;
    const sctx = scene.getContext("2d");
    for (let y = 0; y < GUARA_SCENE.length; y += 1) {
      const row = GUARA_SCENE[y];
      for (let x = 0; x < 64; x += 1) {
        const ch = row[x];
        if (ch === "." || ch === "E") continue;
        const color = GUARA_COLORS[ch];
        if (!color) continue;
        sctx.fillStyle = color;
        sctx.fillRect(x * S, y * S, S, S);
      }
    }

    let currentRoute = "public";
    let boat = null;
    let raf = 0;
    let visible = true;
    let lastAuto = performance.now();
    const WATER_ROWS = 40;
    const PALETTE_EXTRA = { a: "#1A4654", B: "#2A6A7C" };

    const put = (x, y, color, alpha = 1) => {
      ctx.save();
      ctx.globalAlpha = alpha;
      ctx.fillStyle = color;
      ctx.fillRect(Math.round(x * S), Math.round(y * S), S, S);
      ctx.restore();
    };

    function drawWater(now) {
      ctx.fillStyle = "#0C222A";
      ctx.fillRect(0, WATER_ROWS * S, 64 * S, 4 * S);
      const shift = Math.floor(now / 360) % 11;
      for (let r = 0; r < 4; r += 1) {
        const y = WATER_ROWS + r;
        for (let x = 0; x < 64; x += 1) {
          if ((x + shift + r * 5) % 11 === 0) put(x, y, PALETTE_EXTRA.a);
          else if ((x * 3 + shift + r * 7) % 29 === 0) put(x, y, PALETTE_EXTRA.B);
        }
      }
      // Portal reflections in the water.
      const refl = [[44, 42, "g"], [45, 43, "C"], [47, 42, "C"], [48, 43, "g"], [51, 42, "C"], [52, 43, "g"], [55, 42, "B"], [56, 43, "C"], [58, 42, "B"]];
      refl.forEach(([x, y, ch]) => put(x, y, ch === "g" ? "#3DDC97" : ch === "C" ? "#7CE7FF" : PALETTE_EXTRA.B));
    }

    function drawBoatSprite(xCell, yCell, color, alpha = 1, flip = false) {
      ctx.save();
      ctx.globalAlpha = alpha;
      BOAT_PIXELS.forEach((row, ry) => {
        for (let rx = 0; rx < row.length; rx += 1) {
          const ch = row[rx];
          if (ch === ".") continue;
          const col = flip ? row.length - 1 - rx : rx;
          ctx.fillStyle = ch === "S" ? color : BOAT_HULL[ch];
          ctx.fillRect(Math.round((xCell + col) * S), Math.round((yCell + ry) * S), S, S);
        }
      });
      ctx.restore();
    }

    function drawBurst(xCell, yCell, color, alpha) {
      const pattern = ["X.....X", ".X...X.", "..X.X..", "...X...", "..X.X..", ".X...X.", "X.....X"];
      ctx.save();
      ctx.globalAlpha = alpha;
      ctx.fillStyle = color;
      pattern.forEach((row, ry) => {
        for (let rx = 0; rx < row.length; rx += 1) {
          if (row[rx] !== "X") continue;
          ctx.fillRect(Math.round((xCell + rx - 3) * S), Math.round((yCell + ry - 3) * S), S, S);
        }
      });
      ctx.restore();
    }

    function portalFlash(color, alpha) {
      if (alpha <= 0) return;
      ctx.save();
      ctx.globalAlpha = Math.min(0.9, alpha);
      ctx.fillStyle = color;
      ctx.fillRect(42 * S, 2 * S, 20 * S, S);
      ctx.fillRect(42 * S, 2 * S, S, 37 * S);
      ctx.fillRect(61 * S, 2 * S, S, 37 * S);
      ctx.restore();
    }

    function drawSparkles(now) {
      const phase = Math.floor(now / 420);
      const sparkles = [[50, 11], [54, 13], [48, 17], [56, 22], [50, 26], [54, 31], [48, 34], [52, 37]];
      sparkles.forEach(([x, y], i) => {
        if ((phase + i) % 3 === 0) put(x, y, "#7CE7FF");
        else if ((phase + i) % 3 === 1) put(x, y, "#3DDC97");
      });
    }

    function drawEyes(now) {
      const blink = !reduceMotion.matches && now % 4300 > 4130;
      eyeCells.forEach(([x, y]) => put(x, y, blink ? "#1B1411" : "#FFD04A"));
    }

    function paintBackground(now) {
      ctx.clearRect(0, 0, canvas.width, canvas.height);
      ctx.fillStyle = "#080B0D";
      ctx.fillRect(0, 0, canvas.width, canvas.height);
      drawWater(now);
      // Water sparkle pixels moving with the waves.
      const shift = Math.floor(now / 500) % 16;
      [[(8 + shift) % 60, 41, "B"], [(22 + shift) % 60, 42, "a"], [(35 + shift) % 60, 43, "B"], [(50 + shift) % 60, 41, "a"]]
        .forEach(([x, y, key]) => put(x, y, PALETTE_EXTRA[key]));
      ctx.drawImage(scene, 0, 0);
      drawSparkles(now);
      drawEyes(now);
    }

    function drawStill(routeId) {
      const now = performance.now();
      paintBackground(now);
      const route = GUARDIAN_ROUTES[routeId];
      if (route.allowed) {
        drawBoatSprite(45, 40, route.color);
        portalFlash(route.color, 0.35);
      } else {
        drawBoatSprite(34, 40, route.color);
        drawBurst(43, 41, route.color, 1);
        portalFlash(route.color, 0.35);
      }
    }

    function render(now) {
      paintBackground(now);
      if (!boat) return;
      const route = GUARDIAN_ROUTES[boat.route];
      const elapsed = now - boat.start;
      const duration = route.allowed ? 3200 : 2600;
      const p = elapsed / duration;
      if (p >= 1) {
        boat = null;
        return;
      }
      const bob = Math.sin(now / 190) > 0.3 ? -1 : 0;
      if (route.allowed) {
        const x = -8 + Math.min(1, p / 0.72) * 60;
        const alpha = p > 0.58 ? Math.max(0, 1 - (p - 0.58) / 0.22) : 1;
        if (alpha > 0) drawBoatSprite(x, 40 + bob, route.color, alpha);
        if (p > 0.42 && p < 0.95) {
          portalFlash(route.color, Math.max(0, 1 - Math.abs(p - 0.68) / 0.22) * 0.85);
        }
      } else {
        const x = -8 + Math.min(1, p / 0.55) * 42;
        drawBoatSprite(x, 40 + bob, route.color);
        if (p > 0.56) {
          drawBurst(43, 40, route.color, Math.min(1, (p - 0.56) * 4));
          portalFlash(route.color, Math.max(0, 1 - Math.abs(p - 0.72) / 0.24) * 0.85);
        }
      }
    }

    function setRouteUI() {
      buttons.forEach((btn) => {
        const active = btn.dataset.route === currentRoute;
        btn.classList.toggle("is-active", active);
        btn.setAttribute("aria-pressed", active ? "true" : "false");
      });
      const route = GUARDIAN_ROUTES[currentRoute];
      if (statusNode) {
        statusNode.textContent = currentLang === "pt" ? route.status.pt : route.status.en;
        statusNode.dataset.route = currentRoute;
      }
    }

    function launch(routeId, ambient = false) {
      const route = GUARDIAN_ROUTES[routeId];
      if (!route) return;
      if (!ambient) {
        currentRoute = routeId;
        setRouteUI();
        lastAuto = performance.now();
      }
      if (reduceMotion.matches) {
        if (!ambient) drawStill(routeId);
        return;
      }
      boat = { route: routeId, start: performance.now() };
      if (!raf) startLoop();
    }

    function frame(now) {
      if (!visible || document.hidden) {
        raf = 0;
        return;
      }
      render(now);
      if (!boat && now - lastAuto > 5600) {
        lastAuto = now;
        launch(currentRoute, true);
      }
      raf = window.requestAnimationFrame(frame);
    }

    function startLoop() {
      if (raf) return;
      if (reduceMotion.matches) {
        drawStill(currentRoute);
        return;
      }
      raf = window.requestAnimationFrame(frame);
    }

    function stopLoop() {
      if (raf) {
        window.cancelAnimationFrame(raf);
        raf = 0;
      }
    }

    buttons.forEach((btn) => {
      btn.addEventListener("click", () => launch(btn.dataset.route));
    });
    // Clicking the scene cycles through the three routes.
    canvas.addEventListener("click", () => {
      const order = ["public", "key", "denied"];
      const next = order[(order.indexOf(currentRoute) + 1) % order.length];
      launch(next);
    });

    if ("IntersectionObserver" in window) {
      const io = new IntersectionObserver((entries) => {
        visible = entries[0].isIntersecting;
        if (visible) startLoop();
        else stopLoop();
      }, { threshold: 0.12 });
      io.observe(wrap);
    }
    if (typeof reduceMotion.addEventListener === "function") {
      reduceMotion.addEventListener("change", () => {
        if (reduceMotion.matches) {
          stopLoop();
          drawStill(currentRoute);
        } else {
          startLoop();
        }
      });
    }

    setRouteUI();
    startLoop();

    return {
      refresh() {
        setRouteUI();
        if (reduceMotion.matches) drawStill(currentRoute);
      },
    };
  }

  /* ------------------------------ Pixel brain ------------------------------- */

  function initBrain() {
    const canvas = $("#brain-canvas");
    if (!canvas) return null;
    const ctx = canvas.getContext("2d");
    const wrap = canvas.parentElement;
    const bg = document.createElement("canvas");
    const bctx = bg.getContext("2d");
    const CELL = 4;
    const NODE_COLORS = { auth: "#C9B8FF", route: "#7CE7FF", limit: "#F5C84B", cache: "#3DDC97", sign: "#FF8B5E" };
    const NODE_DEF = [
      [0.16, 0.46, "auth"], [0.28, 0.32, "auth"], [0.40, 0.24, "route"], [0.52, 0.20, "route"],
      [0.64, 0.27, "cache"], [0.78, 0.36, "route"], [0.86, 0.50, "limit"], [0.74, 0.52, "route"],
      [0.60, 0.48, "route"], [0.48, 0.44, "route"], [0.38, 0.50, "route"], [0.26, 0.58, "limit"],
      [0.18, 0.64, "cache"], [0.34, 0.68, "cache"], [0.48, 0.66, "auth"], [0.62, 0.66, "auth"],
      [0.76, 0.68, "sign"], [0.88, 0.66, "sign"], [0.58, 0.80, "sign"], [0.42, 0.80, "cache"],
      [0.30, 0.80, "route"],
    ];
    const EDGE_DEF = [
      [0, 1], [1, 2], [1, 11], [0, 10], [2, 3], [3, 4], [4, 5], [5, 6], [5, 7], [4, 8], [3, 9],
      [9, 10], [8, 10], [9, 14], [10, 11], [11, 12], [12, 13], [13, 14], [14, 15], [15, 16],
      [16, 17], [16, 18], [15, 18], [15, 19], [19, 20], [20, 13], [13, 19], [14, 20], [8, 7],
      [8, 15], [7, 16], [6, 17], [3, 7], [0, 12],
    ];

    let width = 0;
    let height = 0;
    let dpr = 1;
    let nodes = [];
    let edges = [];
    let raf = 0;
    let visible = true;

    function snap(v) {
      return Math.round(v / 2) * 2;
    }

    function edgePoint(pts, t) {
      let total = 0;
      const lens = [];
      for (let i = 1; i < pts.length; i += 1) {
        const len = Math.abs(pts[i].x - pts[i - 1].x) + Math.abs(pts[i].y - pts[i - 1].y);
        lens.push(len);
        total += len;
      }
      let d = Math.max(0, Math.min(1, t)) * total;
      for (let i = 0; i < lens.length; i += 1) {
        if (d <= lens[i] || i === lens.length - 1) {
          const f = lens[i] ? Math.min(1, d / lens[i]) : 0;
          return {
            x: pts[i].x + (pts[i + 1].x - pts[i].x) * f,
            y: pts[i].y + (pts[i + 1].y - pts[i].y) * f,
          };
        }
        d -= lens[i];
      }
      return pts[pts.length - 1];
    }

    function buildBackground() {
      bg.width = canvas.width;
      bg.height = canvas.height;
      bctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      bctx.clearRect(0, 0, width, height);
      const cols = Math.floor(width / CELL);
      const rows = Math.floor(height / CELL);
      for (let gy = 0; gy < rows; gy += 1) {
        for (let gx = 0; gx < cols; gx += 1) {
          const u = (gx + 0.5) / cols;
          const v = (gy + 0.5) / rows;
          const inLeft = ((u - 0.39) / 0.255) ** 2 + ((v - 0.47) / 0.33) ** 2 <= 1;
          const inRight = ((u - 0.61) / 0.255) ** 2 + ((v - 0.47) / 0.33) ** 2 <= 1;
          const inStem = ((u - 0.5) / 0.085) ** 2 + ((v - 0.78) / 0.16) ** 2 <= 1;
          if (!(inLeft || inRight || inStem)) continue;
          if (Math.abs(u - 0.5) < 0.018 && v < 0.46) continue;
          const h = Math.sin((gx + 1) * 12.9898 + (gy + 1) * 78.233) * 43758.5453;
          const frac = h - Math.floor(h);
          if (frac < 0.26) continue;
          bctx.fillStyle = frac > 0.84 ? "#2D616F" : frac > 0.58 ? "#1C414D" : "#13303A";
          bctx.fillRect(gx * CELL, gy * CELL, 2, 2);
        }
      }
    }

    function buildGraph() {
      const cols = Math.floor(width / CELL);
      const rows = Math.floor(height / CELL);
      nodes = NODE_DEF.map(([u, v, type]) => ({
        x: Math.round(((u * cols) * CELL) / 2) * 2,
        y: Math.round(((v * rows) * CELL) / 2) * 2,
        color: NODE_COLORS[type],
      }));
      edges = EDGE_DEF.filter(([a, b]) => nodes[a] && nodes[b]).map(([a, b], index) => {
        const A = nodes[a];
        const B = nodes[b];
        const pts = index % 2 === 0
          ? [{ x: A.x, y: A.y }, { x: B.x, y: A.y }, { x: B.x, y: B.y }]
          : [{ x: A.x, y: A.y }, { x: A.x, y: B.y }, { x: B.x, y: B.y }];
        return {
          from: a,
          to: b,
          pts,
          phase: (index * 0.173) % 1,
          speed: 0.13 + (index % 5) * 0.035,
        };
      });
    }

    function measure() {
      const rect = wrap.getBoundingClientRect();
      width = Math.max(240, Math.round(rect.width));
      height = Math.max(140, Math.round(rect.height));
      dpr = Math.min(2, window.devicePixelRatio || 1);
      canvas.width = Math.round(width * dpr);
      canvas.height = Math.round(height * dpr);
      buildBackground();
      buildGraph();
    }

    function draw(now) {
      if (!width || !height) return;
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, width, height);
      ctx.drawImage(bg, 0, 0, width, height);

      // Pixel edges.
      ctx.save();
      ctx.strokeStyle = "rgba(124, 231, 255, .20)";
      ctx.lineWidth = 1;
      edges.forEach((edge) => {
        ctx.beginPath();
        edge.pts.forEach((pt, index) => {
          const x = snap(pt.x) + 0.5;
          const y = snap(pt.y) + 0.5;
          if (index === 0) ctx.moveTo(x, y);
          else ctx.lineTo(x, y);
        });
        ctx.stroke();
      });
      ctx.restore();

      // Travelling pixel pulses.
      edges.forEach((edge) => {
        const t = reduceMotion.matches ? 0.55 : ((now / 1000) * edge.speed + edge.phase) % 1;
        const color = nodes[edge.to].color;
        const pt = edgePoint(edge.pts, t);
        const px = Math.round(pt.x / 2) * 2;
        const py = Math.round(pt.y / 2) * 2;
        ctx.fillStyle = color;
        ctx.fillRect(px - 2, py - 2, 4, 4);
        const prev = edgePoint(edge.pts, Math.max(0, t - 0.06));
        ctx.save();
        ctx.globalAlpha = 0.35;
        ctx.fillRect(Math.round(prev.x / 2) * 2 - 2, Math.round(prev.y / 2) * 2 - 2, 2, 2);
        ctx.restore();
      });

      // Pixel neuron nodes.
      nodes.forEach((node, index) => {
        const x = Math.round((node.x - 3) / 2) * 2;
        const y = Math.round((node.y - 3) / 2) * 2;
        const pulse = !reduceMotion.matches && (Math.floor(now / 520) + index) % 7 === 0;
        ctx.fillStyle = "#080B0D";
        ctx.fillRect(x - 2, y - 2, 10, 10);
        ctx.fillStyle = node.color;
        ctx.fillRect(x, y, 6, 6);
        if (pulse) ctx.fillRect(x - 2, y - 2, 10, 2);
        ctx.fillStyle = "rgba(255,255,255,.55)";
        ctx.fillRect(x + 2, y + 2, 2, 2);
      });
    }

    function frame(now) {
      if (!visible || document.hidden) {
        raf = 0;
        return;
      }
      draw(now);
      raf = window.requestAnimationFrame(frame);
    }

    function start() {
      if (raf) return;
      if (reduceMotion.matches) {
        draw(0);
        return;
      }
      raf = window.requestAnimationFrame(frame);
    }

    function stop() {
      if (raf) {
        window.cancelAnimationFrame(raf);
        raf = 0;
      }
    }

    measure();

    if ("IntersectionObserver" in window) {
      const io = new IntersectionObserver((entries) => {
        visible = entries[0].isIntersecting;
        if (visible) start();
        else stop();
      }, { threshold: 0.1 });
      io.observe(wrap);
    }
    if ("ResizeObserver" in window) {
      const ro = new ResizeObserver(() => {
        measure();
        draw(performance.now());
      });
      ro.observe(wrap);
    } else {
      window.addEventListener("resize", () => {
        measure();
        draw(performance.now());
      });
    }
    if (typeof reduceMotion.addEventListener === "function") {
      reduceMotion.addEventListener("change", () => {
        if (reduceMotion.matches) {
          stop();
          draw(0);
        } else {
          start();
        }
      });
    }

    start();
    return { refresh() { measure(); start(); draw(performance.now()); } };
  }

  /* --------------------------------- Plugins --------------------------------- */

  const CATEGORY_LABELS = {
    base: { en: "base", pt: "base" },
    auth: { en: "identity & access", pt: "identidade & acesso" },
    traffic: { en: "traffic", pt: "tráfego" },
    response: { en: "response", pt: "resposta" },
  };

  const PLUGINS = {
    "request-id": {
      cat: "base",
      fields: ["header"],
      en: { desc: "Ensures every request has an id, propagating an incoming header or generating a new one for logs, telemetry and upstream calls." },
      pt: { desc: "Garante um id em toda requisição, propagando o header recebido ou gerando um novo para logs, telemetria e chamadas ao upstream." },
      code: `plugins:\n  - name: request-id\n    config:\n      header: X-Request-Id`,
    },
    "ip-acl": {
      cat: "auth",
      fields: ["allow", "deny"],
      en: { desc: "Allows or blocks clients by CIDR before the request reaches your service." },
      pt: { desc: "Permite ou bloqueia clientes por CIDR antes de a requisição chegar ao serviço." },
      code: `- name: ip-acl\n  config:\n    allow:\n      - 10.0.0.0/8\n      - 192.168.0.0/16`,
    },
    "key-auth": {
      cat: "auth",
      fields: ["key_names", "query_param", "hide_credentials"],
      en: { desc: "Authenticates consumers by API key in headers or query string, with optional credential stripping before forwarding." },
      pt: { desc: "Autentica consumidores por chave de API em headers ou query string, com remoção opcional da credencial antes de encaminhar." },
      code: `- name: key-auth\n  config:\n    key_names: [X-API-Key]\n    hide_credentials: true`,
    },
    "basic-auth": {
      cat: "auth",
      fields: ["realm", "hide_credentials"],
      en: { desc: "Verifies HTTP Basic credentials for a route and sets the realm returned on challenges." },
      pt: { desc: "Verifica credenciais HTTP Basic da rota e define o realm devolvido no desafio." },
      code: `- name: basic-auth\n  config:\n    realm: olhy-gateway\n    hide_credentials: true`,
    },
    "jwt": {
      cat: "auth",
      fields: ["secret", "public_key", "jwks_url", "algorithm", "issuer", "audience", "require_exp", "leeway"],
      en: { desc: "Validates JWT signatures with HMAC secrets, RSA or ECDSA public keys, or a remote JWKS. Checks issuer, audience and expiry." },
      pt: { desc: "Valida assinaturas JWT com segredo HMAC, chave pública RSA ou ECDSA ou um JWKS remoto. Confere emissor, audiência e expiração." },
      code: `- name: jwt\n  config:\n    jwks_url: https://auth.example.com/.well-known/jwks.json\n    algorithm: RS256\n    issuer: https://auth.example.com\n    audience: olhy-api\n    require_exp: true`,
    },
    "hmac-auth": {
      cat: "auth",
      fields: ["mode", "header", "key_header", "timestamp_header", "clock_skew", "sign_body", "key_id", "secret"],
      en: { desc: "Verifies inbound HMAC-SHA256 signatures or signs outbound calls to an upstream, with a timestamp window and optional signed body." },
      pt: { desc: "Verifica assinaturas HMAC-SHA256 recebidas ou assina chamadas de saída para um upstream, com janela de tempo e corpo assinado opcional." },
      code: `- name: hmac-auth\n  config:\n    mode: verify\n    clock_skew: 5m\n    sign_body: true`,
    },
    "mtls-auth": {
      cat: "auth",
      fields: ["require_consumer", "trust_forwarded_header", "forwarded_header"],
      en: { desc: "Maps a verified client certificate to a consumer and only lets that traffic continue." },
      pt: { desc: "Relaciona um certificado de cliente verificado a um consumidor e deixa apenas esse tráfego continuar." },
      code: `- name: mtls-auth\n  config:\n    require_consumer: true`,
    },
    "rate-limit": {
      cat: "traffic",
      fields: ["limit", "window", "key", "policy", "header", "namespace", "fail_open", "hide_client_headers"],
      en: { desc: "Caps requests per window by IP, header or consumer. Local counters by default; switch policy to Redis to share limits across replicas." },
      pt: { desc: "Limita requisições por janela por IP, header ou consumidor. Contadores locais por padrão; troque a policy para Redis para compartilhar limites entre réplicas." },
      code: `- name: rate-limit\n  config:\n    limit: 120\n    window: 1m\n    key: consumer\n    policy: local`,
    },
    "concurrency-limit": {
      cat: "traffic",
      fields: ["limit", "wait"],
      en: { desc: "Bounds simultaneous requests in flight per route and optionally queues for a short wait instead of rejecting immediately." },
      pt: { desc: "Limita requisições simultâneas por rota e, opcionalmente, espera um pouco na fila em vez de rejeitar na hora." },
      code: `- name: concurrency-limit\n  config:\n    limit: 20\n    wait: 250ms`,
    },
    "circuit-breaker": {
      cat: "traffic",
      fields: ["failure_threshold", "success_threshold", "timeout", "half_open_max", "status_codes"],
      en: { desc: "Trips after consecutive failures, stops sending traffic during the cooldown and lets a small probe through in half-open." },
      pt: { desc: "Abre após falhas consecutivas, para de enviar tráfego durante o resfriamento e deixa uma sonda piloto passar no half-open." },
      code: `- name: circuit-breaker\n  config:\n    failure_threshold: 5\n    success_threshold: 2\n    timeout: 30s\n    status_codes: [500, 502, 503, 504]`,
    },
    "cors": {
      cat: "traffic",
      fields: ["origins", "methods", "headers", "exposed_headers", "credentials", "max_age"],
      en: { desc: "Answers preflight requests and adds CORS headers for the origins, methods and headers you allow." },
      pt: { desc: "Responde requisições preflight e adiciona headers CORS para as origens, métodos e headers permitidos." },
      code: `- name: cors\n  config:\n    origins: ["http://localhost:3000"]\n    methods: [GET, POST, OPTIONS]\n    headers: [Content-Type, Authorization]\n    credentials: true\n    max_age: 600`,
    },
    "cache": {
      cat: "response",
      fields: ["ttl", "strategy", "methods", "status_codes", "vary_headers", "cache_control", "cache_authorized"],
      en: { desc: "Caches successful responses with a TTL in memory or Redis; can vary by header and honor cache-control." },
      pt: { desc: "Guarda respostas de sucesso com TTL em memória ou Redis; pode variar por header e respeitar cache-control." },
      code: `- name: cache\n  config:\n    ttl: 30s\n    strategy: memory\n    methods: [GET, HEAD]\n    status_codes: [200]\n    vary_headers: [Accept-Language]`,
    },
    "response-redact": {
      cat: "response",
      fields: ["fields", "mode", "replacement", "content_types", "max_body"],
      en: { desc: "Anonymises JSON response fields by path, masking, removing or hashing values before the client sees them." },
      pt: { desc: "Anonimiza campos JSON da resposta por caminho, mascarando, removendo ou gerando hash antes de o cliente ver." },
      code: `- name: response-redact\n  config:\n    mode: mask\n    replacement: "***"\n    fields:\n      - password\n      - headers.Authorization\n      - items[].token`,
    },
    "response-encryption": {
      cat: "response",
      fields: ["public_key", "key_id", "content_types", "min_length"],
      en: { desc: "Encrypts the response body with AES-256-GCM and wraps the key with RSA-OAEP using the client's public key." },
      pt: { desc: "Criptografa o corpo da resposta com AES-256-GCM e embrulha a chave com RSA-OAEP usando a chave pública do cliente." },
      code: `- name: response-encryption\n  config:\n    key_id: mobile-app\n    public_key: |\n      -----BEGIN PUBLIC KEY-----\n      MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8A...\n      -----END PUBLIC KEY-----\n    content_types: [application/json]`,
    },
    "response-signature": {
      cat: "response",
      fields: ["secret", "header", "timestamp_header"],
      en: { desc: "Signs the response with HMAC and sends signature and timestamp headers so clients can verify integrity." },
      pt: { desc: "Assina a resposta com HMAC e envia headers de assinatura e timestamp para o cliente verificar a integridade." },
      code: `- name: response-signature\n  config:\n    secret: replace-this-secret\n    header: X-Gateway-Response-Signature\n    timestamp_header: X-Gateway-Response-Timestamp`,
    },
  };

  function initPlugins() {
    const rail = $("#plugin-rail");
    if (!rail) return null;
    let current = "rate-limit";

    const detail = $("#plugin-detail");
    const nameNode = $("#plugin-name");
    const badgeNode = $("#plugin-category");
    const descNode = $("#plugin-desc");
    const fieldsNode = $("#plugin-fields");
    const codeNode = $("#plugin-code");

    function select(id) {
      const meta = PLUGINS[id];
      if (!meta) return;
      current = id;
      $$(".plugin-btn", rail).forEach((btn) => {
        const active = btn.dataset.plugin === id;
        btn.classList.toggle("is-active", active);
        btn.setAttribute("aria-pressed", active ? "true" : "false");
      });
      const langMeta = meta[currentLang] || meta.en;
      nameNode.textContent = id;
      badgeNode.textContent = CATEGORY_LABELS[meta.cat][currentLang] || CATEGORY_LABELS[meta.cat].en;
      badgeNode.dataset.cat = meta.cat;
      descNode.textContent = langMeta.desc;
      fieldsNode.innerHTML = meta.fields.map((field) => `<span class="field-tag">${escapeHtml(field)}</span>`).join("");
      codeNode.dataset.raw = meta.code;
      codeNode.innerHTML = highlightYaml(meta.code);
      if (detail) detail.dataset.plugin = id;
    }

    rail.addEventListener("click", (event) => {
      const btn = event.target.closest(".plugin-btn");
      if (btn) select(btn.dataset.plugin);
    });

    select(current);
    return { refresh: () => select(current) };
  }

  /* ----------------------------------- Boot ---------------------------------- */

  function boot() {
    initMenu();
    initAllTabs();
    initCopy();
    initStaticYaml();
    renderTicker();
    simApi = initSimulator();
    guardianApi = initGuardian();
    initBrain();
    pluginApi = initPlugins();
    applyLang(currentLang, { initial: true });

    $$(".lang-btn").forEach((btn) => {
      btn.addEventListener("click", () => {
        if (btn.dataset.lang !== currentLang) applyLang(btn.dataset.lang);
      });
    });
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", boot, { once: true });
  } else {
    boot();
  }
})();
