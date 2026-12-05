import { signal, effect, batch } from "/grex/grex.js";

const SVG_NS = "http://www.w3.org/2000/svg";
const RING_RADIUS = 36;
const RING_CIRCUMFERENCE = 2 * Math.PI * RING_RADIUS;

const activeStep = signal(1);
const wizardState = signal(null);
const pollTimer = signal(null);
const dirTouched = signal(false);

function slugifyName(name) {
  const cleaned = String(name || "")
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
  return cleaned || "my-grab-app";
}

function createSvgIcon(kind) {
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "2");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");

  const path = document.createElementNS(SVG_NS, "path");
  if (kind === "check") {
    svg.setAttribute("class", "icon-ok");
    path.setAttribute("d", "M20 6L9 17l-5-5");
  } else if (kind === "warn") {
    svg.setAttribute("class", "icon-missing");
    path.setAttribute("d", "M12 9v4m0 4h.01M10.29 3.86L1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0z");
  } else {
    svg.setAttribute("class", "icon-ok");
    path.setAttribute("d", "M12 2l3 6 6 1-4 4 1 6-6-3-6 3 1-6-4-4 6-1z");
  }
  svg.appendChild(path);
  return svg;
}

function createRadialRingNode(percent, titleText, detailText, status) {
  const card = document.createElement("article");
  card.className = "ring-card";
  card.setAttribute("data-status", status || "pending");

  const wrap = document.createElement("section");
  wrap.className = "ring-wrap";

  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("class", "ring-svg");
  svg.setAttribute("viewBox", "0 0 96 96");

  const track = document.createElementNS(SVG_NS, "circle");
  track.setAttribute("class", "ring-track");
  track.setAttribute("cx", "48");
  track.setAttribute("cy", "48");
  track.setAttribute("r", String(RING_RADIUS));

  const fill = document.createElementNS(SVG_NS, "circle");
  fill.setAttribute("class", "ring-fill");
  fill.setAttribute("cx", "48");
  fill.setAttribute("cy", "48");
  fill.setAttribute("r", String(RING_RADIUS));
  fill.setAttribute("stroke-dasharray", RING_CIRCUMFERENCE.toFixed(2));
  const clamped = Math.max(0, Math.min(100, Number(percent || 0)));
  const offset = RING_CIRCUMFERENCE * (1 - clamped / 100);
  fill.setAttribute("stroke-dashoffset", offset.toFixed(2));

  svg.appendChild(track);
  svg.appendChild(fill);

  const pctLabel = document.createElement("span");
  pctLabel.className = "ring-percent";
  pctLabel.textContent = `${clamped}%`;

  wrap.appendChild(svg);
  wrap.appendChild(pctLabel);

  const h3 = document.createElement("h3");
  h3.className = "ring-title";
  h3.textContent = titleText;

  const p = document.createElement("p");
  p.className = "ring-detail";
  p.textContent = detailText;

  card.appendChild(wrap);
  card.appendChild(h3);
  card.appendChild(p);
  return card;
}

function replaceChildrenSafe(container, nodes) {
  while (container.firstChild) {
    container.removeChild(container.firstChild);
  }
  for (const node of nodes) {
    container.appendChild(node);
  }
}

async function apiJSON(method, path, body) {
  const opts = {
    method,
    headers: { "Content-Type": "application/json" },
  };
  if (body !== undefined) {
    opts.body = JSON.stringify(body);
  }
  const resp = await fetch(path, opts);
  const data = await resp.json();
  if (!resp.ok) {
    throw new Error(data.error || `HTTP ${resp.status}`);
  }
  return data;
}

