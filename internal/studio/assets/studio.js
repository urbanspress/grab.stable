// What this file does: Powers the grab current app browser hub using Grex JS v1.0.0 signals with zero wrapper divs, zero raw HTML writes, and zero inline styles.
// What happens if deleted: The grab current app studio UI becomes static and loses interactive file browsing, DB auditing, CSS editing, and visual .grab.html editing.

import { signal, effect } from "/grex/grex.js";
import { createStudioIcon } from "/icons.js";

const activeTool = signal("files");
const themeMode = signal("light");
const statusText = signal("Ready");
const fileMapState = signal(null);
const selectedFile = signal(null);
const dbState = signal(null);
const cssState = signal(null);
const activeClassName = signal("");
const activeClassStateKey = signal("base");
const templatePath = signal("");
const templateAST = signal(null);
const selectedNodeID = signal("");
const activeViewport = signal("desktop");
const snapshotsState = signal([]);

function getCsrfToken() {
  const meta = document.querySelector('meta[name="grex-csrf"]');
  return meta ? meta.getAttribute("content") || "" : "";
}

function replaceChildrenSafe(container, nodes) {
  while (container.firstChild) {
    container.removeChild(container.firstChild);
  }
  for (const node of nodes) {
    container.appendChild(node);
  }
}

async function apiFetch(method, url, body) {
  const opts = {
    method,
    headers: { "Content-Type": "application/json" },
  };
  if (method !== "GET") {
    opts.headers["X-CSRF-Token"] = getCsrfToken();
  }
  if (body !== undefined) {
    opts.body = JSON.stringify(body);
  }
  const resp = await fetch(url, opts);
  const data = await resp.json();
  if (!resp.ok || data.ok === false) {
    throw new Error(data.error || `HTTP ${resp.status}`);
  }
  return data;
}

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) {
    node.className = className;
  }
  if (text !== undefined) {
    node.textContent = String(text);
  }
  return node;
}

function refreshLiveCssLink() {
  const link = document.getElementById("live-project-css");
  if (link) {
    link.setAttribute("href", `/api/app/live.css?v=${Date.now()}`);
  }
}

function buildFileTreeNodes(node, scope, repo) {
  if (!node) {
    return null;
  }
  const li = document.createElement("li");
  if (node.kind === "dir") {
    const details = document.createElement("details");
    details.open = node.rel_path === "" || !node.rel_path.includes("/");
    const summary = document.createElement("summary");
    summary.className = "tree-item-btn";
    summary.appendChild(createStudioIcon(node.read_only ? "lock" : "folder"));
    summary.appendChild(document.createTextNode(node.name));
    details.appendChild(summary);
    if (Array.isArray(node.children) && node.children.length > 0) {
      const ul = document.createElement("ul");
      for (const ch of node.children) {
        const childLi = buildFileTreeNodes(ch, scope, repo);
        if (childLi) {
          ul.appendChild(childLi);
        }
      }
      details.appendChild(ul);
    }
    li.appendChild(details);
    return li;
  }

  const btn = el("button", "tree-item-btn");
  btn.type = "button";
  btn.appendChild(createStudioIcon(node.read_only ? "lock" : "file"));
  btn.appendChild(document.createTextNode(node.name));
  btn.addEventListener("click", () => openFile(scope, repo, node.rel_path));
  li.appendChild(btn);
  return li;
}

async function openFile(scope, repo, path) {
  try {
    statusText.set(`Loading ${path}...`);
    const q = new URLSearchParams({ scope, repo, path });
    const data = await apiFetch("GET", `/api/app/file?${q.toString()}`);
    selectedFile.set(data.file);
    statusText.set(data.file.read_only ? `Read-Only: ${path}` : `Loaded: ${path}`);
  } catch (err) {
    statusText.set(`Error: ${err.message}`);
  }
}

