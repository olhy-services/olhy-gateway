/* Topology graph: a small force-directed layout rendered on canvas.
 * Nodes are grouped in columns following the request path
 * (consumer → route → service → upstream → target). Read-only. */

const COLUMN_GAP = 240;
const NODE_HEIGHT = 28;
const MAX_LABEL_WIDTH = 168;

const AUTH_CREDENTIALS = {
  "key-auth": "key_auth",
  "basic-auth": "basic_auth",
  jwt: "jwt",
  "hmac-auth": "hmac",
};

const COLUMN_TITLES = {
  consumer: "Consumidores",
  route: "Rotas",
  service: "Serviços",
  upstream: "Upstreams",
  target: "Alvos",
};

const TYPE_TITLES = {
  consumer: "Consumidor",
  route: "Rota",
  service: "Serviço",
  upstream: "Upstream",
  target: "Alvo",
};

function cssVar(name) {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim();
}

function truncate(ctx, text, maxWidth) {
  if (ctx.measureText(text).width <= maxWidth) return text;
  let value = text;
  while (value.length > 3 && ctx.measureText(value + "…").width > maxWidth) {
    value = value.slice(0, -1);
  }
  return value + "…";
}

function buildGraph(config, health) {
  const nodes = [];
  const edges = [];
  const nodeIndex = new Map();
  const targetHealth = new Map();

  for (const upstream of health.upstreams || []) {
    for (const target of upstream.targets || []) {
      targetHealth.set(target.url, Boolean(target.healthy));
    }
  }

  const addNode = (id, type, label, meta = {}) => {
    if (nodeIndex.has(id)) return nodeIndex.get(id);
    const node = { id, type, label, meta, x: 0, y: 0, vx: 0, vy: 0, fx: null, fy: null, width: 0 };
    nodeIndex.set(id, node);
    nodes.push(node);
    return node;
  };

  const addEdge = (from, to) => {
    if (!from || !to || nodeIndex.get(from.id) === nodeIndex.get(to.id)) return;
    if (edges.some((edge) => edge.from === from.id && edge.to === to.id)) return;
    edges.push({ from: from.id, to: to.id });
  };

  const consumers = (config.consumers || []).filter((consumer) =>
    Object.values(AUTH_CREDENTIALS).some((field) => (consumer[field] || []).length > 0),
  );
  const routes = config.routes || [];
  const services = config.services || [];
  const upstreams = config.upstreams || [];

  for (const consumer of consumers) {
    addNode(`consumer:${consumer.username}`, "consumer", consumer.username, {
      detail: credentialsSummary(consumer),
    });
  }

  for (const route of routes) {
    addNode(`route:${route.name}`, "route", route.name, {
      detail: [route.visibility === "private" ? "privada" : "pública", (route.paths || []).join(", ")]
        .filter(Boolean)
        .join(" · "),
    });
  }

  for (const service of services) {
    addNode(`service:${service.name}`, "service", service.name, {
      detail: service.upstream ? `upstream ${service.upstream}` : service.url || "",
    });
  }

  for (const upstream of upstreams) {
    addNode(`upstream:${upstream.name}`, "upstream", upstream.name, {
      detail: upstream.algorithm || "round_robin",
    });
  }

  const addTarget = (url) => {
    if (!url) return null;
    const known = targetHealth.get(url);
    return addNode(`target:${url}`, "target", url, {
      detail: known === undefined ? "sem health check" : known ? "saudável" : "fora",
      healthy: known,
    });
  };

  for (const route of routes) {
    const routeNode = nodeIndex.get(`route:${route.name}`);
    const serviceNode = nodeIndex.get(`service:${route.service}`);
    if (serviceNode) addEdge(routeNode, serviceNode);

    const routeAuth = (route.plugins || []).map((plugin) => plugin.name).filter((name) => AUTH_CREDENTIALS[name]);
    for (const consumer of consumers) {
      const matches = routeAuth.some((name) => (consumer[AUTH_CREDENTIALS[name]] || []).length > 0);
      if (matches) addEdge(nodeIndex.get(`consumer:${consumer.username}`), routeNode);
    }
  }

  for (const service of services) {
    const serviceNode = nodeIndex.get(`service:${service.name}`);
    if (service.upstream) {
      const upstreamNode = nodeIndex.get(`upstream:${service.upstream}`);
      if (upstreamNode) addEdge(serviceNode, upstreamNode);
    } else if (service.url) {
      addEdge(serviceNode, addTarget(service.url));
    }
  }

  for (const upstream of upstreams) {
    const upstreamNode = nodeIndex.get(`upstream:${upstream.name}`);
    for (const target of upstream.targets || []) {
      addEdge(upstreamNode, addTarget(target.url));
    }
  }

  // Column per node type, skipping empty columns so it reads left to right.
  const present = ["consumer", "route", "service", "upstream", "target"].filter((type) =>
    nodes.some((node) => node.type === type),
  );
  const columnOf = new Map(present.map((type, index) => [type, index]));
  for (const node of nodes) node.column = columnOf.get(node.type) ?? 0;

  return { nodes, edges, present, nodeIndex };
}