function collectConfig() {
  const webServerEl = document.querySelector('input[name="web_server"]:checked');
  const dbEngineEl = document.querySelector('input[name="database_engine"]:checked');
  const dbModeEl = document.querySelector('input[name="db_mode"]:checked');
  const selectedDbMode = dbModeEl ? dbModeEl.value : "create";

  const dbEngine = dbEngineEl ? dbEngineEl.value : "postgres";
  let dbMode = "create";
  let dbName = document.getElementById("input-db-name").value.trim();
  if (selectedDbMode !== "create") {
    dbMode = "existing";
    dbName = selectedDbMode;
  }

  return {
    project_name: document.getElementById("input-project-name").value.trim() || "my-grab-app",
    target_dir: document.getElementById("input-target-dir").value.trim() || "./my-grab-app",
    web_server: webServerEl ? webServerEl.value : "grisp-nginx",
    database_engine: dbEngine,
    database_mode: dbMode,
    database_name: dbName,
    database_user: document.getElementById("input-db-user").value.trim(),
    database_password: document.getElementById("input-db-password").value,
    schema_template: document.getElementById("select-schema").value,
    seed_starter_data: document.getElementById("toggle-seed-data").checked,
    payments_integration: document.getElementById("select-payments").value,
    fulfillment_integration: document.getElementById("select-fulfillment").value,
    email_integration: document.getElementById("select-email").value,
    enable_grablab: document.getElementById("mod-grablab").checked,
    enable_grex_js: true,
    enable_grex_builder: document.getElementById("mod-grexbuilder").checked,
    enable_grex_ai: document.getElementById("mod-grexai").checked,
    enable_datagrab: document.getElementById("mod-datagrab").checked,
    enable_vps_panel: document.getElementById("mod-vpspanel").checked,
    with_vibe_reports: document.getElementById("mod-vibereports").checked,
    use_cached_audit: true,
  };
}

function renderBanner(state) {
  const banner = document.getElementById("preflight-banner");
  const iconSlot = document.getElementById("banner-icon-slot");
  const title = document.getElementById("banner-title");
  const msg = document.getElementById("banner-message");
  const btnCached = document.getElementById("btn-use-cached");
  const btnAudit = document.getElementById("btn-run-audit");

  const auditState = state.audit_state || {};
  const status = auditState.status || "missing";
  banner.setAttribute("data-state", status);

  if (status === "fresh" && auditState.audit) {
    replaceChildrenSafe(iconSlot, [createSvgIcon("check")]);
    title.textContent = `Cached Audit Ready — ${auditState.audit.readiness_percent}% Toolchain Readiness`;
    msg.textContent = state.pre_flight_notice;
    btnCached.hidden = false;
    btnAudit.textContent = "Re-Audit System Now";
  } else {
    replaceChildrenSafe(iconSlot, [createSvgIcon("warn")]);
    title.textContent = "Pre-Flight System Audit Required";
    msg.textContent = state.pre_flight_notice;
    btnCached.hidden = true;
    btnAudit.textContent = "Run Pre-Flight System Audit";
  }
}

function renderAuditTools(state) {
  const list = document.getElementById("audit-tools-list");
  const audit = state.audit_state && state.audit_state.audit;
  if (!audit || !Array.isArray(audit.tools) || audit.tools.length === 0) {
    const emptyLi = document.createElement("li");
    emptyLi.className = "tool-item";
    emptyLi.textContent = "No audit snapshot saved yet. Click 'Run Pre-Flight System Audit' above to inspect your machine.";
    replaceChildrenSafe(list, [emptyLi]);
    return;
  }

  const items = audit.tools.map((tool) => {
    const li = document.createElement("li");
    li.className = "tool-item";

    const meta = document.createElement("section");
    meta.className = "tool-meta";
    meta.appendChild(createSvgIcon(tool.detected ? "check" : "warn"));

    const copy = document.createElement("section");
    copy.className = "tool-copy";

    const nameEl = document.createElement("strong");
    nameEl.textContent = tool.version ? `${tool.name} (${tool.version})` : tool.name;
    copy.appendChild(nameEl);

    const detailEl = document.createElement("span");
    detailEl.className = "tool-detail";
    detailEl.textContent = tool.detail || (tool.detected ? "Detected" : "Not detected");
    copy.appendChild(detailEl);

    if (!tool.detected && tool.install_command) {
      const cmdEl = document.createElement("code");
      cmdEl.className = "tool-cmd";
      cmdEl.textContent = tool.install_command;
      copy.appendChild(cmdEl);
    }

    meta.appendChild(copy);
    li.appendChild(meta);

    if (!tool.detected) {
      const installBtn = document.createElement("button");
      installBtn.type = "button";
      installBtn.className = "btn btn-secondary";
      installBtn.textContent = "Install Missing Tool";
      installBtn.addEventListener("click", async () => {
        const feedback = document.getElementById("install-feedback");
        const ok = window.confirm(`Run OS installer command for ${tool.name}?\n\n${tool.install_command}\n\nClick OK to confirm.`);
        if (!ok) {
          return;
        }
        installBtn.disabled = true;
        try {
          const res = await apiJSON("POST", "/api/wizard/install-tool", { tool_id: tool.id, confirmed: true });
          feedback.hidden = false;
          feedback.textContent = res.result ? res.result.message : "Install step completed.";
          await refreshState();
        } catch (err) {
          feedback.hidden = false;
          feedback.textContent = `Install notice: ${err.message}`;
        } finally {
          installBtn.disabled = false;
        }
      });
      li.appendChild(installBtn);
    }

    return li;
  });

  replaceChildrenSafe(list, items);
}