async function loadFileMap() {
  const data = await apiFetch("GET", "/api/app/file-map");
  fileMapState.set(data);
  const activeProj = data.active?.project;
  const headerSubtitle = document.getElementById("studio-active-project");
  if (headerSubtitle && activeProj) {
    headerSubtitle.textContent = `${activeProj.name} (${activeProj.root})`;
  }

  const activeTreeEl = document.getElementById("active-file-tree");
  if (activeTreeEl && data.active?.root) {
    const rootLi = buildFileTreeNodes(data.active.root, "active", activeProj.name);
    replaceChildrenSafe(activeTreeEl, rootLi ? [rootLi] : []);
  }

  const sibEl = document.getElementById("sibling-project-list");
  if (sibEl) {
    const items = [];
    for (const sib of data.siblings || []) {
      const li = buildFileTreeNodes(sib.root, "sibling", sib.project.name);
      if (li) {
        items.push(li);
      }
    }
    if (items.length === 0) {
      items.push(el("li", "studio-subtitle", "No sibling *.progress directories found."));
    }
    replaceChildrenSafe(sibEl, items);
  }

  // Populate .grab.html template selector
  const tplSelect = document.getElementById("select-template-file");
  if (tplSelect) {
    const htmlFiles = (data.active?.files || []).filter((f) => f.ext === ".grab.html");
    const opts = htmlFiles.map((f) => {
      const opt = document.createElement("option");
      opt.value = f.rel_path;
      opt.textContent = f.rel_path;
      return opt;
    });
    replaceChildrenSafe(tplSelect, opts);
    if (htmlFiles.length > 0 && !templatePath.peek()) {
      await loadTemplateIntoCanvas(htmlFiles[0].rel_path);
    }
  }
}

async function loadDBInspect() {
  const data = await apiFetch("GET", "/api/app/db/inspect");
  dbState.set(data.inspect);
}

async function loadCSSState() {
  const data = await apiFetch("GET", "/api/app/css");
  cssState.set(data.css);
  const names = Object.keys(data.css?.classes || {}).sort();
  if (names.length > 0 && !activeClassName.peek()) {
    activeClassName.set(names[0]);
  }
}

async function loadSnapshots() {
  const data = await apiFetch("GET", "/api/app/snapshots");
  snapshotsState.set(data.snapshots || []);
}

async function loadTemplateIntoCanvas(relPath) {
  if (!relPath) {
    return;
  }
  const q = new URLSearchParams({ scope: "active", path: relPath });
  const data = await apiFetch("GET", `/api/app/template/parse?${q.toString()}`);
  templatePath.set(relPath);
  templateAST.set(data.template);
  const firstEl = findFirstElementNode(data.template?.root);
  selectedNodeID.set(firstEl ? firstEl.id : "");
}

function findFirstElementNode(node) {
  if (!node) {
    return null;
  }
  if (node.kind === "element" && !["html", "head", "meta", "title", "link"].includes(node.tag)) {
    return node;
  }
  for (const ch of node.children || []) {
    const found = findFirstElementNode(ch);
    if (found) {
      return found;
    }
  }
  return null;
}

function findNodeAndParent(root, id, parent = null) {
  if (!root) {
    return null;
  }
  if (root.id === id) {
    return { node: root, parent };
  }
  for (let i = 0; i < (root.children || []).length; i++) {
    const hit = findNodeAndParent(root.children[i], id, root);
    if (hit) {
      return hit;
    }
  }
  return null;
}

function renderSelectedFileDetail(detail) {
  const titleEl = document.getElementById("file-detail-title");
  const badgeEl = document.getElementById("file-detail-badge");
  const shaEl = document.getElementById("file-detail-sha");
  const whatEl = document.getElementById("file-detail-what");
  const delEl = document.getElementById("file-detail-deleted");
  const contentEl = document.getElementById("file-detail-content");
  const openBtn = document.getElementById("btn-open-in-canvas");
  if (!detail) {
    return;
  }
  titleEl.textContent = `${detail.repo}/${detail.rel_path}`;
  badgeEl.textContent = detail.read_only ? "Read-Only Sibling" : "Active (Writable)";
  badgeEl.className = detail.read_only ? "badge-pill is-warn" : "badge-pill is-pass";
  shaEl.textContent = `SHA-256: ${detail.sha256} (${detail.size_bytes} bytes)`;
  whatEl.textContent = detail.what_it_does;
  delEl.textContent = detail.if_deleted;
  contentEl.textContent = detail.content;
  openBtn.hidden = detail.read_only || detail.ext !== ".grab.html";
}

