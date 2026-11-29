"use strict";

const labels = {
  domain: "Domain", subdomain: "Subdomain", ip: "IP address", port: "Port",
  http: "HTTP service", technology: "Technology", endpoint: "Endpoint",
  parameter: "Parameter", finding: "Finding"
};
const columns = [
  ["Domains", ["domain"]], ["Subdomains", ["subdomain"]], ["Addresses", ["ip"]],
  ["Ports", ["port"]], ["HTTP services", ["http"]],
  ["Service details", ["technology", "endpoint", "parameter", "finding"]]
];
const state = {
  snapshot: null, report: null, comparison: "", run: null, runs: [], older: 0, selected: null, page: 0,
  nodes: new Map(), links: new Map(), changes: new Map()
};
const el = id => document.getElementById(id);
const count = new Intl.NumberFormat();
const stamp = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
const path = (section, program) => "/api/" + section + "/" + encodeURIComponent(program);
const pageSize = 40;
let busy = false;
let liveRefreshPending = false;
let reconnectDelay = 1000;
let historyRequest;

function element(tag, text, className) {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  if (className) node.className = className;
  return node;
}

function svg(tag, attrs, text) {
  const node = document.createElementNS("http://www.w3.org/2000/svg", tag);
  for (const [key, value] of Object.entries(attrs)) node.setAttribute(key, value);
  if (text !== undefined) node.textContent = text;
  return node;
}

async function request(url, signal) {
  const result = await fetch(url, { signal });
  if (!result.ok) throw new Error("Could not load inventory (" + result.status + ").");
  return result.json();
}

async function transaction(action) {
  busy = true;
  el("notice").hidden = true;
  el("refresh").disabled = el("program").disabled = el("run").disabled = true;
  el("compare").disabled = true;
  try {
    await action();
  } catch (error) {
    el("notice").textContent = error.message;
    el("notice").hidden = false;
    if (state.run) {
      el("program").value = state.run.program;
      renderRuns();
    } else {
      el("source").textContent = "Inventory unavailable";
    }
  } finally {
    busy = false;
    el("refresh").disabled = false;
    el("program").disabled = !el("program").options.length;
    el("run").disabled = !state.runs.length;
    el("compare").disabled = !state.run;
    if (liveRefreshPending) {
      liveRefreshPending = false;
      queueLiveRefresh();
    }
  }
}

async function refresh(live = false) {
  const programs = await request("/api/programs");
  const selected = state.run?.program;
  const program = programs.includes(selected) ? selected : programs[0];
  if (programs.length) {
    await openProgram(program, live);
    el("program").replaceChildren(...programs.map(name => new Option(name, name)));
    el("program").value = program;
    return;
  }
  el("program").replaceChildren();
  el("source").textContent = "No snapshots imported";
  el("empty").hidden = false;
  el("workspace").hidden = true;
}

async function openProgram(program, live = false) {
  const history = await request(path("runs", program));
  if (!history.runs.length) throw new Error("No snapshots found for this program.");
  const latest = history.runs[0].id;
  const currentLatest = state.runs[0]?.id;
  const keepView = live && state.run?.program === program;
  if (keepView && currentLatest === latest) return;
  if (!keepView || state.run.id === currentLatest) {
    await openRun(program, latest, keepView);
  }
  state.runs = history.runs;
  state.older = history.next;
  el("program").value = program;
  renderRuns();
}

async function openRun(program, id, keepSelection = false) {
  const query = "?run=" + encodeURIComponent(id);
  const comparison = keepSelection ? state.comparison : "";
  const [value, report] = await Promise.all([
    request(path("graph", program) + query),
    requestDiff(program, id, comparison)
  ]);
  state.run = value.run;
  state.snapshot = value.snapshot;
  state.nodes = new Map(value.snapshot.nodes.map(node => [node.id, node]));
  if (!keepSelection || !state.nodes.has(state.selected)) state.selected = null;
  if (!keepSelection) state.page = 0;
  state.links = new Map(value.snapshot.nodes.map(node => [node.id, []]));
  for (const edge of value.snapshot.edges) {
    state.links.get(edge.from).push(edge);
    state.links.get(edge.to).push(edge);
  }
  el("source").textContent = value.run.source + " · " + stamp.format(new Date(value.run.imported_at));
  for (const link of el("exports").querySelectorAll("a")) {
    link.href = path("export", program) + "/" + link.dataset.format + query;
  }
  el("workspace").hidden = false;
  el("empty").hidden = true;
  applyComparison(report, comparison);
}