function credentialsSummary(consumer) {
  const parts = [];
  if ((consumer.key_auth || []).length) parts.push("key-auth");
  if ((consumer.basic_auth || []).length) parts.push("basic-auth");
  if ((consumer.jwt || []).length) parts.push("jwt");
  if ((consumer.hmac || []).length) parts.push("hmac");
  return parts.join(", ") || "sem credenciais";
}

export function mountTopology(container, options) {
  const { config, health } = options;
  const graph = buildGraph(config, health || {});

  if (!graph.nodes.length) {
    container.innerHTML = `
      <div class="panel"><div class="empty">
        <p class="empty-title">Nada para desenhar ainda</p>
        Cadastre um serviço e uma rota para ver as conexões entre consumidores, rotas, serviços e alvos.
      </div></div>`;
    return () => {};
  }

  container.innerHTML = `
    <div class="topology-toolbar">
      <p class="small muted">Arraste os nós para reorganizar. Use +/− ou a roda para ampliar e Ajustar para enquadrar.</p>
      <div class="topology-actions">
        <button class="btn btn-sm" type="button" data-zoom="out" aria-label="Diminuir zoom">−</button>
        <button class="btn btn-sm" type="button" data-zoom="in" aria-label="Aumentar zoom">+</button>
        <button class="btn btn-sm" type="button" data-zoom="fit">Ajustar</button>
      </div>
    </div>
    <div class="panel topology-panel">
      <div class="topology-canvas" id="topology-canvas">
        <canvas role="img" aria-label="${graph.nodes.length} nós e ${graph.edges.length} conexões na topologia"></canvas>
        <div class="topology-tip is-hidden" id="topology-tip"></div>
      </div>
    </div>
    <details class="panel topology-text">
      <summary>Conexões em texto</summary>
      <ul class="topology-list">${textConnections(graph)}</ul>
    </details>`;

  // On narrow screens the graph is an overview; the text list is the content.
  const textPanel = container.querySelector(".topology-text");
  if (textPanel && container.clientWidth < 640) textPanel.open = true;

  const wrap = container.querySelector("#topology-canvas");
  const canvas = wrap.querySelector("canvas");
  const tip = container.querySelector("#topology-tip");
  const ctx = canvas.getContext("2d");
  const colors = {
    accent: cssVar("--accent") || "#0b6b4f",
    ink: cssVar("--ink") || "#16181a",
    ink3: cssVar("--ink-3") || "#7a8188",
    line: cssVar("--line-strong") || "#cfcfc7",
    surface: cssVar("--surface") || "#ffffff",
    danger: cssVar("--danger") || "#a11d1d",
  };
  const font = '12px "Segoe UI", system-ui, -apple-system, Roboto, "Helvetica Neue", Arial, sans-serif';
  ctx.font = font;

  // Measure labels in world units before the layout starts.
  for (const node of graph.nodes) {
    const textWidth = ctx.measureText(node.label).width;
    node.width = Math.max(84, Math.min(MAX_LABEL_WIDTH, textWidth) + 26);
    node.display = truncate(ctx, node.label, MAX_LABEL_WIDTH);
  }

  const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const view = { x: 0, y: 0, k: 1 };
  let width = 0;
  let height = 0;
  let dpr = 1;
  let frame = 0;
  let running = true;
  let alpha = 1;
  let dragging = null;
  let panning = null;
  let hovered = null;

  layout(graph);
  function layout(g) {
    const byColumn = new Map();
    for (const node of g.nodes) {
      const list = byColumn.get(node.column) || [];
      list.push(node);
      byColumn.set(node.column, list);
    }
    for (const [column, list] of byColumn) {
      const spacing = 58;
      const start = -((list.length - 1) * spacing) / 2;
      list.forEach((node, index) => {
        node.x = column * COLUMN_GAP;
        node.y = start + index * spacing + ((index % 2) - 0.5) * 10;
      });
    }
  }

  function tick() {
    const nodes = graph.nodes;
    const repulsion = 16000;
    const damping = 0.82;

    for (let i = 0; i < nodes.length; i += 1) {
      const a = nodes[i];
      for (let j = i + 1; j < nodes.length; j += 1) {
        const b = nodes[j];
        let dx = a.x - b.x;
        let dy = a.y - b.y;
        let distanceSq = dx * dx + dy * dy;
        if (distanceSq < 1) {
          dx = (i % 2 ? 1 : -1) * 6;
          dy = (j % 2 ? 1 : -1) * 6;
          distanceSq = dx * dx + dy * dy;
        }
        if (distanceSq > 260 * 260) continue;
        const distance = Math.sqrt(distanceSq);
        const force = (repulsion * alpha) / distanceSq;
        const fx = (dx / distance) * force;
        const fy = (dy / distance) * force;
        a.vx += fx;
        a.vy += fy;
        b.vx -= fx;
        b.vy -= fy;
      }
    }

    for (const edge of graph.edges) {
      const a = graph.nodeIndex.get(edge.from);
      const b = graph.nodeIndex.get(edge.to);
      if (!a || !b) continue;
      const dx = b.x - a.x;
      const dy = b.y - a.y;
      const distance = Math.sqrt(dx * dx + dy * dy) || 1;
      const ideal = COLUMN_GAP;
      const force = (distance - ideal) * 0.018 * alpha;
      const fx = (dx / distance) * force;
      const fy = (dy / distance) * force;
      a.vx += fx;
      a.vy += fy;
      b.vx -= fx;
      b.vy -= fy;
    }

    for (const node of nodes) {
      if (node.fx !== null) {
        node.x = node.fx;
        node.y = node.fy;
        node.vx = 0;
        node.vy = 0;
        continue;
      }
      node.vx += (node.column * COLUMN_GAP - node.x) * 0.1 * alpha;
      node.vy -= node.y * 0.002 * alpha;
      node.vx *= damping;
      node.vy *= damping;
      node.x += node.vx;
      node.y += node.vy;
    }
  }

  function resolveOverlaps() {
    // Keep pills from covering each other within a column.
    for (const a of graph.nodes) {
      for (const b of graph.nodes) {
        if (a === b || a.column !== b.column) continue;
        const minY = (NODE_HEIGHT + 10) / 2;
        const dy = b.y - a.y;
        if (Math.abs(dy) < minY) {
          const push = (minY - Math.abs(dy)) / 2 + 0.5;
          const sign = dy >= 0 ? 1 : -1;
          a.y -= sign * push;
          b.y += sign * push;
        }
      }
    }
  }

  function bounds() {
    let minX = Infinity;
    let minY = Infinity;
    let maxX = -Infinity;
    let maxY = -Infinity;
    for (const node of graph.nodes) {
      minX = Math.min(minX, node.x - node.width / 2);
      maxX = Math.max(maxX, node.x + node.width / 2);
      minY = Math.min(minY, node.y - NODE_HEIGHT / 2);
      maxY = Math.max(maxY, node.y + NODE_HEIGHT / 2);
    }
    return { minX, minY, maxX, maxY };
  }

  function fit() {
    if (!width || !height) return;
    const box = bounds();
    const boxWidth = Math.max(1, box.maxX - box.minX);
    const boxHeight = Math.max(1, box.maxY - box.minY);
    const padding = 56;
    const scale = Math.min((width - padding) / boxWidth, (height - padding) / boxHeight, 1.35);
    view.k = Math.max(0.35, Math.min(1.35, scale));
    view.x = width / 2 - ((box.minX + box.maxX) / 2) * view.k;
    view.y = height / 2 - ((box.minY + box.maxY) / 2) * view.k;
  }

  function resize() {
    const rect = wrap.getBoundingClientRect();
    width = Math.max(320, Math.round(rect.width));
    height = Math.max(320, Math.round(rect.height));
    dpr = Math.min(2, window.devicePixelRatio || 1);
    canvas.width = Math.round(width * dpr);
    canvas.height = Math.round(height * dpr);
    canvas.style.width = `${width}px`;
    canvas.style.height = `${height}px`;
    if (view.x === 0 && view.y === 0) fit();
    draw();
  }

  function draw() {
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, width, height);
    ctx.save();
    ctx.translate(view.x, view.y);
    ctx.scale(view.k, view.k);
    ctx.font = font;
    ctx.lineWidth = 1 / view.k;

    for (const edge of graph.edges) {
      const a = graph.nodeIndex.get(edge.from);
      const b = graph.nodeIndex.get(edge.to);
      if (!a || !b) continue;
      const selected = hovered && (hovered.id === a.id || hovered.id === b.id);
      ctx.strokeStyle = selected ? colors.accent : colors.line;
      ctx.globalAlpha = selected ? 0.9 : 0.75;
      ctx.beginPath();
      if (b.column > a.column) {
        const x1 = a.x + a.width / 2;
        const x2 = b.x - b.width / 2;
        const mid = (x1 + x2) / 2;
        ctx.moveTo(x1, a.y);
        ctx.bezierCurveTo(mid, a.y, mid, b.y, x2, b.y);
      } else {
        ctx.moveTo(a.x, a.y);
        ctx.lineTo(b.x, b.y);
      }
      ctx.stroke();
      ctx.globalAlpha = 1;
    }

    drawColumnTitles();

    for (const node of graph.nodes) {
      const selected = hovered && hovered.id === node.id;
      const x = node.x - node.width / 2;
      const y = node.y - NODE_HEIGHT / 2;
      roundRect(ctx, x, y, node.width, NODE_HEIGHT, 5);
      ctx.fillStyle = colors.surface;
      ctx.fill();
      ctx.strokeStyle = selected ? colors.accent : colors.line;
      ctx.lineWidth = selected ? 2 : 1;
      ctx.stroke();
      if (node.meta.healthy === false) {
        ctx.beginPath();
        ctx.arc(x + node.width - 10, node.y, 3, 0, Math.PI * 2);
        ctx.fillStyle = colors.danger;
        ctx.fill();
      } else if (node.meta.healthy === true) {
        ctx.beginPath();
        ctx.arc(x + node.width - 10, node.y, 3, 0, Math.PI * 2);
        ctx.fillStyle = colors.accent;
        ctx.fill();
      }
      ctx.fillStyle = colors.ink;
      ctx.textAlign = "left";
      ctx.textBaseline = "middle";
      ctx.fillText(node.display, x + 11, node.y + 0.5);
    }

    ctx.restore();
  }

  function drawColumnTitles() {
    const columns = new Map();
    for (const node of graph.nodes) {
      const entry = columns.get(node.column) || { x: node.column * COLUMN_GAP, top: Infinity, count: 0 };
      entry.top = Math.min(entry.top, node.y - NODE_HEIGHT / 2);
      entry.count += 1;
      columns.set(node.column, entry);
    }
    ctx.font = '600 11px "Segoe UI", system-ui, -apple-system, Roboto, "Helvetica Neue", Arial, sans-serif';
    ctx.fillStyle = colors.ink3;
    ctx.textAlign = "left";
    ctx.textBaseline = "alphabetic";
    for (const [column, entry] of columns) {
      const type = graph.present[column];
      const title = `${COLUMN_TITLES[type] || type} · ${entry.count}`;
      ctx.fillText(title, entry.x - 40, entry.top - 16);
    }
    ctx.font = font;
  }

  function loop() {
    if (!running) return;
    if (alpha > 0.02) {
      tick();
      resolveOverlaps();
      alpha *= 0.985;
      draw();
      frame = requestAnimationFrame(loop);
    } else {
      draw();
      frame = 0;
      running = false;
    }
  }

  function reheat() {
    alpha = 0.45;
    if (!running) {
      running = true;
      frame = requestAnimationFrame(loop);
    }
  }

  function toWorld(event) {
    const rect = canvas.getBoundingClientRect();
    return {
      x: (event.clientX - rect.left - view.x) / view.k,
      y: (event.clientY - rect.top - view.y) / view.k,
    };
  }

  function nodeAt(point) {
    for (let index = graph.nodes.length - 1; index >= 0; index -= 1) {
      const node = graph.nodes[index];
      if (
        point.x >= node.x - node.width / 2 &&
        point.x <= node.x + node.width / 2 &&
        point.y >= node.y - NODE_HEIGHT / 2 &&
        point.y <= node.y + NODE_HEIGHT / 2
      ) {
        return node;
      }
    }
    return null;
  }

  function showTip(node, event) {
    const rect = wrap.getBoundingClientRect();
    tip.textContent = `${TYPE_TITLES[node.type] || node.type}: ${node.label}`;
    if (node.meta.detail) tip.textContent += ` — ${node.meta.detail}`;
    tip.classList.remove("is-hidden");
    const left = Math.min(event.clientX - rect.left + 14, rect.width - tip.offsetWidth - 8);
    const top = Math.min(event.clientY - rect.top + 16, rect.height - tip.offsetHeight - 8);
    tip.style.transform = `translate(${left}px, ${top}px)`;
  }

  function onPointerDown(event) {
    const point = toWorld(event);
    const node = nodeAt(point);
    canvas.setPointerCapture(event.pointerId);
    if (node) {
      dragging = { node, offsetX: node.x - point.x, offsetY: node.y - point.y };
      node.fx = node.x;
      node.fy = node.y;
      hovered = node;
      draw();
    } else {
      panning = { x: event.clientX, y: event.clientY, startX: view.x, startY: view.y };
      canvas.style.cursor = "grabbing";
    }
  }

  function onPointerMove(event) {
    if (dragging) {
      const point = toWorld(event);
      dragging.node.fx = point.x + dragging.offsetX;
      dragging.node.fy = point.y + dragging.offsetY;
      reheat();
      return;
    }
    if (panning) {
      view.x = panning.startX + (event.clientX - panning.x);
      view.y = panning.startY + (event.clientY - panning.y);
      draw();
      return;
    }
    const node = nodeAt(toWorld(event));
    canvas.style.cursor = node ? "grab" : "default";
    if (node !== hovered) {
      hovered = node;
      draw();
    }
    if (node) showTip(node, event);
    else tip.classList.add("is-hidden");
  }

  function onPointerUp(event) {
    if (dragging) {
      dragging.node.fx = null;
      dragging.node.fy = null;
      dragging = null;
      reheat();
    }
    panning = null;
    canvas.style.cursor = "default";
    if (canvas.hasPointerCapture(event.pointerId)) canvas.releasePointerCapture(event.pointerId);
  }

  function onPointerLeave() {
    if (!dragging) {
      hovered = null;
      tip.classList.add("is-hidden");
      draw();
    }
  }

  function onWheel(event) {
    event.preventDefault();
    const rect = canvas.getBoundingClientRect();
    const px = event.clientX - rect.left;
    const py = event.clientY - rect.top;
    const factor = event.deltaY < 0 ? 1.1 : 1 / 1.1;
    const next = Math.max(0.35, Math.min(2.6, view.k * factor));
    view.x = px - ((px - view.x) / view.k) * next;
    view.y = py - ((py - view.y) / view.k) * next;
    view.k = next;
    draw();
  }

  function zoomBy(factor) {
    const cx = width / 2;
    const cy = height / 2;
    const next = Math.max(0.35, Math.min(2.6, view.k * factor));
    view.x = cx - ((cx - view.x) / view.k) * next;
    view.y = cy - ((cy - view.y) / view.k) * next;
    view.k = next;
    draw();
  }

  container.querySelectorAll("[data-zoom]").forEach((button) => {
    button.addEventListener("click", () => {
      const action = button.dataset.zoom;
      if (action === "in") zoomBy(1.18);
      else if (action === "out") zoomBy(1 / 1.18);
      else {
        fit();
        draw();
      }
    });
  });

  canvas.addEventListener("pointerdown", onPointerDown);
  canvas.addEventListener("pointermove", onPointerMove);
  canvas.addEventListener("pointerup", onPointerUp);
  canvas.addEventListener("pointercancel", onPointerUp);
  canvas.addEventListener("pointerleave", onPointerLeave);
  canvas.addEventListener("wheel", onWheel, { passive: false });
  canvas.addEventListener("dblclick", () => {
    fit();
    draw();
  });

  const observer = new ResizeObserver(() => resize());
  observer.observe(wrap);
  resize();

  if (reducedMotion) {
    for (let index = 0; index < 260; index += 1) {
      tick();
      resolveOverlaps();
      alpha *= 0.985;
    }
    fit();
    draw();
  } else {
    requestAnimationFrame(loop);
  }

  return () => {
    running = false;
    if (frame) cancelAnimationFrame(frame);
    observer.disconnect();
    canvas.removeEventListener("pointerdown", onPointerDown);
    canvas.removeEventListener("pointermove", onPointerMove);
    canvas.removeEventListener("pointerup", onPointerUp);
    canvas.removeEventListener("pointercancel", onPointerUp);
    canvas.removeEventListener("pointerleave", onPointerLeave);
    canvas.removeEventListener("wheel", onWheel);
  };
}

function roundRect(ctx, x, y, width, height, radius) {
  ctx.beginPath();
  ctx.moveTo(x + radius, y);
  ctx.arcTo(x + width, y, x + width, y + height, radius);
  ctx.arcTo(x + width, y + height, x, y + height, radius);
  ctx.arcTo(x, y + height, x, y, radius);
  ctx.arcTo(x, y, x + width, y, radius);
  ctx.closePath();
}

function textConnections(graph) {
  return graph.edges
    .map((edge) => {
      const from = graph.nodeIndex.get(edge.from);
      const to = graph.nodeIndex.get(edge.to);
      if (!from || !to) return "";
      return `<li>${escapeHtml(TYPE_TITLES[from.type])} ${escapeHtml(from.label)} → ${escapeHtml(
        TYPE_TITLES[to.type],
      )} ${escapeHtml(to.label)}</li>`;
    })
    .filter(Boolean)
    .join("");
}

function escapeHtml(value) {
  return String(value ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}