function renderDBInspector(rep) {
  if (!rep) {
    return;
  }
  const sumBar = document.getElementById("db-summary-bar");
  const noticesEl = document.getElementById("db-notices-list");
  const gridEl = document.getElementById("db-tables-grid");
  const s = rep.summary;

  const cards = [
    ["Tables", String(s.total_tables), "is-pass"],
    ["Columns", String(s.total_columns), "is-pass"],
    ["TEXT Compliant", String(s.text_compliant_count), "is-pass"],
    ["VARCHAR Violations", String(s.varchar_violations), s.varchar_violations > 0 ? "is-fail" : "is-pass"],
    ["int64 (BIGINT) Compliant", String(s.int64_compliant_count), "is-pass"],
    ["Float/Money Violations", String(s.float_violations), s.float_violations > 0 ? "is-fail" : "is-pass"],
  ].map(([lbl, val, cls]) => {
    const card = el("article", "kpi-card");
    card.appendChild(el("span", "studio-subtitle", lbl));
    card.appendChild(el("strong", `badge-pill ${cls}`, val));
    return card;
  });
  replaceChildrenSafe(sumBar, cards);

  replaceChildrenSafe(
    noticesEl,
    (rep.notices || []).map((n) => el("li", "badge-pill is-warn", n))
  );

  const tableCards = (rep.tables || []).map((tbl) => {
    const card = el("article", "db-table-card");
    const hdr = el("header", "panel-header");
    hdr.appendChild(el("h3", "", `${tbl.name} (${tbl.engine})`));
    hdr.appendChild(el("span", tbl.violations > 0 ? "badge-pill is-fail" : "badge-pill is-pass", `${tbl.violations} violations`));
    card.appendChild(hdr);
    card.appendChild(el("p", "mono-meta", tbl.source));

    const table = document.createElement("table");
    const thead = document.createElement("thead");
    const headRow = document.createElement("tr");
    for (const h of ["Column", "Type", "TEXT", "int64", "Status"]) {
      headRow.appendChild(el("th", "", h));
    }
    thead.appendChild(headRow);
    table.appendChild(thead);

    const tbody = document.createElement("tbody");
    for (const col of tbl.columns || []) {
      const tr = document.createElement("tr");
      tr.appendChild(el("td", "", col.name));
      tr.appendChild(el("td", "mono-meta", col.data_type));
      tr.appendChild(el("td", "", col.text_compliant ? "OK" : "VARCHAR"));
      tr.appendChild(el("td", "", col.int64_compliant ? "OK" : "Check"));
      tr.appendChild(el("td", "", col.status.toUpperCase()));
      tbody.appendChild(tr);
    }
    table.appendChild(tbody);
    card.appendChild(table);
    return card;
  });
  if (tableCards.length === 0) {
    tableCards.push(el("p", "studio-subtitle", "No SQLite databases, PostgreSQL tables, or migration DDL found in this workspace."));
  }
  replaceChildrenSafe(gridEl, tableCards);
}