function requestDiff(program, id, comparison) {
  const query = new URLSearchParams(comparison);
  query.set("run", id);
  return request(path("diff", program) + "?" + query);
}

function applyComparison(report, comparison) {
  state.report = report;
  state.comparison = comparison;
  el("asset-change").textContent = !comparison ? "Change" : report.before ? "Change vs #" + report.before.id : "Change in window";
  state.changes.clear();
  for (const node of report.changes.added_nodes) state.changes.set(node.id, "Added");
  for (const { after } of report.changes.changed_nodes) state.changes.set(after.id, "Changed");
  renderAssets();
  renderDiff();
}

function runLabel(run) {
  return "#" + run.id + " · " + stamp.format(new Date(run.imported_at));
}

function renderRuns() {
  const runs = state.runs.some(run => run.id === state.run.id) ? state.runs : [...state.runs, state.run];
  el("run").replaceChildren(...runs.map(run => new Option(runLabel(run), run.id)));
  if (state.older) el("run").add(new Option("Load older snapshots…", "older"));
  el("run").value = state.run.id;
  renderComparisons();
}

function renderComparisons() {
  const options = [
    new Option("Previous snapshot", ""),
    new Option("24 hours before snapshot", "last=24h"),
    new Option("7 days before snapshot", "last=168h"),
    new Option("30 days before snapshot", "last=720h")
  ];
  const earlier = state.runs.filter(run => run.id < state.run.id);
  const before = state.report.before;
  if (before && state.comparison === "against=" + before.id && !earlier.some(run => run.id === before.id)) {
    earlier.push(before);
  }
  for (const run of earlier) options.push(new Option(runLabel(run), "against=" + run.id));
  if (state.older) options.push(new Option("Load older snapshots…", "older"));
  el("compare").replaceChildren(...options);
  el("compare").value = state.comparison;
}

async function chooseRun(id) {
  if (id === "older") {
    await loadOlderRuns();
  } else {
    await openRun(state.run.program, id);
  }
  renderRuns();
}

async function chooseComparison(comparison) {
  if (comparison === "older") {
    await loadOlderRuns();
  } else {
    const report = await requestDiff(state.run.program, state.run.id, comparison);
    applyComparison(report, comparison);
  }
  renderRuns();
}

async function loadOlderRuns() {
  const history = await request(path("runs", state.run.program) + "?before=" + state.older);
  state.runs.push(...history.runs);
  state.older = history.next;
}

function assetButton(node, onSelect) {
  const button = element("button", node.label, "text-button asset-name");
  button.type = "button";
  button.addEventListener("click", onSelect);
  return button;
}

function selectNode(id, focusDetail = false) {
  state.selected = id;
  renderAssets();
  if (focusDetail) el("detail").focus({ preventScroll: true });
}

function renderAssets() {
  if (!state.snapshot) return;
  const term = el("search").value.trim().toLowerCase();
  const kind = el("kind").value;
  const matches = state.snapshot.nodes.filter(node =>
    (!kind || node.kind === kind) &&
    (!term || (node.label + " " + node.id).toLowerCase().includes(term))
  );
  const totalPages = Math.max(1, Math.ceil(matches.length / pageSize));
  state.page = Math.min(state.page, totalPages - 1);
  const shown = matches.slice(state.page * pageSize, (state.page + 1) * pageSize);
  el("asset-count").textContent = count.format(matches.length) + " of " + count.format(state.nodes.size) + " assets";
  el("page").textContent = "Page " + (state.page + 1) + " of " + totalPages;
  el("prev").disabled = state.page === 0;
  el("next").disabled = state.page + 1 === totalPages;
  const rows = document.createDocumentFragment();
  for (const node of shown) {
    const row = element("tr");
    const name = element("td");
    name.append(assetButton(node, () => selectNode(node.id, true)));
    const change = state.changes.get(node.id) || "—";
    row.append(name, element("td", labels[node.kind]), element("td", count.format(state.links.get(node.id).length)),
      element("td", change, "change-" + change.toLowerCase()));
    rows.append(row);
  }
  el("asset-rows").replaceChildren(rows);
  renderGraph(shown);
  renderDetail();
}