function renderDiscovery(disc) {
  const notice = document.getElementById("db-discovery-notice");
  const list = document.getElementById("discovered-db-list");
  if (!disc) {
    return;
  }
  notice.textContent = disc.notice;

  const nodes = (disc.databases || []).map((dbName) => {
    const li = document.createElement("li");
    const label = document.createElement("label");
    label.className = "radio-card";

    const radio = document.createElement("input");
    radio.type = "radio";
    radio.name = "db_mode";
    radio.value = dbName;
    radio.addEventListener("change", updateDbCreateVisibility);

    const span = document.createElement("span");
    span.textContent = `Use existing database: ${dbName}`;

    label.appendChild(radio);
    label.appendChild(span);
    li.appendChild(label);
    return li;
  });

  replaceChildrenSafe(list, nodes);
  updateDbCreateVisibility();
}

function updateDbCreateVisibility() {
  const checked = document.querySelector('input[name="db_mode"]:checked');
  const dbEngineEl = document.querySelector('input[name="database_engine"]:checked');
  const createBox = document.getElementById("db-create-fields");
  const isSqlite = dbEngineEl && dbEngineEl.value === "sqlite";
  createBox.hidden = isSqlite || (checked && checked.value !== "create");
}

function renderProgressAndReady(state) {
  const headerScore = document.getElementById("header-ready-score");
  headerScore.textContent = `${state.ready_score || 0}% Ready`;

  const grid = document.getElementById("progress-rings-grid");
  const stepNodes = (state.steps || []).map((st) =>
    createRadialRingNode(st.percent, `${st.order}. ${st.title}`, st.detail, st.status)
  );
  replaceChildrenSafe(grid, stepNodes);

  const toStep5 = document.getElementById("btn-to-step5");
  toStep5.disabled = state.status !== "staged" || state.ready_score !== 100;

  if (state.status === "staged") {
    const slot = document.getElementById("final-ready-ring-slot");
    replaceChildrenSafe(slot, [
      createRadialRingNode(state.ready_score, `${state.ready_score}% Ready Score`, "Isolated temp staging verified", "done"),
    ]);
    document.getElementById("final-ready-headline").textContent = `${state.ready_score}% Ready Score — Ready to Approve`;
    document.getElementById("final-target-preview").textContent = `Target directory: ${state.config ? state.config.target_dir : ""}`;
    document.getElementById("final-vibe-preview").textContent =
      state.config && state.config.with_vibe_reports
        ? "Vibe Run Summary PDF (specifications/VIBE-RUN-SUMMARY-001.pdf) will be generated upon Approve & Finish."
        : "Vibe PDF Run Reports disabled.";

    const filesList = document.getElementById("staged-files-list");
    const fileNodes = (state.staged_files || []).map((f) => {
      const li = document.createElement("li");
      li.textContent = f;
      return li;
    });
    replaceChildrenSafe(filesList, fileNodes);
  }
}

async function refreshState() {
  const state = await apiJSON("GET", "/api/wizard/state");
  wizardState.set(state);
  return state;
}

async function refreshDatabaseDiscovery() {
  const dbEngineEl = document.querySelector('input[name="database_engine"]:checked');
  const engine = dbEngineEl ? dbEngineEl.value : "postgres";
  const disc = await apiJSON("POST", "/api/wizard/db/discover", { engine });
  renderDiscovery(disc);
}