function renderCSSManager(st) {
  if (!st) {
    return;
  }
  const meterEl = document.getElementById("wcag-meter-list");
  const meterCards = (st.contrast || []).map((ev) => {
    const card = el("article", "wcag-card");
    card.appendChild(el("strong", "", `${ev.label} (${ev.mode})`));
    card.appendChild(el("span", "mono-meta", `${ev.fg_token}: ${ev.fg_color} on ${ev.bg_token}: ${ev.bg_color}`));
    const pillCls = ev.aaa_pass || ev.aa_pass ? "is-pass" : "is-fail";
    card.appendChild(el("span", `badge-pill ${pillCls}`, `${ev.ratio}:1 — AA ${ev.aa_pass ? "PASS" : "FAIL"} / AAA ${ev.aaa_pass ? "PASS" : "FAIL"}`));
    return card;
  });
  replaceChildrenSafe(meterEl, meterCards);

  const tokListEl = document.getElementById("token-editors-list");
  const tokCards = [];
  for (const [scopeKey, mapObj] of [
    ["base_tokens", st.base_tokens],
    ["light_tokens", st.light_tokens],
    ["dark_tokens", st.dark_tokens],
  ]) {
    const card = el("fieldset", "token-card");
    card.appendChild(el("legend", "", scopeKey.replace("_", " ").toUpperCase()));
    for (const k of Object.keys(mapObj || {}).sort()) {
      const lbl = el("label", "field-label");
      lbl.appendChild(el("span", "", k));
      const inp = document.createElement("input");
      inp.type = "text";
      inp.value = mapObj[k];
      inp.addEventListener("change", () => {
        const next = structuredClone(cssState.peek());
        next[scopeKey][k] = inp.value.trim();
        cssState.set(next);
      });
      lbl.appendChild(inp);
      card.appendChild(lbl);
    }
    tokCards.push(card);
  }
  replaceChildrenSafe(tokListEl, tokCards);

  const clsListEl = document.getElementById("css-class-list");
  const curCls = activeClassName.get();
  const clsItems = Object.keys(st.classes || {})
    .sort()
    .map((cname) => {
      const li = document.createElement("li");
      const btn = el("button", cname === curCls ? "studio-btn studio-btn-primary" : "studio-btn", `.grex-c-${cname}`);
      btn.type = "button";
      btn.addEventListener("click", () => activeClassName.set(cname));
      li.appendChild(btn);
      return li;
    });
  replaceChildrenSafe(clsListEl, clsItems);

  const headingEl = document.getElementById("active-class-heading");
  const propRowsEl = document.getElementById("class-prop-rows");
  const stateKey = activeClassStateKey.get();
  if (!curCls || !st.classes?.[curCls]) {
    headingEl.textContent = "Select or create a .grex-c-* class";
    replaceChildrenSafe(propRowsEl, []);
    return;
  }
  headingEl.textContent = `.grex-c-${curCls} [${stateKey}]`;
  const propsMap = st.classes[curCls][stateKey] || {};
  const rows = Object.keys(propsMap)
    .sort()
    .map((prop) => {
      const row = el("section", "prop-row");
      row.appendChild(el("span", "mono-meta", `${prop}: ${propsMap[prop]};`));
      const rmBtn = el("button", "studio-btn", "Remove");
      rmBtn.type = "button";
      rmBtn.addEventListener("click", () => {
        const next = structuredClone(cssState.peek());
        if (next.classes[curCls]?.[stateKey]) {
          delete next.classes[curCls][stateKey][prop];
        }
        cssState.set(next);
      });
      row.appendChild(rmBtn);
      return row;
    });
  replaceChildrenSafe(propRowsEl, rows);
}

function renderStructureTreeNode(node) {
  const li = document.createElement("li");
  if (node.kind === "text") {
    return null;
  }
  const selID = selectedNodeID.get();
  const btn = el("button", node.id === selID ? "tree-item-btn is-selected" : "tree-item-btn", `<${node.tag}>${node.classes?.length ? " ." + node.classes.join(".") : ""}`);
  btn.type = "button";
  btn.addEventListener("click", () => selectedNodeID.set(node.id));
  li.appendChild(btn);
  const childEls = (node.children || []).map(renderStructureTreeNode).filter(Boolean);
  if (childEls.length > 0) {
    const ul = document.createElement("ul");
    for (const c of childEls) {
      ul.appendChild(c);
    }
    li.appendChild(ul);
  }
  return li;
}