function renderGraph(shown) {
  const target = el("graph");
  target.replaceChildren();
  const selected = state.nodes.get(state.selected);
  const nodeIDs = new Set(shown.map(node => node.id));
  if (selected) {
    nodeIDs.clear();
    nodeIDs.add(selected.id);
    for (const edge of state.links.get(selected.id)) {
      if (nodeIDs.size >= pageSize) break;
      nodeIDs.add(edge.from === selected.id ? edge.to : edge.from);
    }
  }
  el("clear").hidden = !selected;
  el("legend").replaceChildren();
  if (!nodeIDs.size) {
    target.setAttribute("width", "320");
    target.setAttribute("height", "220");
    target.append(svg("text", { x: 24, y: 46, class: "heading" }, "No assets match this view."));
    el("map-summary").textContent = "0 assets shown";
    return;
  }

  const positions = new Map();
  const kinds = new Set();
  const nodes = [...nodeIDs].map(id => state.nodes.get(id));
  let column = 0;
  let maxRows = 0;
  for (const [title, types] of columns) {
    const members = nodes.filter(node => types.includes(node.kind));
    if (!members.length) continue;
    const x = 22 + column++ * 162;
    target.append(svg("text", { x, y: 26, class: "heading" }, title));
    members.forEach((node, index) => {
      positions.set(node.id, { x, y: 42 + index * 45 });
      kinds.add(node.kind);
    });
    maxRows = Math.max(maxRows, members.length);
  }
  target.setAttribute("width", Math.max(320, column * 162 + 22));
  target.setAttribute("height", Math.max(220, maxRows * 45 + 55));
  const defs = svg("defs", {});
  const arrow = svg("marker", { id: "arrow", markerWidth: 7, markerHeight: 8, refX: 7, refY: 4, orient: "auto" });
  arrow.append(svg("path", { d: "M0 0 7 4 0 8Z", class: "arrow" }));
  defs.append(arrow);
  target.append(defs);
  let edgeCount = 0;
  for (const node of nodes) {
    for (const edge of state.links.get(node.id)) {
      if (edge.from !== node.id || !positions.has(edge.to)) continue;
      const from = positions.get(edge.from);
      const to = positions.get(edge.to);
      const start = "M" + (from.x + 143) + " " + (from.y + 15);
      const line = from.x === to.x
        ? start + " H" + (from.x + 153) + " V" + (to.y + 15) + " H" + (to.x + 143)
        : start + " L" + to.x + " " + (to.y + 15);
      const route = svg("path", { d: line, class: "edge", "marker-end": "url(#arrow)" });
      route.append(svg("title", {}, edge.kind));
      target.append(route);
      edgeCount++;
    }
  }
  for (const node of nodes) {
    const { x, y } = positions.get(node.id);
    const group = svg("g", {
      class: node.id === state.selected ? "node selected" : "node",
      "data-kind": node.kind, tabindex: 0, role: "button", "aria-label": labels[node.kind] + " " + node.label
    });
    group.append(svg("title", {}, node.label), svg("rect", { x, y, width: 143, height: 30, rx: 5 }),
      svg("circle", { cx: x + 11, cy: y + 15, r: 3.5 }));
    const text = [...node.label];
    group.append(svg("text", { x: x + 20, y: y + 19 }, text.length > 17 ? text.slice(0, 16).join("") + "…" : node.label));
    group.addEventListener("click", () => selectNode(node.id, true));
    group.addEventListener("keydown", event => {
      if (event.key === "Enter" || event.key === " ") {
        event.preventDefault();
        selectNode(node.id, true);
      }
    });
    target.append(group);
  }
  for (const kind of kinds) {
    const label = element("span");
    const swatch = element("i", undefined, "swatch");
    swatch.dataset.kind = kind;
    label.append(swatch, labels[kind]);
    el("legend").append(label);
  }
  const selection = selected ? " · Selected asset and nearby connections" : " · Current table page";
  el("map-summary").textContent = nodes.length + " assets · " + edgeCount + " relationships" + selection;
}