function stopPolling() {
  const id = pollTimer.peek();
  if (id !== null) {
    clearInterval(id);
    pollTimer.set(null);
  }
}

function startPolling() {
  stopPolling();
  const id = setInterval(async () => {
    try {
      const prog = await apiJSON("GET", "/api/wizard/progress");
      const current = wizardState.peek() || {};
      wizardState.set({ ...current, ...prog });
      if (prog.status === "staged") {
        stopPolling();
        await refreshState();
        activeStep.set(5);
      } else if (prog.status === "error") {
        stopPolling();
        const errBox = document.getElementById("execute-error-box");
        errBox.hidden = false;
        errBox.textContent = prog.error || "Wizard staging failed.";
        activeStep.set(3);
      }
    } catch (_) {
      stopPolling();
    }
  }, 150);
  pollTimer.set(id);
}

function applyPreset(presetId) {
  const projSlug = slugifyName(document.getElementById("input-project-name").value).replace(/-/g, "_");
  const randBytes = new Uint8Array(8);
  crypto.getRandomValues(randBytes);
  const randHex = Array.from(randBytes, (b) => b.toString(16).padStart(2, "0")).join("");

  const dbNameInput = document.getElementById("input-db-name");
  const dbUserInput = document.getElementById("input-db-user");
  const dbPassInput = document.getElementById("input-db-password");

  if (presetId === "postgres-dev") {
    dbNameInput.value = "grab_app_db";
    dbUserInput.value = "grab_dev";
  } else if (presetId === "cms-prod") {
    dbNameInput.value = "grablab_cms";
    dbUserInput.value = "grablab_owner";
  } else {
    dbNameInput.value = projSlug;
    dbUserInput.value = `${projSlug}_user`;
  }
  dbPassInput.value = `grb_${randHex}`;
}