function renderCanvasNode(node) {
  if (!node) {
    return null;
  }
  if (node.kind === "text") {
    const span = document.createElement("span");
    for (const seg of node.segments || []) {
      if (seg.kind === "binding") {
        span.appendChild(el("span", "grex-binding-pill", `{${seg.name}}`));
      } else {
        span.appendChild(document.createTextNode(seg.text));
      }
    }
    return span;
  }
  if (["html", "head", "meta", "title", "link", "script"].includes(node.tag)) {
    return null;
  }
  const tagMap = { body: "section", "#document": "section" };
  const safeTag = tagMap[node.tag] || node.tag || "section";
  const elem = document.createElement(safeTag);
  const selID = selectedNodeID.get();
  const grexClasses = (node.classes || []).map((c) => (c.startsWith("grex-c-") ? c : `grex-c-${c}`));
  elem.className = ["grex-canvas-node", ...grexClasses, node.id === selID ? "grex-selected" : ""].filter(Boolean).join(" ");
  elem.setAttribute("data-grex-node", node.id);
  elem.setAttribute("draggable", "true");
  elem.addEventListener("click", (ev) => {
    ev.stopPropagation();
    selectedNodeID.set(node.id);
  });
  elem.addEventListener("dragstart", (ev) => {
    ev.stopPropagation();
    ev.dataTransfer?.setData("text/plain", node.id);
  });
  elem.addEventListener("dragover", (ev) => {
    ev.preventDefault();
  });
  elem.addEventListener("drop", (ev) => {
    ev.preventDefault();
    ev.stopPropagation();
    const draggedID = ev.dataTransfer?.getData("text/plain");
    if (draggedID && draggedID !== node.id) {
      reorderRelativeToTarget(draggedID, node.id);
    }
  });
  for (const ch of node.children || []) {
    const childEl = renderCanvasNode(ch);
    if (childEl) {
      elem.appendChild(childEl);
    }
  }
  return elem;
}

function reorderRelativeToTarget(draggedID, targetID) {
  const ast = structuredClone(templateAST.peek());
  const dHit = findNodeAndParent(ast?.root, draggedID);
  const tHit = findNodeAndParent(ast?.root, targetID);
  if (!dHit?.parent || !tHit?.parent || dHit.parent.id !== tHit.parent.id) {
    return;
  }
  const arr = dHit.parent.children;
  const fromIdx = arr.findIndex((c) => c.id === draggedID);
  const toIdx = arr.findIndex((c) => c.id === targetID);
  if (fromIdx < 0 || toIdx < 0) {
    return;
  }
  const [moved] = arr.splice(fromIdx, 1);
  arr.splice(toIdx, 0, moved);
  templateAST.set(ast);
}

function moveSelectedNode(delta) {
  const ast = structuredClone(templateAST.peek());
  const id = selectedNodeID.peek();
  const hit = findNodeAndParent(ast?.root, id);
  if (!hit?.parent) {
    return;
  }
  const arr = hit.parent.children;
  const idx = arr.findIndex((c) => c.id === id);
  const nextIdx = idx + delta;
  if (idx < 0 || nextIdx < 0 || nextIdx >= arr.length) {
    return;
  }
  const [moved] = arr.splice(idx, 1);
  arr.splice(nextIdx, 0, moved);
  templateAST.set(ast);
}

function renderTemplateCanvas(ast) {
  if (!ast?.root) {
    return;
  }
  const treeEl = document.getElementById("template-structure-tree");
  const topNodes = [];
  for (const ch of ast.root.children || []) {
    if (ch.tag === "html") {
      for (const hch of ch.children || []) {
        if (hch.tag === "body") {
          for (const bch of hch.children || []) {
            const li = renderStructureTreeNode(bch);
            if (li) topNodes.push(li);
          }
        }
      }
    } else {
      const li = renderStructureTreeNode(ch);
      if (li) topNodes.push(li);
    }
  }
  replaceChildrenSafe(treeEl, topNodes);

  const stage = document.getElementById("visual-canvas-stage");
  const vp = activeViewport.get();
  stage.className = `visual-canvas-stage grex-vp-${vp}`;
  const previewChildren = [];
  for (const ch of ast.root.children || []) {
    if (ch.tag === "html") {
      for (const hch of ch.children || []) {
        if (hch.tag === "body") {
          for (const bch of hch.children || []) {
            const c = renderCanvasNode(bch);
            if (c) previewChildren.push(c);
          }
        }
      }
    } else {
      const c = renderCanvasNode(ch);
      if (c) previewChildren.push(c);
    }
  }
  replaceChildrenSafe(stage, previewChildren);

  const purityBadge = document.getElementById("template-purity-badge");
  const divCount = ast.audit?.div_count ?? 0;
  purityBadge.textContent = `divCount: ${divCount} | inlineStyle: ${ast.audit?.inline_style_count ?? 0}`;
  purityBadge.className = divCount === 0 ? "badge-pill is-pass" : "badge-pill is-fail";

  renderBlockInspector(ast);
}

