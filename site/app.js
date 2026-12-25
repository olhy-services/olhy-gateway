/* Olhy Gateway landing page: vanilla JS, no dependencies, no build. */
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
        { name: "request-id", phase: "req" },
        { name: "rate-limit", note: "120/m · ip", phase: "req" },
        { name: "catalog-1", note: "upstream", colored: true, phase: "up" },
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
        { name: "key-auth", note: "mobile-app", phase: "req" },
        { name: "rate-limit", note: "consumer", phase: "req" },
        { name: "orders-1", note: "upstream", colored: true, phase: "up" },
        { name: "response-redact", note: "mask", phase: "res" },
        { name: "response-signature", note: "hmac", phase: "res" },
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
        { name: "request-id", phase: "req" },
        { name: "key-auth", note: "mobile-app", phase: "req" },
        { name: "rate-limit", note: "61/60", colored: true, phase: "req", fail: true },
        { name: "429", note: "blocked", colored: true, phase: "stop" },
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
        { name: "request-id", phase: "req" },
        { name: "hmac-auth", note: "verify · body", phase: "req" },
        { name: "ledger-1", note: "upstream", colored: true, phase: "up" },
      ],
    },
  };

  const SCENARIO_ORDER = ["public", "private", "limit", "signed"];
  const CLIENTS = ["web", "mobile", "billing"];
  const UPSTREAMS = ["catalog", "orders", "ledger"];

  const GUARDIAN_ROUTES = {
    public: {
      color: "#7CE7FF",
      allowed: true,
      key: false,
      status: { en: "200 OK · public route, the gate opens", pt: "200 OK · rota pública, a cancela abre" },
      log: { method: "GET", path: "/public/", note: { en: "public", pt: "pública" }, code: "200" },
    },
    key: {
      color: "#C9B8FF",
      allowed: true,
      key: true,
      status: { en: "200 OK · key-auth found consumer mobile-app", pt: "200 OK · key-auth reconheceu o consumidor mobile-app" },
      log: { method: "GET", path: "/api/", note: { en: "X-API-Key ✓", pt: "X-API-Key ✓" }, code: "200" },
    },
    denied: {
      color: "#FF8B5E",
      allowed: false,
      key: false,
      status: { en: "401 Unauthorized · no key, the gate stays shut", pt: "401 Unauthorized · sem chave, a cancela não abre" },
      log: { method: "GET", path: "/api/", note: { en: "no key", pt: "sem chave" }, code: "401" },
    },
  };

  const PACKET_PIXELS = ["CCCCCC", "CKCCKC", "CCKKCC", "CCCCCC"];
  const KEY_PIXELS = ["EE....", "EEEEEE", "EE..E."];

  function hexToRgba(hex, alpha) {
    const clean = hex.replace("#", "");
    const n = parseInt(clean, 16);
    return `rgba(${(n >> 16) & 255},${(n >> 8) & 255},${n & 255},${alpha})`;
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
    let progress = 0.95;

    const LOOP_MS = 5200;
    const AUTO_MS = LOOP_MS * 2;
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
      const gap = Math.round((height - topY - bottom - nodeH) / 2);
      const cx = Math.round(width / 2);
      // The middle row lines up exactly with the gateway, so its path is straight.
      const cy = topY + gap + Math.round(nodeH / 2);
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
      const ey = L.cy + (i - 1) * Math.round(L.centerH / 4);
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
      const sy = L.cy + (j - 1) * Math.round(L.centerH / 4);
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

    // Paths are axis-aligned, so they are drawn as whole-pixel rectangles (crisp, no blur).
    function strokePath(points, color, lineWidth, alpha) {
      const w = Math.max(1, Math.round(lineWidth));
      const off = Math.floor(w / 2);
      ctx.save();
      ctx.globalAlpha = alpha;
      ctx.fillStyle = color;
      for (let i = 1; i < points.length; i += 1) {
        const a = points[i - 1];
        const b = points[i];
        const x = Math.round(Math.min(a.x, b.x)) - off;
        const y = Math.round(Math.min(a.y, b.y)) - off;
        ctx.fillRect(x, y, Math.round(Math.abs(b.x - a.x)) + w, Math.round(Math.abs(b.y - a.y)) + w);
      }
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
      ctx.globalAlpha = dim ? 0.8 : 1;
      ctx.fillStyle = active ? hexToRgba(color, 0.09) : "#2a201a";
      ctx.fillRect(Math.round(x) + 0.5, Math.round(y) + 0.5, Math.round(w) - 1, Math.round(h) - 1);
      ctx.strokeStyle = active ? color : "#6b5646";
      ctx.lineWidth = active ? 1.4 : 1;
      ctx.strokeRect(Math.round(x) + 0.5, Math.round(y) + 0.5, Math.round(w) - 1, Math.round(h) - 1);
      if (active) {
        ctx.fillStyle = color;
        ctx.fillRect(Math.round(x) + 8, Math.round(y + h / 2) - 2, 4, 4);
      }
      ctx.fillStyle = active ? "#fff4dc" : "#ecdcc2";
      ctx.font = `${L.compact ? 11 : 13}px ${MONO}`;
      ctx.textAlign = "center";
      ctx.textBaseline = "middle";
      ctx.fillText(label, x + w / 2 + (active ? 4 : 0), y + h / 2 + 0.5);
      ctx.restore();
    }

    // Split a polyline at fraction t (by length): returns the travelled part.
    function pathSlice(points, t) {
      const end = pathPoint(points, t);
      const out = [points[0]];
      let total = 0;
      const lens = [];
      for (let i = 1; i < points.length; i += 1) {
        const len = Math.hypot(points[i].x - points[i - 1].x, points[i].y - points[i - 1].y);
        lens.push(len);
        total += len;
      }
      let distance = Math.max(0, Math.min(1, t)) * total;
      for (let i = 0; i < lens.length; i += 1) {
        if (distance <= lens[i]) break;
        distance -= lens[i];
        out.push(points[i + 1]);
      }
      out.push(end);
      return out;
    }

    // A request is a pixel packet with a short trail that follows the path corners.
    function drawPacket(points, t, color, unit) {
      if (t < 0 || t > 1) return;
      ctx.save();
      const total = points.reduce((sum, pt, i) => (i ? sum + Math.hypot(pt.x - points[i - 1].x, pt.y - points[i - 1].y) : 0), 0) || 1;
      for (let k = 3; k >= 1; k -= 1) {
        const back = t - (k * unit * 2.2) / total;
        if (back < 0) continue;
        const bp = pathPoint(points, back);
        ctx.globalAlpha = 0.2 * (4 - k);
        ctx.fillStyle = color;
        ctx.fillRect(Math.round(bp.x) - Math.floor(unit / 2), Math.round(bp.y) - Math.floor(unit / 2), unit, unit);
      }
      const pos = pathPoint(points, t);
      const size = unit * 2;
      ctx.globalAlpha = 1;
      ctx.fillStyle = "#150d08";
      ctx.fillRect(Math.round(pos.x) - size / 2 - 1, Math.round(pos.y) - size / 2 - 1, size + 2, size + 2);
      ctx.fillStyle = color;
      ctx.fillRect(Math.round(pos.x) - size / 2, Math.round(pos.y) - size / 2, size, size);
      ctx.restore();
    }

    function drawBurst(x, y, color) {
      const pattern = ["X...X", ".X.X.", "..X..", ".X.X.", "X...X"];
      const cell = 2;
      ctx.save();
      ctx.fillStyle = color;
      pattern.forEach((row, ry) => {
        for (let rx = 0; rx < row.length; rx += 1) {
          if (row[rx] === "X") {
            ctx.fillRect(Math.round(x + (rx - 2) * cell), Math.round(y + (ry - 2) * cell), cell, cell);
          }
        }
      });
      ctx.restore();
    }

    const span = (p, a, b) => Math.max(0, Math.min(1, (p - a) / (b - a)));
    const OK = "#3DDC97";

    function draw(p) {
      if (!width || !height) return;
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, width, height);

      const sc = SCENARIOS[current];
      const L = layoutBox();
      const blocked = sc.blocked;
      const unit = L.compact ? 2 : 3;

      // Column headings.
      ctx.font = `12px ${MONO}`;
      ctx.fillStyle = "#cdb99b";
      ctx.textBaseline = "middle";
      ctx.textAlign = "left";
      ctx.fillText(t("CLIENTS", "CLIENTES"), L.leftX, 20);
      ctx.textAlign = "center";
      ctx.fillText("GATEWAY", L.cx, 20);
      ctx.textAlign = "right";
      ctx.fillText("UPSTREAMS", L.rightX + L.nodeW, 20);

      // Base connections, drawn as stepped pixel traces.
      for (let i = 0; i < CLIENTS.length; i += 1) strokePath(clientEdge(L, i), "#FFFFFF", 1, 0.3);
      for (let j = 0; j < UPSTREAMS.length; j += 1) strokePath(upstreamEdge(L, j), "#FFFFFF", 1, 0.3);

      const e1 = clientEdge(L, sc.client);
      const e2 = sc.upstream === null ? null : upstreamEdge(L, sc.upstream);

      // Timeline (fractions of one loop).
      //  allowed: 0-.26 client→gw · .26-.40 plugins · .40-.58 gw→upstream · .58-.64 upstream
      //           .64-.78 response upstream→gw · .78-.92 gw→client · hold
      //  blocked: 0-.26 client→gw · .26-.40 plugins stop it · .40-.56 429 back to client · hold
      const tIn = span(p, 0, 0.26);
      const tOut = span(p, 0.4, 0.58);
      const tBack2 = span(p, 0.64, 0.78);
      const tBack1 = blocked ? span(p, 0.4, 0.56) : span(p, 0.78, 0.92);

      // Dim full route, then the travelled part lit.
      strokePath(e1, sc.color, 1, 0.3);
      if (e2) strokePath(e2, sc.color, 1, 0.3);
      if (tIn > 0) strokePath(pathSlice(e1, tIn), sc.color, 2, 0.95);
      if (e2 && tOut > 0) strokePath(pathSlice(e2, tOut), sc.color, 2, 0.95);

      const upstreamHit = e2 && p >= 0.58 && p < 0.7;
      const clientDone = blocked ? p >= 0.56 : p >= 0.92;

      CLIENTS.forEach((name, i) => {
        const active = i === sc.client;
        drawNode(L, L.leftX, L.rowTop(i), L.nodeW, L.nodeH, name, active, clientDone && active ? (blocked ? sc.color : OK) : sc.color, !active);
      });
      UPSTREAMS.forEach((name, j) => {
        const active = sc.upstream === j;
        drawNode(L, L.rightX, L.rowTop(j), L.nodeW, L.nodeH, name, active, upstreamHit ? OK : sc.color, sc.upstream === null ? true : !active);
      });

      // Gateway box with stepped pixel corners.
      const working = p >= 0.26 && p < 0.4;
      const rejecting = blocked && p >= 0.36 && p < 0.6;
      const frameColor = rejecting || working ? sc.color : "#ffb52e";
      const px = Math.round(L.gx);
      const py = Math.round(L.gy);
      const pw = Math.round(L.centerW);
      const ph = Math.round(L.centerH);
      const notch = 4;
      ctx.save();
      ctx.fillStyle = "#46330f";
      ctx.fillRect(px + notch, py, pw - notch * 2, ph);
      ctx.fillRect(px, py + notch, pw, ph - notch * 2);
      ctx.fillStyle = frameColor;
      ctx.fillRect(px + notch, py, pw - notch * 2, 2);
      ctx.fillRect(px + notch, py + ph - 2, pw - notch * 2, 2);
      ctx.fillRect(px, py + notch, 2, ph - notch * 2);
      ctx.fillRect(px + pw - 2, py + notch, 2, ph - notch * 2);
      ctx.fillRect(px + 2, py + 2, 2, 2);
      ctx.fillRect(px + pw - 4, py + 2, 2, 2);
      ctx.fillRect(px + 2, py + ph - 4, 2, 2);
      ctx.fillRect(px + pw - 4, py + ph - 4, 2, 2);
      // Plugin ticks: one pixel per plugin, lit as the request (or the response) passes.
      const plugins = sc.chain.filter((c) => c.phase === "req" || c.phase === "res");
      const reqCount = plugins.filter((c) => c.phase === "req").length;
      const steps = plugins.length;
      const tickW = 4;
      const tickGap = 3;
      const ticksX = Math.round(L.cx - (steps * tickW + (steps - 1) * tickGap) / 2);
      const ticksY = py + ph - 11;
      plugins.forEach((item, s) => {
        const lit = item.phase === "req" ? p >= 0.26 + ((s + 1) / reqCount) * 0.14 : !blocked && p >= 0.78;
        ctx.fillStyle = item.fail && lit ? sc.color : lit ? OK : "#6b5646";
        ctx.fillRect(ticksX + s * (tickW + tickGap), ticksY, tickW, 4);
      });
      ctx.fillStyle = "#fff4dc";
      ctx.textAlign = "center";
      ctx.textBaseline = "middle";
      ctx.font = `500 ${L.compact ? 11 : 13}px ${MONO}`;
      ctx.fillText("olhy-gateway", L.cx, py + 18);
      ctx.restore();

      // Packets.
      if (p < 0.26) drawPacket(e1, tIn, sc.color, unit);
      if (!blocked && e2) {
        // Inside the gateway the packet is "absorbed" while the plugin ticks light up.
        if (p >= 0.4 && p < 0.58) drawPacket(e2, tOut, sc.color, unit);
        if (p >= 0.64 && p < 0.78) drawPacket(e2, 1 - tBack2, OK, unit);
        if (p >= 0.78 && p < 0.92) drawPacket(e1, 1 - tBack1, OK, unit);
      } else if (blocked) {
        const gateIn = e1[e1.length - 1];
        if (p >= 0.34 && p < 0.5) drawBurst(gateIn.x - 8, gateIn.y, sc.color);
        if (p >= 0.4 && p < 0.56) drawPacket(e1, 1 - tBack1, sc.color, unit);
      }

      // Status badge appears only when the answer reaches the client.
      if (clientDone) {
        const statusLabel = blocked ? "429" : "200 OK";
        const badgeColor = blocked ? sc.color : OK;
        ctx.font = `12px ${MONO}`;
        const tw = ctx.measureText(statusLabel).width + 14;
        const bh = 18;
        const bx = L.cx - tw / 2;
        const by = L.gy - 29;
        ctx.fillStyle = "#150d08";
        ctx.fillRect(Math.round(bx), Math.round(by), Math.round(tw), bh);
        ctx.strokeStyle = badgeColor;
        ctx.lineWidth = 1;
        ctx.strokeRect(Math.round(bx) + 0.5, Math.round(by) + 0.5, Math.round(tw) - 1, bh - 1);
        ctx.fillStyle = badgeColor;
        ctx.textAlign = "center";
        ctx.textBaseline = "middle";
        ctx.fillText(statusLabel, L.cx, by + bh / 2 + 0.5);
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

    // Each log line lights up when the packet reaches that step.
    function syncLog(p) {
      if (!logNode) return;
      const lines = logNode.children;
      const last = SCENARIOS[current].blocked ? 0.56 : 0.92;
      for (let i = 0; i < lines.length; i += 1) {
        const at = lines.length > 1 ? (i / (lines.length - 1)) * last : 0;
        lines[i].classList.toggle("is-pending", p < at);
      }
    }

    function selectScenario(id, byUser) {
      if (!SCENARIOS[id]) return;
      current = id;
      if (byUser) manual = true;
      loopStart = 0;
      switchAt = 0;
      renderScenarioText();
      if (reduceMotion.matches) {
        progress = 0.95;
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
      syncLog(progress);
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
    const sprite = globalThis.OLHY_GUARA;
    if (!canvas || !sprite) return null;
    const ctx = canvas.getContext("2d");
    const wrap = canvas.parentElement;
    const statusNode = $("#guara-status");
    const logNode = $("#gate-log");
    const controls = $(".guardian-controls");
    const buttons = controls ? $$(".pixel-btn", controls) : [];

    const S = 4;
    const COLS = 64;
    const ROWS = 44;
    const GROUND = 40;
    const WOLF_X = 2;
    const WOLF_Y = 2;
    const POST_X = 41;
    const PIVOT_Y = 35;
    const BAR_LEN = 20;
    const PACKET_Y = 36;
    const STOP_X = 36;
    canvas.width = COLS * S;
    canvas.height = ROWS * S;

    function bake(rows) {
      const layer = document.createElement("canvas");
      layer.width = canvas.width;
      layer.height = canvas.height;
      const lctx = layer.getContext("2d");
      rows.forEach((row, y) => {
        for (let x = 0; x < row.length; x += 1) {
          const color = sprite.colors[row[x]];
          if (!color) continue;
          lctx.fillStyle = color;
          lctx.fillRect((x + WOLF_X) * S, (y + WOLF_Y) * S, S, S);
        }
      });
      return layer;
    }
    const wolfSit = bake(sprite.sit);
    const wolfPoint = bake(sprite.point);
    const eyes = [];
    sprite.sit.forEach((row, y) => {
      for (let x = 0; x < row.length; x += 1) if (row[x] === "E") eyes.push([x + WOLF_X, y + WOLF_Y]);
    });

    let currentRoute = "public";
    let shot = null;
    let raf = 0;
    let visible = true;
    let lastShot = performance.now();
    const history = [];

    const put = (x, y, color, alpha = 1) => {
      ctx.globalAlpha = alpha;
      ctx.fillStyle = color;
      ctx.fillRect(Math.round(x) * S, Math.round(y) * S, S, S);
      ctx.globalAlpha = 1;
    };

    function drawGround() {
      ctx.fillStyle = "#8a3f14";
      ctx.fillRect(0, GROUND * S, COLS * S, (ROWS - GROUND) * S);
      ctx.fillStyle = "#3f7d3a";
      ctx.fillRect(0, GROUND * S, COLS * S, S);
      for (let x = 0; x < COLS; x += 1) {
        if ((x * 7) % 11 === 0) put(x, GROUND + 2, "#6f3010");
        if ((x * 5) % 13 === 0) put(x, GROUND + 3, "#6f3010");
      }
    }

    function drawPortal(now, flashColor, flash) {
      // Doorway.
      ctx.fillStyle = "#0C2028";
      ctx.fillRect(45 * S, 6 * S, 16 * S, 34 * S);
      ctx.fillRect(47 * S, 4 * S, 12 * S, 2 * S);
      ctx.fillStyle = "#123440";
      ctx.fillRect(52 * S, 6 * S, 2 * S, 34 * S);
      if (flash > 0) {
        ctx.globalAlpha = Math.min(0.55, flash);
        ctx.fillStyle = flashColor;
        ctx.fillRect(45 * S, 6 * S, 16 * S, 34 * S);
        ctx.globalAlpha = 1;
      }
      // Stepped frame.
      ctx.fillStyle = "#fff4dc";
      ctx.fillRect(44 * S, 6 * S, S, 34 * S);
      ctx.fillRect(61 * S, 6 * S, S, 34 * S);
      ctx.fillRect(45 * S, 5 * S, 2 * S, S);
      ctx.fillRect(59 * S, 5 * S, 2 * S, S);
      ctx.fillRect(47 * S, 3 * S, 12 * S, S);
      ctx.fillRect(46 * S, 4 * S, S, S);
      ctx.fillRect(59 * S, 4 * S, S, S);
      ctx.fillStyle = "#d8b98a";
      ctx.fillRect(45 * S, 6 * S, S, 34 * S);
      ctx.fillRect(60 * S, 6 * S, S, 34 * S);
      put(52, 2, "#3DDC97");
      put(53, 2, "#3DDC97");
      // Slow twinkle inside the doorway (stops with reduced motion).
      const phase = reduceMotion.matches ? 0 : Math.floor(now / 520);
      [[48, 10], [57, 14], [49, 19], [56, 24], [48, 29], [57, 33]].forEach(([x, y], i) => {
        if ((phase + i) % 3 === 0) put(x, y, "#7CE7FF", 0.8);
      });
    }

    // Boom barrier: angle 0 = shut (horizontal), 1 = open (vertical).
    function drawBarrier(open, alert) {
      ctx.fillStyle = "#1b1411";
      ctx.fillRect(POST_X * S, (PIVOT_Y - 1) * S, 2 * S, (GROUND - PIVOT_Y + 1) * S);
      ctx.fillStyle = "#6b5646";
      ctx.fillRect((POST_X - 1) * S, (GROUND - 1) * S, 4 * S, S);
      const angle = (open * Math.PI) / 2;
      for (let i = 2; i <= BAR_LEN + 1; i += 1) {
        const x = POST_X + 1 + Math.cos(angle) * i;
        const y = PIVOT_Y - Math.sin(angle) * i;
        const stripe = Math.floor(i / 3) % 2 === 0;
        const color = stripe ? (alert ? "#FF8B5E" : "#E5484D") : "#fff4dc";
        put(x, y, color);
        put(x, y + 1, color);
      }
      put(POST_X, PIVOT_Y, "#fff4dc");
      put(POST_X + 1, PIVOT_Y, "#fff4dc");
    }

    function drawPacket(x, color, alpha, withKey) {
      PACKET_PIXELS.forEach((row, ry) => {
        for (let rx = 0; rx < row.length; rx += 1) {
          put(x + rx, PACKET_Y + ry, row[rx] === "C" ? color : "#0B0B0C", alpha);
        }
      });
      if (withKey) {
        KEY_PIXELS.forEach((row, ry) => {
          for (let rx = 0; rx < row.length; rx += 1) {
            if (row[rx] === "E") put(x + rx, PACKET_Y - 4 + ry, "#FFD04A", alpha);
          }
        });
      }
    }

    function drawBurst(xCell, yCell, color, alpha) {
      ["X...X", ".X.X.", "..X..", ".X.X.", "X...X"].forEach((row, ry) => {
        for (let rx = 0; rx < row.length; rx += 1) {
          if (row[rx] === "X") put(xCell + rx - 2, yCell + ry - 2, color, alpha);
        }
      });
    }

    function drawWolf(now, pointing) {
      ctx.drawImage(pointing ? wolfPoint : wolfSit, 0, 0);
      const blink = !reduceMotion.matches && now % 4300 > 4150;
      if (blink) eyes.forEach(([x, y]) => put(x, y, "#D9772F"));
    }

    const ease = (v) => 1 - Math.pow(1 - Math.max(0, Math.min(1, v)), 3);
    const span = (p, a, b) => (p - a) / (b - a);

    // One frame of a shot at progress p (0..1).
    function paint(now, routeId, p) {
      const route = GUARDIAN_ROUTES[routeId];
      ctx.clearRect(0, 0, canvas.width, canvas.height);
      drawGround();

      let open = 0;
      let flash = 0;
      let pointing = false;
      let packetX = -7;
      let packetAlpha = 1;
      let burst = 0;
      let alert = false;

      if (p !== null) {
        packetX = -7 + ease(span(p, 0, 0.42)) * (STOP_X + 7);
        if (route.allowed) {
          pointing = p > 0.3 && p < 0.86;
          open = p < 0.6 ? ease(span(p, 0.32, 0.46)) : 1 - ease(span(p, 0.8, 0.94));
          if (p > 0.46) packetX = STOP_X + ease(span(p, 0.46, 0.72)) * 16;
          packetAlpha = p > 0.62 ? Math.max(0, 1 - span(p, 0.62, 0.74)) : 1;
          flash = Math.max(0, 1 - Math.abs(p - 0.7) / 0.14) * 0.5;
        } else {
          alert = p > 0.42 && p < 0.8;
          if (p > 0.44) {
            burst = Math.max(0, 1 - span(p, 0.44, 0.7));
            packetX = STOP_X - ease(span(p, 0.44, 0.62)) * 7;
            packetAlpha = Math.max(0, 1 - span(p, 0.62, 0.9));
          }
        }
      }

      drawPortal(now, route.color, flash);
      if (packetAlpha > 0 && packetX > -7) drawPacket(packetX, route.color, packetAlpha, route.key);
      drawBarrier(open, alert);
      drawWolf(now, pointing);
      if (burst > 0) drawBurst(STOP_X + 7, PACKET_Y + 1, route.color, burst);
    }

    function paintStill(routeId) {
      paint(performance.now(), routeId, GUARDIAN_ROUTES[routeId].allowed ? 0.5 : 0.5);
    }

    function renderLog() {
      if (!logNode) return;
      logNode.innerHTML = history
        .map((entry) => {
          const route = GUARDIAN_ROUTES[entry.route];
          const l = route.log;
          const note = currentLang === "pt" ? l.note.pt : l.note.en;
          const cls = l.code === "200" ? "is-ok" : "is-err";
          return `<li><span class="gl-method">${l.method}</span><span class="gl-path">${escapeHtml(l.path)}</span><span class="gl-note">${escapeHtml(note)}</span><span class="gl-code ${cls}">${l.code}</span></li>`;
        })
        .join("");
    }

    function record(routeId) {
      history.unshift({ route: routeId });
      if (history.length > 5) history.length = 5;
      renderLog();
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
      if (!GUARDIAN_ROUTES[routeId]) return;
      if (!ambient) {
        currentRoute = routeId;
        setRouteUI();
      }
      record(routeId);
      lastShot = performance.now();
      if (reduceMotion.matches) {
        paintStill(routeId);
        return;
      }
      shot = { route: routeId, start: performance.now() };
      if (!raf) startLoop();
    }

    const SHOT_MS = 3600;

    function frame(now) {
      if (!visible || document.hidden) {
        raf = 0;
        return;
      }
      if (shot) {
        const p = (now - shot.start) / SHOT_MS;
        if (p >= 1) shot = null;
        else paint(now, shot.route, p);
      }
      if (!shot) {
        paint(now, currentRoute, null);
        if (now - lastShot > 2400) launch(currentRoute, true);
      }
      raf = window.requestAnimationFrame(frame);
    }

    function startLoop() {
      if (raf) return;
      if (reduceMotion.matches) {
        paintStill(currentRoute);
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
    canvas.addEventListener("click", () => {
      const order = ["public", "key", "denied"];
      launch(order[(order.indexOf(currentRoute) + 1) % order.length]);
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
          paintStill(currentRoute);
        } else {
          startLoop();
        }
      });
    }

    setRouteUI();
    record("denied");
    record("key");
    record("public");
    paintStill(currentRoute);
    startLoop();

    return {
      refresh() {
        setRouteUI();
        renderLog();
        if (reduceMotion.matches) paintStill(currentRoute);
      },
    };
  }

  /* ------------------------------ Feature demos ------------------------------ */
  // The rate-limit card fills like a health bar until the 61st request gets 429;
  // the balancer card pings the healthy targets the way active checks do.

  function initFeatureDemos() {
    const bar = $("#limit-bar");
    const count = $("#limit-count");
    const board = bar ? bar.closest(".limit-board") : null;
    const segments = bar ? $$("i", bar) : [];
    const pings = $$(".health-dot[data-ping]");
    if (!bar || !count || !board) return;
    const LIMIT = 60;
    let used = 59;
    let timer = 0;

    function paint() {
      const full = used > LIMIT;
      const lit = Math.min(segments.length, Math.ceil((Math.min(used, LIMIT) / LIMIT) * segments.length));
      segments.forEach((seg, i) => seg.classList.toggle("is-on", i < lit));
      bar.classList.toggle("is-full", full);
      board.classList.toggle("is-full", full);
      count.textContent = full ? t("429 · 0 left", "429 · 0 restantes") : `${used} / ${LIMIT}`;
    }

    let tick = 0;
    function step() {
      tick += 1;
      if (used > LIMIT) used = 0;
      else used += used >= 54 ? 1 : 6;
      paint();
      if (pings.length) {
        const dot = pings[tick % pings.length];
        dot.classList.add("is-ping");
        window.setTimeout(() => dot.classList.remove("is-ping"), 260);
      }
      timer = window.setTimeout(step, used > LIMIT ? 1400 : used >= 54 ? 420 : 160);
    }

    paint();
    if (reduceMotion.matches || !("IntersectionObserver" in window)) return;
    new IntersectionObserver((entries) => {
      if (entries[0].isIntersecting) {
        if (!timer) step();
      } else if (timer) {
        window.clearTimeout(timer);
        timer = 0;
      }
    }).observe(board);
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
      $$("#pipeline li[data-plugin]").forEach((li) => li.classList.toggle("is-active", li.dataset.plugin === id));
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
    simApi = initSimulator();
    guardianApi = initGuardian();
    initFeatureDemos();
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