function wireEvents() {
  const nameInput = document.getElementById("input-project-name");
  const dirInput = document.getElementById("input-target-dir");

  dirInput.addEventListener("input", () => dirTouched.set(true));
  nameInput.addEventListener("input", () => {
    const slug = slugifyName(nameInput.value);
    if (!dirTouched.peek()) {
      dirInput.value = `./${slug}`;
    }
    const sqlSlug = slug.replace(/-/g, "_");
    document.getElementById("input-db-name").value = sqlSlug;
    document.getElementById("input-db-user").value = `${sqlSlug}_user`;
  });

  document.querySelectorAll(".step-pill").forEach((btn) => {
    btn.addEventListener("click", () => {
      const target = Number(btn.getAttribute("data-step"));
      if (target >= 1 && target <= 3) {
        activeStep.set(target);
      }
    });
  });

  document.getElementById("btn-run-audit").addEventListener("click", async () => {
    await apiJSON("POST", "/api/wizard/audit", {});
    await refreshState();
  });
  document.getElementById("btn-step1-reaudit").addEventListener("click", async () => {
    await apiJSON("POST", "/api/wizard/audit", {});
    await refreshState();
  });
  document.getElementById("btn-use-cached").addEventListener("click", () => activeStep.set(2));
  document.getElementById("btn-to-step2").addEventListener("click", () => activeStep.set(2));
  document.getElementById("btn-back-step1").addEventListener("click", () => activeStep.set(1));
  document.getElementById("btn-to-step3").addEventListener("click", async () => {
    activeStep.set(3);
    await refreshDatabaseDiscovery();
  });
  document.getElementById("btn-back-step2").addEventListener("click", () => activeStep.set(2));
  document.getElementById("btn-refresh-db").addEventListener("click", refreshDatabaseDiscovery);

  document.querySelectorAll('input[name="database_engine"]').forEach((el) => {
    el.addEventListener("change", refreshDatabaseDiscovery);
  });
  document.getElementById("radio-db-create").addEventListener("change", updateDbCreateVisibility);

  // Custom click-anywhere preset dropdown
  const presetTrigger = document.getElementById("db-preset-trigger");
  const presetMenu = document.getElementById("db-preset-menu");
  presetTrigger.addEventListener("click", (ev) => {
    ev.stopPropagation();
    const nextOpen = presetMenu.hidden;
    presetMenu.hidden = !nextOpen;
    presetTrigger.setAttribute("aria-expanded", String(nextOpen));
  });
  presetMenu.querySelectorAll("li").forEach((item) => {
    const selectItem = (ev) => {
      ev.stopPropagation();
      applyPreset(item.getAttribute("data-preset"));
      presetMenu.hidden = true;
      presetTrigger.setAttribute("aria-expanded", "false");
    };
    item.addEventListener("click", selectItem);
    item.addEventListener("keydown", (ev) => {
      if (ev.key === "Enter" || ev.key === " ") {
        ev.preventDefault();
        selectItem(ev);
      }
    });
  });
  document.addEventListener("click", () => {
    if (!presetMenu.hidden) {
      presetMenu.hidden = true;
      presetTrigger.setAttribute("aria-expanded", "false");
    }
  });

  document.getElementById("btn-execute-wizard").addEventListener("click", async () => {
    const errBox = document.getElementById("execute-error-box");
    errBox.hidden = true;
    try {
      const cfg = collectConfig();
      const resp = await apiJSON("POST", "/api/wizard/execute", { ...cfg, async: true });
      batch(() => {
        wizardState.set(resp);
        activeStep.set(4);
      });
      startPolling();
    } catch (err) {
      errBox.hidden = false;
      errBox.textContent = err.message;
    }
  });

  document.getElementById("btn-to-step5").addEventListener("click", () => activeStep.set(5));

  const handleCancel = async () => {
    stopPolling();
    await apiJSON("POST", "/api/wizard/cancel", {});
    const outBox = document.getElementById("final-outcome-box");
    outBox.hidden = false;
    outBox.textContent = "Cancelled. Temporary staging directory deleted — zero files created in your target folder.";
    document.getElementById("btn-approve-wizard").disabled = true;
    document.getElementById("btn-cancel-wizard").disabled = true;
    activeStep.set(5);
  };

  document.getElementById("btn-step4-cancel").addEventListener("click", handleCancel);
  document.getElementById("btn-cancel-wizard").addEventListener("click", handleCancel);

  document.getElementById("btn-approve-wizard").addEventListener("click", async () => {
    const outBox = document.getElementById("final-outcome-box");
    try {
      const res = await apiJSON("POST", "/api/wizard/approve", {});
      outBox.hidden = false;
      const pdfNote = res.result && res.result.vibe_report_pdf ? ` | PDF: ${res.result.vibe_report_pdf}` : "";
      outBox.textContent = `Approved & Finished! Created ${res.result.files_created.length} files at ${res.result.workspace}${pdfNote}`;
      document.getElementById("btn-approve-wizard").disabled = true;
      document.getElementById("btn-cancel-wizard").disabled = true;
    } catch (err) {
      outBox.hidden = false;
      outBox.classList.add("error");
      outBox.textContent = err.message;
    }
  });
}

async function init() {
  replaceChildrenSafe(document.getElementById("brand-icon-slot"), [createSvgIcon("logo")]);

  effect(() => {
    const step = activeStep.get();
    for (let i = 1; i <= 5; i++) {
      document.getElementById(`step-${i}`).hidden = i !== step;
    }
    document.querySelectorAll(".step-pill").forEach((pill) => {
      pill.setAttribute("data-active", String(Number(pill.getAttribute("data-step")) === step));
    });
  });

  effect(() => {
    const st = wizardState.get();
    if (!st) {
      return;
    }
    renderBanner(st);
    renderAuditTools(st);
    renderProgressAndReady(st);
  });

  wireEvents();
  const initial = await refreshState();
  if (initial.config) {
    if (initial.config.project_name) {
      document.getElementById("input-project-name").value = initial.config.project_name;
    }
    if (initial.config.target_dir) {
      document.getElementById("input-target-dir").value = initial.config.target_dir;
      if (initial.config.target_dir !== `./${slugifyName(initial.config.project_name)}`) {
        dirTouched.set(true);
      }
    }
  }
}

init().catch((err) => {
  const bannerMsg = document.getElementById("banner-message");
  if (bannerMsg) {
    bannerMsg.textContent = `Wizard initialization error: ${err.message}`;
  }
});