function renderBlockInspector(ast) {
  const lbl = document.getElementById("inspector-selected-label");
  const segBox = document.getElementById("inspector-text-segments");
  const clsBox = document.getElementById("inspector-class-toggles");
  const hit = findNodeAndParent(ast?.root, selectedNodeID.get());
  if (!hit) {
    lbl.textContent = "Click any semantic block on canvas or outline tree.";
    replaceChildrenSafe(segBox, []);
    replaceChildrenSafe(clsBox, []);
    return;
  }
  const node = hit.node;
  lbl.textContent = `<${node.tag}> (${node.id})`;

  const textEditors = [];
  for (const ch of node.children || []) {
    if (ch.kind !== "text") {
      continue;
    }
    for (let idx = 0; idx < (ch.segments || []).length; idx++) {
      const seg = ch.segments[idx];
      if (seg.kind === "binding") {
        textEditors.push(el("span", "grex-binding-pill", `{${seg.name}} (protected)`));
        continue;
      }
      const inp = document.createElement("input");
      inp.type = "text";
      inp.value = seg.text;
      inp.addEventListener("change", () => {
        const nextAST = structuredClone(templateAST.peek());
        const target = findNodeAndParent(nextAST.root, node.id)?.node;
        const tNode = target?.children?.find((c) => c.id === ch.id);
        if (tNode?.segments?.[idx]) {
          tNode.segments[idx].text = inp.value;
          tNode.text = tNode.segments.map((s) => (s.kind === "binding" ? `{${s.name}}` : s.text)).join("");
          templateAST.set(nextAST);
        }
      });
      textEditors.push(inp);
    }
  }
  if (textEditors.length === 0) {
    textEditors.push(el("p", "studio-subtitle", "No direct text segments on this container."));
  }
  replaceChildrenSafe(segBox, textEditors);

  const availClasses = Object.keys(cssState.get()?.classes || {}).sort();
  const curClasses = new Set(node.classes || []);
  const toggles = availClasses.map((cname) => {
    const full = `grex-c-${cname}`;
    const li = document.createElement("li");
    const chk = document.createElement("input");
    chk.type = "checkbox";
    chk.checked = curClasses.has(full) || curClasses.has(cname);
    chk.addEventListener("change", () => {
      const nextAST = structuredClone(templateAST.peek());
      const target = findNodeAndParent(nextAST.root, node.id)?.node;
      if (!target) {
        return;
      }
      const set = new Set((target.classes || []).filter((c) => c !== full && c !== cname));
      if (chk.checked) {
        set.add(full);
      }
      target.classes = Array.from(set);
      templateAST.set(nextAST);
    });
    const wrap = el("label", "tree-item-btn");
    wrap.appendChild(chk);
    wrap.appendChild(document.createTextNode(`.${full}`));
    li.appendChild(wrap);
    return li;
  });
  replaceChildrenSafe(clsBox, toggles);
}

function renderSnapshots(snaps) {
  const listEl = document.getElementById("snapshots-list");
  if (!listEl) {
    return;
  }
  const items = (snaps || []).slice(0, 12).map((s) => {
    const li = el("li", "prop-row");
    li.appendChild(el("span", "mono-meta", `${s.snapshot_id} — ${s.summary}`));
    const btn = el("button", "studio-btn", "Restore");
    btn.type = "button";
    btn.addEventListener("click", async () => {
      try {
        await apiFetch("POST", `/api/app/snapshots/${encodeURIComponent(s.snapshot_id)}/restore`, {});
        statusText.set(`Restored snapshot ${s.snapshot_id}`);
        refreshLiveCssLink();
        await Promise.all([loadCSSState(), loadSnapshots(), templatePath.peek() ? loadTemplateIntoCanvas(templatePath.peek()) : Promise.resolve()]);
      } catch (err) {
        statusText.set(`Restore error: ${err.message}`);
      }
    });
    li.appendChild(btn);
    return li;
  });
  replaceChildrenSafe(listEl, items);
}

