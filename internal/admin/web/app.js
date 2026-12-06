/* Olhy Gateway console. Vanilla ES module: no build step, no external code. */

const state = {
  token: sessionStorage.getItem("olhy_admin_token") || "",
  view: "overview",
  brand: { title: "Olhy Gateway", logo_text: "OLHY", accent: "#0b6b4f" },
  errors: { q: "", status: "", level: "" },
  configYaml: "",
  busy: false,
};

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));

function esc(value) {
  return String(value ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

function fmtNum(n) {
  if (typeof n !== "number" || Number.isNaN(n)) return "0";
  return new Intl.NumberFormat("pt-BR").format(n);
}

function fmtDate(value) {
  if (!value) return "—";
  const d = new Date(value);
  if (Number.isNaN(d.getTime()) || d.getFullYear() < 2000) return "—";
  return d.toLocaleString("pt-BR");
}

function fmtUptime(seconds) {
  if (!seconds || seconds < 0) return "—";
  const s = Math.floor(seconds);
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  return `${m}m ${s % 60}s`;
}

function shortId(value) {
  if (!value) return "—";
  return String(value).length > 14 ? String(value).slice(0, 12) + "…" : String(value);
}

let toastTimer = null;
function toast(message, isError = false) {
  const node = $("#toast");
  node.textContent = message;
  node.classList.toggle("is-error", isError);
  node.classList.remove("is-hidden");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => node.classList.add("is-hidden"), 4200);
}

async function api(path, options = {}) {
  const headers = { Accept: "application/json", ...(options.headers || {}) };
  if (state.token) headers.Authorization = `Bearer ${state.token}`;
  let body = options.body;
  if (body !== undefined && typeof body !== "string") {
    headers["Content-Type"] = "application/json";
    body = JSON.stringify(body);
  }
  const res = await fetch(path, { ...options, headers, body, cache: "no-store" });
  const contentType = res.headers.get("Content-Type") || "";
  let payload = null;
  if (contentType.includes("application/json")) {
    payload = await res.json().catch(() => null);
  } else {
    payload = await res.text();
  }
  if (!res.ok) {
    const message = (payload && payload.error) || (typeof payload === "string" && payload.trim()) || `HTTP ${res.status}`;
    const err = new Error(message);
    err.status = res.status;
    throw err;
  }
  return payload;
}

function setBrand(brand) {
  if (!brand) return;
  state.brand = { ...state.brand, ...brand };
  document.title = state.brand.title || "Olhy Gateway";
  if (brand.accent) {
    document.documentElement.style.setProperty("--accent", brand.accent);
  }
  const logo = state.brand.logo_text || "OLHY";
  const loginLogo = $("#login-logo");
  const sideLogo = $("#side-logo");
  if (loginLogo) loginLogo.textContent = logo;
  if (sideLogo) sideLogo.textContent = logo;
  const loginTitle = $("#login-title");
  if (loginTitle) loginTitle.textContent = state.brand.title || "Olhy Gateway";
}

function loading(text = "Carregando…") {
  return `<div class="loading"><span class="spinner" aria-hidden="true"></span><span>${esc(text)}</span></div>`;
}

function errorBox(err) {
  return `<div class="panel"><div class="panel-body"><p class="form-error" role="alert">${esc(err.message || "Falha ao carregar")}</p><button class="btn" data-action="retry" type="button">Tentar novamente</button></div></div>`;
}

/* ------------------------------ Boot ------------------------------ */

async function boot() {
  try {
    const brand = await api("/api/v1/public/ui");
    setBrand(brand);
  } catch {
    /* console still works with defaults */
  }

  let status = null;
  if (state.token) {
    try {
      status = await api("/api/v1/status");
    } catch (err) {
      if (err.status === 401) {
        sessionStorage.removeItem("olhy_admin_token");
        state.token = "";
      }
    }
  } else {
    try {
      status = await api("/api/v1/status");
    } catch {
      status = null;
    }
  }
  if (status && status.auth && !state.token) {
    showLogin();
    return;
  }
  showApp();
}

function showLogin() {
  $("#login").classList.remove("is-hidden");
  $("#app").classList.add("is-hidden");
  const input = $("#login-token");
  input.focus();
}

function showApp() {
  $("#login").classList.add("is-hidden");
  $("#app").classList.remove("is-hidden");
  renderView(state.view);
}

/* ------------------------------ Navigation ------------------------------ */

const VIEWS = {
  overview: { label: "Visão geral", eyebrow: "Gateway", render: renderOverview },
  routes: { label: "Rotas", eyebrow: "Tráfego", render: renderRoutes },
  services: { label: "Serviços", eyebrow: "Tráfego", render: renderServices },
  upstreams: { label: "Upstreams", eyebrow: "Tráfego", render: renderUpstreams },
  consumers: { label: "Consumidores", eyebrow: "Acesso", render: renderConsumers },
  plugins: { label: "Plugins", eyebrow: "Acesso", render: renderPlugins },
  errors: { label: "Erros", eyebrow: "Telemetria", render: renderErrors },
  config: { label: "Configuração", eyebrow: "Controle", render: renderConfig },
  appearance: { label: "Aparência", eyebrow: "Console", render: renderAppearance },
};

function renderView(name) {
  state.view = VIEWS[name] ? name : "overview";
  for (const btn of $$(".nav-item")) {
    btn.classList.toggle("is-active", btn.dataset.view === state.view);
  }
  const view = VIEWS[state.view];
  $("#page-title").textContent = view.label;
  $("#page-eyebrow").textContent = view.eyebrow;
  const container = $("#view");
  container.innerHTML = loading();
  view.render(container).catch((err) => {
    container.innerHTML = errorBox(err);
  });
}

async function renderOverview(container) {
  const [overview, health] = await Promise.allSettled([
    api("/api/v1/overview"),
    api("/api/v1/upstreams"),
  ]);
  if (overview.status === "rejected") throw overview.reason;
  const o = overview.value;
  const metrics = o.metrics || {};
  const targets = o.targets || {};
  const telemetry = o.telemetry || {};
  const status = o.status || {};

  const healthPill = $("#health-pill");
  healthPill.textContent = "operacional";
  healthPill.className = "pill pill-ok";

  const cards = [
    { label: "Requisições", value: fmtNum(metrics.requests_total), sub: "desde o início do processo" },
    { label: "Erros de upstream", value: fmtNum(metrics.upstream_errors), sub: "falhas de transporte e plugins" },
    { label: "Em voo", value: fmtNum(metrics.in_flight), sub: "requisições em processamento" },
    { label: "Alvos saudáveis", value: `${fmtNum(targets.healthy)}/${fmtNum(targets.total)}`, sub: `${fmtNum(targets.ejected)} ejetados` },
  ];

  const rows = [
    ["Versão", o.version || "—"],
    ["Build", status.build_id ? String(status.build_id) : "—"],
    ["Configuração", status.hash ? `<span class="mono-tag">${esc(status.hash)}</span>` : "—"],
    ["Origem", status.source ? `<span class="mono-tag">${esc(status.source)}</span>` : "somente memória"],
    ["Aplicada em", fmtDate(status.applied_at)],
    ["Uptime", fmtUptime(o.uptime_s)],
    ["Persistência", status.persist ? "arquivo habilitado" : "somente leitura do arquivo"],
  ];

  const telemetryRows = [
    ["Captura", telemetry.enabled ? "ativa" : "desligada"],
    ["Erros armazenados", fmtNum(telemetry.total)],
    ["Último erro", fmtDate(telemetry.last_error)],
  ];

  container.innerHTML = `
    <div class="grid grid-4">
      ${cards.map((c) => `
        <article class="card">
          <p class="card-label">${esc(c.label)}</p>
          <p class="card-value">${esc(c.value)}</p>
          <p class="card-sub">${esc(c.sub)}</p>
        </article>`).join("")}
    </div>
    <div class="grid grid-2 mt-16">
      <section class="panel">
        <div class="panel-head"><h2>Controle</h2></div>
        <div class="panel-body">
          <dl class="kv">${rows.map(([k, v]) => `<dt>${esc(k)}</dt><dd>${v}</dd>`).join("")}</dl>
        </div>
      </section>
      <section class="panel">
        <div class="panel-head"><h2>Telemetria de erros</h2><a class="link-button" href="#" data-nav="errors">ver erros</a></div>
        <div class="panel-body">
          <dl class="kv">${telemetryRows.map(([k, v]) => `<dt>${esc(k)}</dt><dd>${esc(v)}</dd>`).join("")}</dl>
          <p class="small muted mt-14">Requisições com status 4xx são capturadas apenas se <code class="inline">telemetry.capture_4xx</code> estiver ativo.</p>
        </div>
      </section>
    </div>
    <div class="grid grid-2 mt-16">
      <section class="panel">
        <div class="panel-head"><h2>Saúde dos upstreams</h2></div>
        <div class="panel-body" id="upstream-health">${loading("Lendo alvos…")}</div>
      </section>
      <section class="panel">
        <div class="panel-head"><h2>Contadores</h2></div>
        <div class="panel-body">
          <dl class="kv">
            <dt>Cache</dt><dd>${fmtNum(metrics.cache_events)} eventos</dd>
            <dt>Rate limit</dt><dd>${fmtNum(metrics.rate_limited)} bloqueios</dd>
            <dt>Circuit breaker</dt><dd>${fmtNum(metrics.circuit_open)} aberturas</dd>
            <dt>Recargas de config</dt><dd>${fmtNum(metrics.config_reloads)}</dd>
            <dt>Erros de config</dt><dd>${fmtNum(metrics.config_errors)}</dd>
          </dl>
        </div>
      </section>
    </div>
  `;

  container.querySelectorAll("[data-nav]").forEach((node) => {
    node.addEventListener("click", (event) => {
      event.preventDefault();
      renderView(node.dataset.nav);
    });
  });

  const healthContainer = $("#upstream-health");
  if (health.status === "fulfilled") {
    const ups = health.value.upstreams || [];
    if (!ups.length) {
      healthContainer.innerHTML = `<p class="empty">Nenhum upstream configurado.</p>`;
    } else {
      healthContainer.innerHTML = ups
        .map((up) => {
          const targets = up.targets || [];
          const list = targets
            .map((t) => {
              const cls = t.healthy ? "pill pill-ok" : "pill pill-danger";
              const label = t.healthy ? "saudável" : t.ejected ? "ejetado" : "fora";
              return `<li class="target-row">
                <span class="mono truncate">${esc(t.url)}</span>
                <span class="${cls}">${esc(label)}</span>
              </li>`;
            })
            .join("");
          return `<div class="mb-14">
            <div class="row-between">
              <strong>${esc(up.name)}</strong>
              <span class="small muted">${esc(up.algorithm || "")} · ${fmtNum(up.healthy)}/${fmtNum(targets.length)}</span>
            </div>
            <ul class="plain-list">${list || '<li class="empty">sem alvos</li>'}</ul>
          </div>`;
        })
        .join("");
    }
  } else {
    healthContainer.innerHTML = `<p class="empty">Não foi possível ler os alvos.</p>`;
  }
}

/* ------------------------------ Routes ------------------------------ */

async function renderRoutes(container) {
  const data = await api("/api/v1/routes");
  const routes = data.routes || [];
  if (!routes.length) {
    container.innerHTML = emptyState("Nenhuma rota configurada", "Adicione rotas em Configuração para começar a encaminhar tráfego.");
    return;
  }
  container.innerHTML = `
    <div class="panel">
      <div class="panel-head"><h2>${fmtNum(routes.length)} rota(s)</h2><a class="link-button" href="#" data-nav="config">editar configuração</a></div>
      <div class="table-wrap">
        <table>
          <thead><tr><th>Rota</th><th>Serviço</th><th>Caminhos</th><th>Métodos</th><th>Acesso</th><th>Plugins efetivos</th></tr></thead>
          <tbody>
            ${routes.map((r) => `
              <tr>
                <td><div class="stack"><strong>${esc(r.name)}</strong><span class="mono">${esc((r.hosts || []).join(", ") || "*")}</span></div></td>
                <td><span class="mono-tag">${esc(r.service)}</span></td>
                <td>${(r.paths || []).map((p) => `<span class="mono-tag">${esc(p)}</span>`).join(" ") || "—"}</td>
                <td>${(r.methods || []).map((m) => `<span class="mono-tag">${esc(m)}</span>`).join(" ") || "<span class=\"muted\">todos</span>"}</td>
                <td><span class="pill ${r.private ? "pill-warn" : "pill-neutral"}">${r.private ? "privada" : "pública"}</span></td>
                <td>${(r.effective_plugins || r.plugins || []).map((p) => `<span class="mono-tag">${esc(p)}</span>`).join(" ") || "—"}</td>
              </tr>`).join("")}
          </tbody>
        </table>
      </div>
    </div>
  `;
  bindNav(container);
}

/* ------------------------------ Services ------------------------------ */

async function renderServices(container) {
  const data = await api("/api/v1/services");
  const services = data.services || [];
  if (!services.length) {
    container.innerHTML = emptyState("Nenhum serviço configurado", "Um serviço aponta para um upstream ou URL direta.");
    return;
  }
  container.innerHTML = `
    <div class="panel">
      <div class="panel-head"><h2>${fmtNum(services.length)} serviço(s)</h2></div>
      <div class="table-wrap">
        <table>
          <thead><tr><th>Serviço</th><th>Destino</th><th>Tempos</th><th>Retries</th><th>Alvos</th><th>Plugins</th></tr></thead>
          <tbody>
            ${services.map((s) => `
              <tr>
                <td><div class="stack"><strong>${esc(s.name)}</strong><span class="mono">${esc(s.path || "/")}</span></div></td>
                <td>${s.upstream ? `<span class="mono-tag">upstream:${esc(s.upstream)}</span>` : `<span class="mono truncate">${esc(s.url)}</span>`}</td>
                <td><div class="stack small"><span>conexão ${esc(s.connect_timeout)}</span><span>leitura ${esc(s.read_timeout)}</span></div></td>
                <td>${fmtNum(s.retries)}</td>
                <td>${fmtNum(s.healthy_targets)}/${fmtNum((s.targets || []).length)}</td>
                <td>${(s.plugins || []).map((p) => `<span class="mono-tag">${esc(p)}</span>`).join(" ") || "—"}</td>
              </tr>`).join("")}
          </tbody>
        </table>
      </div>
    </div>
  `;
}

/* ------------------------------ Upstreams ------------------------------ */

async function renderUpstreams(container) {
  const data = await api("/api/v1/upstreams");
  const ups = data.upstreams || [];
  if (!ups.length) {
    container.innerHTML = emptyState("Nenhum upstream configurado", "Upstreams agrupam alvos com balanceamento e health check.");
    return;
  }
  container.innerHTML = ups
    .map((up) => {
      const targets = up.targets || [];
      return `
      <section class="panel mb-16">
        <div class="panel-head">
          <h2>${esc(up.name)}</h2>
          <span class="small muted">${esc(up.algorithm)} · ${fmtNum(up.healthy)}/${fmtNum(targets.length)} saudáveis${up.hash_on ? ` · hash em ${esc(up.hash_on)}` : ""}</span>
        </div>
        <div class="table-wrap">
          <table>
            <thead><tr><th>Alvo</th><th>Peso</th><th>Estado</th><th>Falhas</th><th>Ejetado</th></tr></thead>
            <tbody>
              ${targets.map((t) => `
                <tr>
                  <td class="mono">${esc(t.url)}</td>
                  <td>${fmtNum(t.weight)}</td>
                  <td><span class="pill ${t.healthy ? "pill-ok" : "pill-danger"}">${t.healthy ? "saudável" : "fora"}</span></td>
                  <td>${fmtNum(t.consecutive_failures)}</td>
                  <td>${t.ejected ? "sim" : "não"}</td>
                </tr>`).join("")}
            </tbody>
          </table>
        </div>
        ${up.active_checks ? `<div class="panel-body"><p class="small muted">Health check ativo acompanhando ${fmtNum(up.active_checks.length)} alvo(s).</p></div>` : ""}
      </section>`;
    })
    .join("");
}

/* ------------------------------ Consumers ------------------------------ */

async function renderConsumers(container) {
  const data = await api("/api/v1/consumers");
  const consumers = data.consumers || [];
  if (!consumers.length) {
    container.innerHTML = emptyState("Nenhum consumidor", "Consumidores guardam credenciais de key-auth, basic-auth, JWT e HMAC.");
    return;
  }
  container.innerHTML = `
    <div class="panel">
      <div class="panel-head"><h2>${fmtNum(consumers.length)} consumidor(es)</h2></div>
      <div class="table-wrap">
        <table>
          <thead><tr><th>Usuário</th><th>Custom ID</th><th>Credenciais</th><th>Plugins</th></tr></thead>
          <tbody>
            ${consumers.map((c) => `
              <tr>
                <td><div class="stack"><strong>${esc(c.username)}</strong><span class="mono">${esc((c.tags || []).join(", "))}</span></div></td>
                <td class="mono">${esc(c.custom_id || "—")}</td>
                <td>
                  ${credTag("key", c.key_auth)}
                  ${credTag("basic", c.basic_auth)}
                  ${credTag("jwt", c.jwt)}
                  ${credTag("hmac", c.hmac)}
                </td>
                <td>${(c.plugins || []).map((p) => `<span class="mono-tag">${esc(p)}</span>`).join(" ") || "—"}</td>
              </tr>`).join("")}
          </tbody>
        </table>
      </div>
    </div>
  `;
}

function credTag(label, count) {
  if (!count) return "";
  return `<span class="mono-tag">${esc(label)} × ${fmtNum(count)}</span>`;
}

/* ------------------------------ Plugins ------------------------------ */

async function renderPlugins(container) {
  const data = await api("/api/v1/plugins");
  const available = data.available || [];
  const usage = data.usage || [];
  container.innerHTML = `
    <div class="grid grid-2">
      <section class="panel">
        <div class="panel-head"><h2>Disponíveis (${fmtNum(available.length)})</h2></div>
        <div class="panel-body">
          <div class="tag-row">
            ${available.map((p) => `<span class="mono-tag">${esc(p)}</span>`).join("") || '<span class="muted">nenhum</span>'}
          </div>
        </div>
      </section>
      <section class="panel">
        <div class="panel-head"><h2>Em uso (${fmtNum(usage.length)})</h2></div>
        <div class="panel-body pad-0">
          ${usage.length
            ? `<div class="table-wrap"><table><thead><tr><th>Escopo</th><th>Plugin</th><th>Estado</th></tr></thead><tbody>
                ${usage.map((u) => `<tr><td class="mono">${esc(u.scope)}</td><td>${esc(u.name)}</td><td>${u.enabled ? '<span class="pill pill-ok">ativo</span>' : '<span class="pill pill-neutral">desligado</span>'}</td></tr>`).join("")}
              </tbody></table></div>`
            : '<p class="empty">Nenhum plugin atribuído.</p>'}
        </div>
      </section>
    </div>
  `;
}

/* ------------------------------ Errors ------------------------------ */

async function renderErrors(container) {
  container.innerHTML = `
    <div class="toolbar">
      <input type="search" id="err-q" placeholder="buscar por rota, caminho, request id…" value="${esc(state.errors.q)}" aria-label="Buscar erros">
      <select id="err-status" aria-label="Filtrar por status">
        <option value="">todos os status</option>
        <option value="400">400</option>
        <option value="401">401</option>
        <option value="403">403</option>
        <option value="404">404</option>
        <option value="408">408</option>
        <option value="429">429</option>
        <option value="500">500</option>
        <option value="502">502</option>
        <option value="503">503</option>
        <option value="504">504</option>
      </select>
      <select id="err-level" aria-label="Filtrar por nível">
        <option value="">todos os níveis</option>
        <option value="error">error</option>
        <option value="warn">warn</option>
      </select>
      <button class="btn" id="err-apply" type="button">Aplicar</button>
      <button class="btn btn-danger" id="err-clear" type="button">Limpar</button>
    </div>
    <div id="err-summary"></div>
    <div id="err-list">${loading("Lendo erros…")}</div>
  `;

  const statusSelect = $("#err-status");
  const levelSelect = $("#err-level");
  statusSelect.value = state.errors.status;
  levelSelect.value = state.errors.level;

  const load = async () => {
    const list = $("#err-list");
    list.innerHTML = loading("Lendo erros…");
    try {
      const params = new URLSearchParams({ limit: "100" });
      if (state.errors.q) params.set("q", state.errors.q);
      if (state.errors.status) params.set("status", state.errors.status);
      if (state.errors.level) params.set("level", state.errors.level);
      const data = await api(`/api/v1/telemetry/errors?${params.toString()}`);
      const entries = data.entries || [];
      const summary = data.summary || {};
      $("#err-summary").innerHTML = `
        <div class="grid grid-4 mb-16">
          <article class="card"><p class="card-label">Armazenados</p><p class="card-value">${fmtNum(summary.total ?? data.total)}</p></article>
          <article class="card"><p class="card-label">Exibindo</p><p class="card-value">${fmtNum(entries.length)}</p></article>
          <article class="card"><p class="card-label">Último erro</p><p class="card-value fs-15" data-weight="600">${esc(fmtDate(summary.last_error))}</p></article>
          <article class="card"><p class="card-label">Captura</p><p class="card-value fs-15" data-weight="600">${summary.enabled === false ? "desligada" : "ativa"}</p></article>
        </div>`;
      if (!entries.length) {
        list.innerHTML = `<div class="panel"><p class="empty">Nenhum erro capturado com estes filtros.</p></div>`;
        return;
      }
      list.innerHTML = entries
        .map((e) => {
          const cls = e.status >= 500 ? "status-5xx" : "status-4xx";
          const headers = e.headers || {};
          return `
          <details class="entry">
            <summary>
              <span class="status-code ${cls}">${fmtNum(e.status)}</span>
              <span class="mono-tag">${esc(e.method)}</span>
              <span class="mono truncate flex-1">${esc(e.path)}</span>
              <span class="small muted">${esc(e.route || "sem rota")}</span>
              <span class="small muted">${esc(fmtDate(e.time))}</span>
            </summary>
            <div class="detail-body">
              <dl class="kv">
                <dt>Request ID</dt><dd class="mono">${esc(e.request_id || "—")}</dd>
                <dt>Serviço / alvo</dt><dd class="mono">${esc([e.service, e.target].filter(Boolean).join(" → ") || "—")}</dd>
                <dt>Cliente</dt><dd class="mono">${esc(e.client_ip || "—")}</dd>
                <dt>Consumidor</dt><dd>${esc(e.consumer || "—")}</dd>
                <dt>Duração</dt><dd>${e.duration_ms ? e.duration_ms.toFixed(1) + " ms" : "—"}</dd>
                <dt>Resposta</dt><dd>${fmtNum(e.bytes)} bytes</dd>
                ${e.message ? `<dt>Mensagem</dt><dd>${esc(e.message)}</dd>` : ""}
                ${e.error ? `<dt>Erro</dt><dd class="mono">${esc(e.error)}</dd>` : ""}
                ${Object.keys(headers).length ? `<dt>Cabeçalhos</dt><dd><pre>${esc(JSON.stringify(headers, null, 2))}</pre></dd>` : ""}
              </dl>
            </div>
          </details>`;
        })
        .join("");
    } catch (err) {
      list.innerHTML = errorBox(err);
    }
  };

  $("#err-apply").addEventListener("click", () => {
    state.errors.q = $("#err-q").value.trim();
    state.errors.status = statusSelect.value;
    state.errors.level = levelSelect.value;
    load();
  });
  $("#err-q").addEventListener("keydown", (event) => {
    if (event.key === "Enter") {
      event.preventDefault();
      $("#err-apply").click();
    }
  });
  $("#err-clear").addEventListener("click", async () => {
    if (!confirm("Remover todos os erros armazenados?")) return;
    try {
      await api("/api/v1/telemetry/errors", { method: "DELETE" });
      toast("Telemetria limpa.");
      load();
    } catch (err) {
      toast(err.message, true);
    }
  });
  await load();
}

/* ------------------------------ Config ------------------------------ */

async function renderConfig(container) {
  container.innerHTML = loading("Lendo configuração…");
  let yaml = "";
  try {
    const res = await fetch("/api/v1/config/export", {
      headers: state.token ? { Authorization: `Bearer ${state.token}` } : {},
      cache: "no-store",
    });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    yaml = await res.text();
  } catch (err) {
    container.innerHTML = errorBox(err);
    return;
  }
  state.configYaml = yaml;
  container.innerHTML = `
    <section class="panel">
      <div class="panel-head">
        <h2>gateway.yaml</h2>
        <div class="flex-gap-8">
          <button class="btn" id="cfg-validate" type="button">Validar</button>
          <button class="btn btn-primary" id="cfg-apply" type="button">Aplicar</button>
        </div>
      </div>
      <div class="panel-body">
        <p class="form-error is-hidden" id="cfg-error" role="alert"></p>
        <p class="small muted mb-12">A configuração é validada e aplicada em memória. O token administrativo existente é preservado quando o campo vai vazio.</p>
        <textarea class="code-editor" id="cfg-yaml" spellcheck="false" aria-label="Configuração YAML">${esc(yaml)}</textarea>
        <div class="form-actions">
          <button class="btn" id="cfg-reload" type="button">Recarregar do arquivo</button>
          <button class="btn" id="cfg-export" type="button">Baixar YAML</button>
        </div>
      </div>
    </section>
  `;

  const errorNode = $("#cfg-error");
  const textarea = $("#cfg-yaml");

  const apply = async (validateOnly) => {
    errorNode.classList.add("is-hidden");
    const btn = validateOnly ? $("#cfg-validate") : $("#cfg-apply");
    btn.disabled = true;
    btn.textContent = validateOnly ? "Validando…" : "Aplicando…";
    try {
      const res = await fetch(validateOnly ? "/api/v1/config/validate" : "/api/v1/config", {
        method: validateOnly ? "POST" : "PUT",
        headers: {
          "Content-Type": "application/yaml",
          ...(state.token ? { Authorization: `Bearer ${state.token}` } : {}),
        },
        body: textarea.value,
      });
      const payload = await res.json().catch(() => null);
      if (!res.ok) throw new Error((payload && payload.error) || `HTTP ${res.status}`);
      if (validateOnly) {
        toast(`Configuração válida: ${payload.routes} rota(s), ${payload.services} serviço(s).`);
      } else {
        const warnings = payload.warnings || [];
        toast(warnings.length ? `Aplicada. ${warnings.join(" ")}` : "Configuração aplicada.");
        if (warnings.length) {
          errorNode.textContent = warnings.join(" ");
          errorNode.classList.remove("is-hidden");
        }
      }
    } catch (err) {
      errorNode.textContent = err.message;
      errorNode.classList.remove("is-hidden");
    } finally {
      btn.disabled = false;
      btn.textContent = validateOnly ? "Validar" : "Aplicar";
    }
  };

  $("#cfg-validate").addEventListener("click", () => apply(true));
  $("#cfg-apply").addEventListener("click", () => apply(false));
  $("#cfg-reload").addEventListener("click", async () => {
    if (!confirm("Descartar o editor e recarregar a configuração ativa do arquivo?")) return;
    try {
      await api("/api/v1/config/reload", { method: "POST" });
      toast("Configuração recarregada.");
      renderView("config");
    } catch (err) {
      toast(err.message, true);
    }
  });
  $("#cfg-export").addEventListener("click", () => {
    const blob = new Blob([textarea.value], { type: "application/yaml" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = "gateway.yaml";
    a.click();
    URL.revokeObjectURL(url);
  });
}

/* ------------------------------ Appearance ------------------------------ */

const PALETTE = ["#0b6b4f", "#1d4ed8", "#7c3aed", "#b42318", "#a15c00", "#0f766e", "#111827"];

async function renderAppearance(container) {
  const cfg = await api("/api/v1/public/ui");
  const accent = cfg.accent || "#0b6b4f";
  container.innerHTML = `
    <section class="panel panel-narrow">
      <div class="panel-head"><h2>Identidade do console</h2></div>
      <div class="panel-body">
        <form id="ui-form" autocomplete="off">
          <label class="field">
            <span>Título</span>
            <input id="ui-title" type="text" maxlength="60" value="${esc(cfg.title || "Olhy Gateway")}" required>
          </label>
          <label class="field">
            <span>Texto do logotipo</span>
            <input id="ui-logo" type="text" maxlength="16" value="${esc(cfg.logo_text || "OLHY")}" required>
          </label>
          <label class="field">
            <span>Cor de destaque</span>
            <input id="ui-accent" type="text" maxlength="7" pattern="^#[0-9a-fA-F]{6}$" value="${esc(accent)}" required>
          </label>
          <div class="swatches" role="group" aria-label="Sugestões de cor">
            ${PALETTE.map((hex) => `<button class="swatch" type="button" data-accent="${hex}" aria-label="Usar ${hex}" title="${hex}"></button>`).join("")}
          </div>
          <p class="form-error is-hidden" id="ui-error" role="alert"></p>
          <p class="small muted mt-12">A cor é aplicada como variável do console e salva na configuração do gateway.</p>
          <div class="form-actions"><button class="btn btn-primary" type="submit">Salvar aparência</button></div>
        </form>
      </div>
    </section>
    <section class="panel panel-narrow mt-16">
      <div class="panel-head"><h2>Token administrativo</h2></div>
      <div class="panel-body">
        <p class="small muted">Gerar um novo token invalida o atual imediatamente. Ele será exibido uma única vez.</p>
        <div class="form-actions actions-left">
          <button class="btn btn-danger" id="rotate-token" type="button">Gerar novo token</button>
        </div>
        <div id="token-result" class="is-hidden mt-14">
          <p class="small mb-6">Novo token:</p>
          <pre id="token-value"></pre>
        </div>
      </div>
    </section>
  `;

  $$(".swatch", container).forEach((btn) => {
    btn.style.background = btn.dataset.accent;
    btn.setAttribute("aria-pressed", btn.dataset.accent.toLowerCase() === accent.toLowerCase() ? "true" : "false");
    btn.addEventListener("click", () => {
      $("#ui-accent").value = btn.dataset.accent;
      $$(".swatch", container).forEach((other) => other.setAttribute("aria-pressed", other === btn ? "true" : "false"));
    });
  });

  $("#ui-form").addEventListener("submit", async (event) => {
    event.preventDefault();
    const errorNode = $("#ui-error");
    errorNode.classList.add("is-hidden");
    const accentValue = $("#ui-accent").value.trim();
    if (!/^#[0-9a-fA-F]{6}$/.test(accentValue)) {
      errorNode.textContent = "Use uma cor no formato #rrggbb.";
      errorNode.classList.remove("is-hidden");
      return;
    }
    try {
      const updated = await api("/api/v1/ui", {
        method: "POST",
        body: { title: $("#ui-title").value.trim(), logo_text: $("#ui-logo").value.trim(), accent: accentValue },
      });
      setBrand(updated);
      toast("Aparência atualizada.");
    } catch (err) {
      errorNode.textContent = err.message;
      errorNode.classList.remove("is-hidden");
    }
  });

  $("#rotate-token").addEventListener("click", async () => {
    if (!confirm("Gerar um novo token? O token atual deixará de funcionar.")) return;
    try {
      const data = await api("/api/v1/admin/token/rotate", { method: "POST" });
      state.token = data.token;
      sessionStorage.setItem("olhy_admin_token", data.token);
      $("#token-value").textContent = data.token;
      $("#token-result").classList.remove("is-hidden");
      toast("Token rotacionado. Guarde o novo valor.");
    } catch (err) {
      toast(err.message, true);
    }
  });
}

/* ------------------------------ Shared ------------------------------ */

function emptyState(title, message) {
  return `<div class="panel"><div class="empty"><p class="empty-title">${esc(title)}</p>${esc(message)}</div></div>`;
}

function bindNav(root) {
  root.querySelectorAll("[data-nav]").forEach((node) => {
    node.addEventListener("click", (event) => {
      event.preventDefault();
      renderView(node.dataset.nav);
    });
  });
}

/* ------------------------------ Events ------------------------------ */

$("#login-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const input = $("#login-token");
  const errorNode = $("#login-error");
  errorNode.classList.add("is-hidden");
  const token = input.value.trim();
  if (!token) return;
  try {
    const res = await fetch("/api/v1/status", {
      headers: { Authorization: `Bearer ${token}` },
      cache: "no-store",
    });
    if (!res.ok) throw new Error(res.status === 401 ? "Token inválido." : `Falha ao validar (HTTP ${res.status}).`);
    state.token = token;
    sessionStorage.setItem("olhy_admin_token", token);
    showApp();
  } catch (err) {
    errorNode.textContent = err.message;
    errorNode.classList.remove("is-hidden");
    input.setAttribute("aria-invalid", "true");
  }
});

$("#logout").addEventListener("click", () => {
  sessionStorage.removeItem("olhy_admin_token");
  state.token = "";
  showLogin();
});

for (const btn of $$(".nav-item")) {
  btn.addEventListener("click", () => renderView(btn.dataset.view));
}

$("#refresh").addEventListener("click", () => renderView(state.view));

document.addEventListener("click", (event) => {
  const retry = event.target.closest('[data-action="retry"]');
  if (retry) renderView(state.view);
});

boot();