function renderDetail() {
  historyRequest?.abort();
  const detail = el("detail");
  const node = state.nodes.get(state.selected);
  detail.replaceChildren();
  if (!node) {
    detail.append(element("p", "Select an asset in the map or table."));
    return;
  }
  detail.tabIndex = -1;
  detail.append(element("p", labels[node.kind]), element("h3", node.label), element("p", node.id));
  const attributes = element("dl");
  for (const [key, value] of Object.entries(node.attributes || {})) {
    attributes.append(element("dt", key), element("dd", value));
  }
  if (attributes.childElementCount) detail.append(attributes);
  const provenance = element("section", undefined, "provenance");
  const connections = element("section", undefined, "connections");
  renderConnections(connections, node, new Map());
  provenance.append(element("h4", "Import history"), element("p", "Loading history…", "history-status"));
  detail.append(provenance, connections);
  renderHistory(provenance, connections, node);
}

function relationshipKey(edge) {
  return [edge.from, edge.to, edge.kind].join("|");
}

function renderConnections(container, node, observations) {
  const edges = state.links.get(node.id);
  container.replaceChildren(element("h4", "Connections · " + count.format(edges.length)));
  const list = element("ul");
  appendList(container, list, edges, edge => {
    const outgoing = edge.from === node.id;
    const peer = state.nodes.get(outgoing ? edge.to : edge.from);
    const item = element("li");
    item.append(outgoing ? "→ " : "← ", assetButton(peer, () => selectNode(peer.id, true)), " · " + edge.kind);
    const observed = observations.get(relationshipKey(edge));
    if (observed) {
      item.append(element("span", "First imported " + stamp.format(new Date(observed.first_imported_at)) +
        " · " + snapshotCount(observed.snapshot_count), "observation-note"));
    }
    return item;
  });
}

function snapshotCount(value) {
  return count.format(value) + (value === 1 ? " snapshot" : " snapshots");
}

async function renderHistory(provenance, connections, node) {
  const controller = new AbortController();
  historyRequest = controller;
  const { program, id } = state.run;
  try {
    const url = path("history", program) + "/" + encodeURIComponent(node.id) + "?run=" + encodeURIComponent(id);
    const history = await request(url, controller.signal);
    if (controller.signal.aborted) return;
    const facts = element("dl");
    const fields = [
      ["First imported", stamp.format(new Date(history.first_imported_at))],
      ["Last imported", stamp.format(new Date(history.last_imported_at))],
      ["Seen in", snapshotCount(history.snapshot_count)]
    ];
    for (const [label, value] of fields) facts.append(element("dt", label), element("dd", value));
    const sources = element("ul");
    provenance.replaceChildren(element("h4", "Import history"), facts, element("h4", "Sources"));
    appendList(provenance, sources, history.sources, source =>
      element("li", source.source + " · " + snapshotCount(source.snapshot_count)));
    renderConnections(connections, node, new Map(history.relationships.map(edge => [relationshipKey(edge), edge])));
  } catch {
    if (!controller.signal.aborted) {
      provenance.replaceChildren(element("h4", "Import history"), element("p", "Import history unavailable"));
    }
  }
}

function appendList(parent, list, entries, makeItem) {
  let offset = 0;
  const more = element("button", "Show more");
  function showPage() {
    for (const entry of entries.slice(offset, offset + pageSize)) list.append(makeItem(entry));
    offset += pageSize;
    more.hidden = offset >= entries.length;
  }
  showPage();
  more.addEventListener("click", showPage);
  if (entries.length) parent.append(list, more);
}