function wireEvents() {
  const brandSlot = document.getElementById("studio-brand-icon");
  if (brandSlot) {
    brandSlot.appendChild(createStudioIcon("brand"));
  }

  for (const btn of document.querySelectorAll(".studio-tab-btn")) {
    btn.addEventListener("click", () => {
      activeTool.set(btn.getAttribute("data-tool"));
    });
  }

  document.getElementById("btn-theme-toggle")?.addEventListener("click", () => {
    themeMode.set(themeMode.peek() === "light" ? "dark" : "light");
  });

  document.getElementById("btn-refresh-files")?.addEventListener("click", () => loadFileMap());
  document.getElementById("btn-refresh-db")?.addEventListener("click", () => loadDBInspect());
  document.getElementById("btn-open-in-canvas")?.addEventListener("click", async () => {
    const f = selectedFile.peek();
    if (f && !f.read_only && f.ext === ".grab.html") {
      await loadTemplateIntoCanvas(f.rel_path);
      activeTool.set("canvas");
    }
  });

  document.getElementById("select-template-file")?.addEventListener("change", (ev) => {
    loadTemplateIntoCanvas(ev.target.value);
  });

  for (const btn of document.querySelectorAll(".vp-btn")) {
    btn.addEventListener("click", () => {
      activeViewport.set(btn.getAttribute("data-vp"));
    });
  }

  for (const btn of document.querySelectorAll(".state-tab-btn")) {
    btn.addEventListener("click", () => {
      activeClassStateKey.set(btn.getAttribute("data-state"));
    });
  }

  document.getElementById("btn-move-up")?.addEventListener("click", () => moveSelectedNode(-1));
  document.getElementById("btn-move-down")?.addEventListener("click", () => moveSelectedNode(1));

  document.addEventListener("keydown", (ev) => {
    if (activeTool.peek() === "canvas" && ev.altKey) {
      if (ev.key === "ArrowUp") {
        ev.preventDefault();
        moveSelectedNode(-1);
      } else if (ev.key === "ArrowDown") {
        ev.preventDefault();
        moveSelectedNode(1);
      }
    }
  });

  document.getElementById("btn-eval-contrast")?.addEventListener("click", async () => {
    try {
      const fg = document.getElementById("input-wcag-fg").value;
      const bg = document.getElementById("input-wcag-bg").value;
      const res = await apiFetch("POST", "/api/app/css/contrast", { fg_color: fg, bg_color: bg });
      const ev = res.contrast;
      document.getElementById("wcag-custom-result").textContent =
        `${ev.ratio}:1 — WCAG AA ${ev.aa_pass ? "PASS" : "FAIL"} | WCAG AAA ${ev.aaa_pass ? "PASS" : "FAIL"}`;
    } catch (err) {
      document.getElementById("wcag-custom-result").textContent = err.message;
    }
  });

  document.getElementById("btn-save-tokens")?.addEventListener("click", async () => {
    try {
      const st = cssState.peek();
      await apiFetch("POST", "/api/app/tokens/save", {
        scope: "active",
        path: st.tokens_path,
        base_tokens: st.base_tokens,
        light_tokens: st.light_tokens,
        dark_tokens: st.dark_tokens,
      });
      refreshLiveCssLink();
      await Promise.all([loadCSSState(), loadSnapshots()]);
      statusText.set("Saved tokens.css with SHA-256 snapshot");
    } catch (err) {
      statusText.set(`Save failed: ${err.message}`);
    }
  });

  document.getElementById("form-new-class")?.addEventListener("submit", (ev) => {
    ev.preventDefault();
    const raw = document.getElementById("input-new-class-name").value.trim().replace(/^\.grex-c-/, "");
    if (!raw) return;
    const next = structuredClone(cssState.peek());
    next.classes = next.classes || {};
    if (!next.classes[raw]) {
      next.classes[raw] = { base: {} };
    }
    cssState.set(next);
    activeClassName.set(raw);
    document.getElementById("input-new-class-name").value = "";
  });

  document.getElementById("form-add-class-prop")?.addEventListener("submit", (ev) => {
    ev.preventDefault();
    const cls = activeClassName.peek();
    const stateKey = activeClassStateKey.peek();
    const prop = document.getElementById("input-class-prop-name").value.trim();
    const val = document.getElementById("input-class-prop-val").value.trim();
    if (!cls || !prop || !val) return;
    const next = structuredClone(cssState.peek());
    next.classes[cls][stateKey] = next.classes[cls][stateKey] || {};
    next.classes[cls][stateKey][prop] = val;
    cssState.set(next);
    document.getElementById("input-class-prop-name").value = "";
    document.getElementById("input-class-prop-val").value = "";
  });

  document.getElementById("btn-save-classes")?.addEventListener("click", async () => {
    try {
      const st = cssState.peek();
      await apiFetch("POST", "/api/app/classes/save", {
        scope: "active",
        path: st.builder_path,
        classes: st.classes,
      });
      refreshLiveCssLink();
      await Promise.all([loadCSSState(), loadSnapshots()]);
      statusText.set("Saved builder.css with SHA-256 snapshot");
    } catch (err) {
      statusText.set(`Class save failed: ${err.message}`);
    }
  });

  document.getElementById("btn-save-template")?.addEventListener("click", async () => {
    try {
      const path = templatePath.peek();
      const ast = templateAST.peek();
      if (!path || !ast) return;
      await apiFetch("POST", "/api/app/template/save", {
        scope: "active",
        path,
        ast,
        summary: `Visual edit of ${path}`,
      });
      await Promise.all([loadTemplateIntoCanvas(path), loadSnapshots()]);
      statusText.set(`Saved ${path} with SHA-256 snapshot`);
    } catch (err) {
      statusText.set(`Template save failed: ${err.message}`);
    }
  });
}

function setupEffects() {
  effect(() => {
    const tool = activeTool.get();
    for (const btn of document.querySelectorAll(".studio-tab-btn")) {
      const active = btn.getAttribute("data-tool") === tool;
      btn.className = active ? "studio-tab-btn is-active" : "studio-tab-btn";
    }
    for (const key of ["files", "db", "css", "canvas"]) {
      const panel = document.getElementById(`panel-${key}`);
      if (panel) {
        panel.hidden = key !== tool;
      }
    }
  });

  effect(() => {
    const mode = themeMode.get();
    document.documentElement.setAttribute("data-grex-theme", mode);
    const btn = document.getElementById("btn-theme-toggle");
    if (btn) {
      btn.textContent = mode === "dark" ? "Theme: Dark" : "Theme: Light";
    }
  });

  effect(() => {
    const pill = document.getElementById("studio-status-pill");
    if (pill) {
      pill.textContent = statusText.get();
    }
  });

  effect(() => {
    renderSelectedFileDetail(selectedFile.get());
  });

  effect(() => {
    renderDBInspector(dbState.get());
  });

  effect(() => {
    const st = cssState.get();
    activeClassName.get();
    const sk = activeClassStateKey.get();
    for (const btn of document.querySelectorAll(".state-tab-btn")) {
      btn.className = btn.getAttribute("data-state") === sk ? "state-tab-btn is-active" : "state-tab-btn";
    }
    renderCSSManager(st);
  });

  effect(() => {
    const ast = templateAST.get();
    selectedNodeID.get();
    const vp = activeViewport.get();
    for (const btn of document.querySelectorAll(".vp-btn")) {
      btn.className = btn.getAttribute("data-vp") === vp ? "vp-btn is-active" : "vp-btn";
    }
    renderTemplateCanvas(ast);
  });

  effect(() => {
    renderSnapshots(snapshotsState.get());
  });
}

async function boot() {
  wireEvents();
  setupEffects();
  await Promise.all([loadFileMap(), loadDBInspect(), loadCSSState(), loadSnapshots()]);
}

boot().catch((err) => {
  statusText.set(`Boot error: ${err.message}`);
});