function renderDiff() {
  const changes = state.report.changes;
  const before = state.report.before;
  let summary = before
    ? "Snapshot #" + state.run.id + " compared with #" + before.id
    : "Snapshot #" + state.run.id + " is the first import";
  if (state.report.window_start) {
    const cutoff = stamp.format(new Date(state.report.window_start));
    summary = before
      ? summary + " · Window starts " + cutoff
      : "Snapshot #" + state.run.id + " · No baseline at or before " + cutoff;
  }
  el("diff-summary").textContent = summary;
  const previousLabels = new Map(changes.removed_nodes.map(node => [node.id, node.label]));
  for (const { before: node } of changes.changed_nodes) previousLabels.set(node.id, node.label);
  const edgeLabel = (edge, old) => {
    const label = id => (old && previousLabels.get(id)) || state.nodes.get(id)?.label || id;
    return label(edge.from) + " → " + label(edge.to) + " · " + edge.kind;
  };
  const groups = [
    ["Added assets", changes.added_nodes, node => node.label],
    ["Removed assets", changes.removed_nodes, node => node.label],
    ["Changed assets", changes.changed_nodes, pair => pair.before.label === pair.after.label
      ? pair.after.label + " · details updated" : pair.before.label + " → " + pair.after.label],
    ["Added relationships", changes.added_edges, edge => edgeLabel(edge, false)],
    ["Removed relationships", changes.removed_edges, edge => edgeLabel(edge, true)]
  ];
  const output = el("diff-output");
  output.replaceChildren();
  for (const [title, entries, describe] of groups) {
    const detail = element("details");
    detail.open = entries.length > 0 && entries.length <= 5;
    detail.append(element("summary", title + " · " + count.format(entries.length)));
    if (entries.length) {
      appendList(detail, element("ul"), entries, entry => element("li", describe(entry)));
    } else {
      detail.append(element("p", "No changes in this category."));
    }
    output.append(detail);
  }
}

function showView(isMap) {
  el("map-tab").setAttribute("aria-pressed", isMap);
  el("changes-tab").setAttribute("aria-pressed", !isMap);
  el("map-view").hidden = !isMap;
  el("changes-view").hidden = isMap;
}

function queueLiveRefresh() {
  if (busy) {
    liveRefreshPending = true;
    return;
  }
  transaction(() => refresh(true));
}

function connectLive() {
  const endpoint = new URL("/api/live", window.location.href);
  endpoint.protocol = "ws:";
  const socket = new WebSocket(endpoint);
  const status = el("live-status");
  socket.addEventListener("message", () => {
    if (status.dataset.connected !== "true") {
      status.dataset.connected = "true";
      status.textContent = "Live updates";
    }
    reconnectDelay = 1000;
    queueLiveRefresh();
  });
  socket.addEventListener("close", () => {
    status.dataset.connected = "false";
    status.textContent = "Reconnecting";
    window.setTimeout(connectLive, reconnectDelay);
    reconnectDelay = Math.min(reconnectDelay * 2, 30000);
  });
}

el("program").addEventListener("change", event => transaction(() => openProgram(event.target.value)));
el("run").addEventListener("change", event => transaction(() => chooseRun(event.target.value)));
el("compare").addEventListener("change", event => transaction(() => chooseComparison(event.target.value)));
el("refresh").addEventListener("click", () => transaction(refresh));
el("map-tab").addEventListener("click", () => showView(true));
el("changes-tab").addEventListener("click", () => showView(false));
el("clear").addEventListener("click", () => selectNode(null));
el("prev").addEventListener("click", () => { state.page--; renderAssets(); });
el("next").addEventListener("click", () => { state.page++; renderAssets(); });
el("kind").replaceChildren(new Option("All types", ""), ...Object.entries(labels).map(([id, label]) => new Option(label, id)));
for (const [control, event] of [["kind", "change"], ["search", "input"]]) {
  el(control).addEventListener(event, () => {
    state.page = 0;
    state.selected = null;
    renderAssets();
  });
}
transaction(refresh);
connectLive();
