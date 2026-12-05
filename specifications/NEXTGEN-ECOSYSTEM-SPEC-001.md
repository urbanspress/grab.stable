# NEXTGEN-ECOSYSTEM-SPEC-001 — Urbanspress Next-Gen Unified Architecture Specification

- **Document ID:** `NEXTGEN-ECOSYSTEM-SPEC-001`
- **Status:** `Approved` *(Spec-First Gate cleared by project owner on `2026-12-05`; Milestone 1 authorized for implementation in `grab.progress` and `grex-builder.progress`)*
- **Draft Date:** `2026-12-05`
- **Owner / Organization:** Urbanspress (`@urbanspress`)
- **SemVer Tier:** Additive `MINOR` (`1.x.0`) under `ADR-027c` *(100% backwards-compatible with all frozen `v1.0.0+` contracts; preserves deferred `v2.0.0` Tier 3 lexical path cutover in `grex-ai.progress`)*
- **Proposed ADRs:** `ADR-029a` – `ADR-029d` *(extending approved `ADR-028a`–`ADR-028c`)*
- **Frozen Baselines:**
  - `grab.progress`: **GRAB `v1.1.0`** (language, Bytecode VM, Grisp server, `grab mcp`, `use crypto`, `use env`, `--allow-scripts`)
  - `grex-js.progress`: **Grex JS `v1.0.0`** (signals, 20-element semantic catalog, zero-`<div>` runtime, tokens)
  - `grex-builder.progress`: **Grex Theme Builder `v1.0.0`** (`mode: "visual"`, `createBuilderStore`, 17-command `createCommandStack`, `GrexPreviewBridge`, `template_revisions`)
  - `grablab-cms.progress`: **GrabLab CMS `v1.5.0`** (Zero-Plugin Core + Exclusive Active Theme, Commerce, Author Mode, Universal Profile Studio)
  - `grex-ai.progress`: **Grex AI `v1.8.0`** (`grab mcp` bridge, 22-rule 4-pillar auditor, `BRAND-DNA.md`, `SITE-CONTEXT.md`, `db-consultant`, `section-copilot`, `vision-clone`, offline knowledge vault)
- **Scoped `.progress` Repositories:** `grab.progress`, `grex-builder.progress`, `grex-ai.progress`, `grablab-cms.progress` *(all `*.stable` repositories remain strictly untouched)*

---

## 1. Strategic Vision & Competitive Superiority Matrix

Legacy WordPress visual builders (**Divi**, **Elementor**, **Bricks**, and **Oxygen**) suffer from four structural bottlenecks: nested `<div>` wrapper soup, inline `style=""` bloat, PHP/plugin hook overhead per request, and bolt-on AI assistants that lack awareness of the underlying database schema, routes, or rollback safety.

Urbanspress's 4-Milestone Next-Gen Architecture fuses a compiled **Go `CGO_ENABLED=0` + Grisp** server runtime, **PostgreSQL 18 (`pgx`)** exact-math data layer, **pure semantic HTML5 (`divCount === 0`)** visual studio, and **system-aware, rollback-protected Grex AI** into a single cohesive platform:

| Dimension | Divi / Elementor | Bricks / Oxygen | Urbanspress Next-Gen (Milestones 1–4) |
|---|---|---|---|
| **DOM & Markup Purity** | Deep nested `<div>` wrappers, inline `style=""`, shortcodes | Cleaner than Elementor, still relies on `<div>` containers & inline rules | **Strict `divCount === 0`**, `innerHTMLWriteCount === 0`, **zero inline `style=""`**, semantic landmarks (`<header>`, `<nav>`, `<main>`, `<section>`, `<article>`, `<form>`, `<footer>`), single-source `createElementNS` SVG icons |
| **Server Runtime** | PHP-FPM + WordPress hook tree + plugin conflicts | PHP-FPM + WordPress core | **Go `CGO_ENABLED=0` static binary** + **Grisp** persistent `PreparedApp` multi-worker bytecode VM (`/_ready` rolling reloads) |
| **Database & Money Math** | MySQL `wp_postmeta` EAV scans, float rounding risks | `wp_postmeta` / custom PHP tables | **PostgreSQL 18 (`pgx/v5` parameterized `$1..$N` SQL)**, constrained `TEXT` columns, **`int64` (`BIGINT`) exact minor-unit math** & `ADR-025c` base-10 wire strings |
| **Visual Styling & Accessibility** | Per-widget inline CSS overrides, manual color checks | Class system, manual state inspection | Live `tokens.css` & `.grex-c-*` Class Manager (`Default`, `:hover`, `:focus`, `:focus-visible`, `:active`) + **real-time Light/Dark WCAG AA (`>= 4.5:1`) & AAA (`>= 7.0:1`) meter** |
| **Dynamic Loops & Visibility** | Client/PHP loop widgets, often leaks hidden DOM via `display:none` | Query loops + conditions tied to WP `WP_Query` | **Parameterized PostgreSQL 18 `pgx` Query Loops**, exact `int64` formatters, **server-evaluated Conditional Visibility** (hidden DOM never sent), **Global Synced `.grab` Components** |
| **AI Builder & Safety** | Blind prompt-to-block generators, no schema/route awareness | Limited or third-party AI add-ons | **System-Aware Stack Diagnostician ("Ask Your Stack")**, mandatory **Blast-Radius & Feature-Loss Report**, **`os.MkdirTemp` Sandbox Dry-Run (`grab check` + `go test`)**, `0% -> 100%` SSE stream, **one-click `SHA-256` + `.down.sql` Snapshot Restore** |
| **Continuous Site Operations** | Manual third-party SEO/uptime plugins | Manual audits | **Go background audit scheduler**, **0–100 Health Meter** inside GrabLab Notifications/Messages, persistent **`grex_site_memory`**, and one-click **"Preview & Fix"** |

---

## 2. Core House Standards & Non-Negotiable Safety Invariants

Every feature across Milestones 1–4 MUST obey all four house standards below without exception.

### 2.1 Go Runtime & Static Build Standard (`CGO_ENABLED=0`)
- All Go code in `grab.progress` compiles cleanly under **Go `1.26+` with `CGO_ENABLED=0`** across `windows/amd64` and `linux/amd64`.
- Zero C compiler toolchains, zero CGO bindings, and zero external OS cron/process daemons are permitted.
- Local developer studios (`grab current app`) bind exclusively to loopback (`127.0.0.1` / `::1`) unless explicitly authorized behind a trusted proxy (`ADR-005`).
- File access enforces `GRAB-E401` workspace confinement (blocking `.git`, `.env`, `.ssh`, private keys, UNC paths, NUL bytes, and escaping symlinks); outbound network calls enforce `GRAB-E402` default-deny `--allow-net` and SSRF blocking of loopback, RFC 1918 private, link-local, and cloud-metadata IP ranges.

### 2.2 PostgreSQL 18 & Exact Math Contract (`github.com/jackc/pgx/v5`)
- **Database Target:** PostgreSQL 18 is the primary production database engine using `github.com/jackc/pgx/v5` (`v5.13.0+`) with strictly parameterized SQL (`$1, $2, ...`). SQLite remains confined to single-node local workspace development and automated test fixtures (`AGENTS.md` PostgreSQL-First Production Rule).
- **Column Discipline:**
  - Use **`TEXT`** columns with explicit SQL `CHECK` length/domain constraints instead of arbitrary `VARCHAR(N)` truncation or `ENUM` migration lock-in.
  - Use **`BIGINT` (`int64`)** for all counts, monetary minor units (cents/millicents), basis-point rates (`0..10000` bps), scores (`0..100`), versions, and UTC Unix-millisecond timestamps (`*_ms`).
  - Pair storage with `ADR-025c` base-10 wire strings (`GrabDecimal`, `GrabInteger`) at JSON/HTTP boundaries.
  - **Hard Bans:** `FLOAT`, `REAL`, `DOUBLE PRECISION`, `MONEY` locale types, string-interpolated SQL, client-supplied raw SQL, and JS `Number` / `parseFloat` coercion for currency or exact numeric quantities are strictly forbidden (rejected with HTTP `422`).
- **Migrations (`ADR-024f`):** Every schema migration ships as a paired PostgreSQL 18 forward script and explicit rollback script (`.up.sql` / `.down.sql` or GRAB `data.migrate` manifest + paired `.down.sql` rollback artifact). HTTP handlers never execute raw DDL or `data.migrate` directly.

### 2.3 Pure Semantic HTML5, CSS & SVG Contract
- **Zero Wrapper-`<div>` Soup:** `divCount === 0` across every generated `.grab.html` template, Studio view, Admin view, and component fragment. Use structural semantic HTML5 landmarks (`<header>`, `<nav>`, `<main>`, `<section>`, `<article>`, `<aside>`, `<form>`, `<footer>`, `<figure>`, `<details>`, `<dialog>`).
- **Zero `innerHTML` Writes:** `innerHTMLWriteCount === 0` (`innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write`, and `srcdoc` are strictly prohibited). All DOM updates use `document.createElement`, `document.createTextNode`, `textContent`, or `Grex JS v1.0.0` signals/reconcilers.
- **Zero Inline `style=""` Attributes:** Zero `style="..."` attributes in rendered HTML and zero `element.style.*` runtime mutations for layout/theming. All responsive viewports, pseudo-states, component variants, and progress rings operate via CSS classes and `--grex-*` custom properties in external stylesheets under strict CSP:
  `Content-Security-Policy: default-src 'self'; style-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'` *(existing frozen `v1.x` routes requiring legacy CSP compatibility remain unaffected; all Next-Gen Milestone 1–4 UIs target strict `style-src 'self'` without `'unsafe-inline'`)*.
- **Single-Source `createElementNS` SVG Icons:** All icons and radial progress rings are constructed deterministically via a single shared `createElementNS("http://www.w3.org/2000/svg", ...)` factory module (`icons.js`), using `currentColor` and explicit `aria-hidden="true"` or accessible labels. Zero raw SVG markup strings or duplicated inline `<svg>` paths.
- **WCAG AA & AAA Accessibility:** All Light and Dark theme surfaces enforce `>= 4.5:1` normal text / `>= 3.0:1` large text (**WCAG AA** hard publish gate `GREX-A11Y-001`) and expose live **WCAG AAA** (`>= 7.0:1` normal / `>= 4.5:1` large) compliance badges.

### 2.4 Mandatory `SHA-256` + `.down.sql` Rollback & Human-in-the-Loop Gate (`GROXY-SAFE-001`)
Every AI-assisted or automated mutation across code, `.grab.html`, `tokens.css`, `builder.css`, CMS entries, or database schemas MUST pass five deterministic gates before touching live state:
1. **Plain-English Blast-Radius & Feature-Loss Report** identifying every impacted file, route, table, Query Loop, Global Component, and `slug_history` redirect.
2. **Sandboxed Dry-Run Verification** (`grab check` + canonical `grab format` + `go test -count=1 ./...` + DOM/WCAG checks + isolated DB dry-run).
3. **Human-in-the-Loop Confirmation:** Valid session + `X-CSRF-Token` + single-use target-bound approval token bound to recursive canonical `payload_sha256` (`403` on auth/CSRF/digest/binding mismatch; `409` on replay or concurrent loser).
4. **Verified Pre-Mutation Snapshot + `.down.sql`:** Immutable `SHA-256` snapshot bundle (all touched files + `pre_mutation_db_state.json` + verified `rollback.down.sql`) written and digest-verified on disk *prior* to mutation.
5. **One-Click Snapshot Restore:** Atomic file rollback + maintenance-bounded `.down.sql` execution (`ADR-024f`) + post-restore `grab check` + `use cache` epoch invalidation.

---

## 3. Cross-Repository Ownership & Compatibility Matrix

| Milestone | Planned Version Slots (Additive `MINOR`) | Primary Repositories | Core Owned Deliverables | Frozen Baseline Compatibility |
|---|---|---|---|---|
| **Milestone 1** | `grab` (`v1.2.0`) + `grex-builder` (`v1.3.0`) | `grab.progress`, `grex-builder.progress` | `grab current app` local visual `.grab.html` canvas, read-only sibling File Map, live `tokens.css` & `:hover`/`:focus` CSS Class Manager, WCAG AA/AAA meter, `createElementNS` `icons.js` | `GRAB >= v1.1.0 (< v2.0.0)`, `Grex Builder >= v1.0.0 (< v2.0.0)`, `Grex JS >= v1.0.0 (< v2.0.0)` |
| **Milestone 2** | `grablab-cms` (`v1.6.0`) + `grex-builder` (`v1.4.0`) | `grablab-cms.progress`, `grex-builder.progress` | PostgreSQL 18 `pgx` Query Loop compiler, typed Dynamic Data Tags & `int64` formatters, server-side Conditional Visibility, Global Synced `.grab` Components (`006_*.grab` + `.down.sql`) | `GrabLab CMS >= v1.5.0 (< v2.0.0)`, `Grex Builder >= v1.3.0 (< v2.0.0)` |
| **Milestone 3** | `grex-ai` (`v1.10.0`) + `grab` (`v1.3.0`) | `grex-ai.progress`, `grab.progress` | `grab mcp` Stack Analyzer (`grab_inspect_stack`, `grab_dry_run_verify`), `internal/sandbox`, Blast-Radius engine, `0% -> 100%` SSE build stream, Prompt-to-Full-Stack, `golang.org/x/image` Palette Extractor, `SHA-256` + `.down.sql` Restore | `Grex AI >= v1.8.0 (< v2.0.0)`, `GRAB >= v1.2.0 (< v2.0.0)` |
| **Milestone 4** | `grex-ai` (`v1.11.0`) + `grablab-cms` (`v1.7.0`) | `grex-ai.progress`, `grablab-cms.progress` | Pure-Go leased background audit scheduler (`internal/scheduler`), 6-pillar `int64` 0–100 Health Scorecard, GrabLab Messages/Notifications + Health Meter UI (`007_*.grab` + `.down.sql`), `grex_site_memory`, one-click "Preview & Fix" | `Grex AI >= v1.10.0 (< v2.0.0)`, `GrabLab CMS >= v1.6.0 (< v2.0.0)` |

> **Compatibility Note for `grex-ai.progress` (`ADR-027c`):** All Milestone 3 and Milestone 4 additions in `grex-ai.progress` ship under the `v1.x` compatibility contract, preserving existing `src/groxy.grab`, `public/groxy/`, and `/api/groxy/*` endpoints intact while exposing additive `/api/grex/*` routes. The breaking `Tier 3` path rename (`src/groxy.grab` -> `src/grex.grab`, `public/groxy/` -> `public/grex/`) remains scheduled separately for `v2.0.0`.

---

## 4. Milestone 1 (`grab current app` + `grex-builder.progress`) — Visual `.grab.html` Canvas & CSS Class Manager (`ADR-029a`)

### 4.1 Goals
Deliver a zero-build, pure semantic visual editing studio launched directly from `grab current app` (sharing its reactive component contracts and CSS engine with `grex-builder.progress`) that turns `.grab.html` templates and `tokens.css` / `builder.css` into a live, inspectable visual workspace outperforming Bricks and Oxygen without a single wrapper `<div>` or inline `style=""`.

### 4.2 CLI Entrypoint & Local Server (`grab.progress`)
- **CLI Command:**
  `grab current app [--dir <path>] [--addr 127.0.0.1:0] [--no-open] [--siblings <path1,path2>]`
- **Go Package (`CGO_ENABLED=0`):** `internal/currentapp/` reusing `internal/wizard`'s embedded `Grex JS v1.0.0` asset server pattern, strict loopback binding validation (`127.0.0.1` / `::1`), and strict CSP headers (`style-src 'self'; script-src 'self'; object-src 'none'`).
- **Server Endpoints (all mutating `POST` routes require `X-CSRF-Token`):**
  - `GET /` — Studio shell (`divCount === 0`, `innerHTMLWriteCount === 0`, zero inline `style=""`).
  - `GET /api/app/file-map` — Active workspace tree + read-only sibling `.progress` project links.
  - `GET /api/app/file?scope=active|sibling&repo=<name>&path=<rel>` — Reads file content, AST landmark outline, and `SHA-256` digest; enforces `GRAB-E401` confinement.
  - `POST /api/app/template/save` — Validates `.grab.html` semantic purity (`divCount === 0`), inline-`style=""` absence, and `{identifier}` binding preservation (`internal/template`), writes pre-mutation `SHA-256` snapshot, atomically saves file, and runs `grab check`.
  - `POST /api/app/tokens/save` — Validates `--grex-*` tokens, Light/Dark contrast compliance, snapshots `tokens.css`, and writes atomically.
  - `POST /api/app/classes/save` — Validates `.grex-c-*` rules (`Default`, `:hover`, `:focus`, `:focus-visible`, `:active`) against CSS expression bans (`GREX-SEC-003`), snapshots `builder.css`, and writes atomically.
  - `GET /api/app/snapshots` & `POST /api/app/snapshots/{id}/restore` — Lists and restores pre-save `SHA-256` file snapshots.

### 4.3 File Map & Read-Only Sibling Project Links
- **Active Workspace Pane:** Indexes `.grab`, `.grab.html`, `tokens.css`, `builder.css`, `migrations/`, `grab.data.json`, and `grab.platform.json` in `--dir` while hiding/blocking sensitive paths (`.git`, `.env`, `.ssh`, private keys).
- **Read-Only Sibling Links:** Discovers sibling `*.progress` workspaces in the parent directory (or explicit `--siblings`) and renders them in a dedicated **Sibling References (`Read-Only`)** group with explicit lock badges.
  - Clicking a sibling file opens it in a read-only viewer tab for side-by-side reference (e.g., copying token names or checking CMS routes).
  - Any write, save, rename, or delete request targeting a sibling path fails closed at the Go handler with HTTP `403` (`GRAB-E401`).
  - `*.stable` directories are never discovered, listed, or readable through `grab current app`.

### 4.4 Visual `.grab.html` Canvas & Bidirectional AST Mapping
- **Click-to-Select Semantic Parts:** Parses `.grab.html` into a deterministic semantic node tree annotated with `data-grex-node="<stable_id>"` for all HTML5 landmarks and elements (`<header>`, `<nav>`, `<main>`, `<section>`, `<article>`, `<aside>`, `<form>`, `<footer>`, `<figure>`, `<details>`, `<dialog>`, headings, paragraphs, buttons, links, inputs). Clicking any element on the canvas highlights its outline (via CSS class `.grex-selected`, zero inline styles) and syncs the Structure Tree and Inspector.
- **Inline Text Editing:** Double-clicking text-bearing elements activates `contentEditable="plaintext-only"` (or explicit text-node editing overlay) committing purely via `textContent` (`innerHTMLWriteCount === 0`). Template interpolations (`{title}`, `{product.price_formatted}`) render as non-editable atomic pill tokens inside the text flow so designers cannot accidentally corrupt GRAB template bindings.
- **Drag-to-Reorder Blocks:** Supports pointer drag-and-drop and accessible keyboard reordering (`Alt+ArrowUp` / `Alt+ArrowDown`) within valid semantic parent containers. Every move validates `grex.elements.json` nesting rules (`divCount === 0`, depth `<= 24`), emits a reversible `moveNode` command to `createCommandStack`, and serializes cleanly back to canonical `.grab.html`.
- **Responsive Viewport Switcher (`1440px` / `768px` / `375px`):** Three toolbar buttons toggle the preview frame CSS class (`.grex-vp-desktop` = `1440px`, `.grex-vp-tablet` = `768px`, `.grex-vp-mobile` = `375px` — **zero inline `style=""` width mutations**) and synchronize `activeBreakpoint` (`base` / `tablet` / `mobile`) across `GrexPreviewBridge` (`grex-preview-v1`).

### 4.5 Live `tokens.css` & CSS Class Manager (`grex-builder.progress` + `grab.progress`)
- **Design Token Studio (`tokens.css`):** Live Light and Dark mode editor for `--grex-bg`, `--grex-surface-1`, `--grex-surface-2`, `--grex-text`, `--grex-muted`, `--grex-accent`, `--grex-accent-text`, typography scale, spacing (`8pt` rhythm), radii, and focus-ring tokens.
- **Reusable CSS Class Manager (`builder.css`):** Bricks-style `.grex-c-*` class registry backed by `createClassManager()` with per-class **State Selector Tabs**:
  - `Default`
  - `:hover`
  - `:focus`
  - `:focus-visible`
  - `:active`
  Compiled deterministically into external `/static/grex/builder.css` using `@media (min-width: ...)` / `@media (max-width: ...)` responsive blocks and pseudo-class selectors — **zero inline `style=""` attributes**.
- **Real-Time WCAG AA & AAA Contrast Meter:** Evaluates relative luminance `(L1 + 0.05) / (L2 + 0.05)` in real time for every foreground/background token pair and active class state across both Light and Dark themes:
  - Displays exact numeric ratio (`e.g., 7.42:1`)
  - Displays live pass/fail pills for **WCAG AA** (`>= 4.5:1` normal, `>= 3.0:1` large) and **WCAG AAA** (`>= 7.0:1` normal, `>= 4.5:1` large)
  - Preserves `GREX-A11Y-001` HTTP `422` publish blocking when any interactive/body text pair drops below WCAG AA.
- **Single-Source `createElementNS` SVG Icons:** Both `grab current app` and `grex-builder` share one pure-JS `icons.js` icon registry using `document.createElementNS("http://www.w3.org/2000/svg", ...)`.

---

## 5. Milestone 2 (`grablab-cms.progress` + `grex-builder.progress`) — Dynamic Query Loops, Conditional Visibility & Global Synced Components (`ADR-029b`)

### 5.1 Goals
Surpass Bricks and Oxygen's dynamic data and component workflows by pairing a **PostgreSQL 18 `pgx`-parameterized Visual Query Loop Builder**, **exact `int64` Dynamic Data Tags**, **server-evaluated Conditional Visibility**, and **Global Synced `.grab` Components** with atomic cache invalidation and `.down.sql` migration safety.

### 5.2 Visual Query Loop Builder (PostgreSQL 18 `pgx` Parameterized SQL)
- **Declarative Query Descriptor:** `ForEach` containers bind to a structured `query_descriptor` JSON object (never raw SQL):
  - `source_table`: allowlisted domain tables (`entries`, `products`, `orders`, `authors`, `series`, `books`, `chapters`, or registered `content_types`)
  - `content_type_slug`: optional content-type filter
  - `taxonomy_terms[]`: optional term filters compiled with GrabLab `v1.4.1`'s **`WHERE EXISTS (...)`** pattern for strict PostgreSQL 18 execution parity without `SELECT DISTINCT ... ORDER BY COALESCE(...)` issues
  - `filters[]` (`max: 16`): `{ field, op: "eq"|"neq"|"gt"|"gte"|"lt"|"lte"|"in"|"contains"|"is_null"|"not_null", value }`
  - `sort[]` (`max: 4`): `{ field, dir: "asc"|"desc" }` validated against an allowlisted column/field map
  - `limit`: bounded integer (`1..100`), `offset` or keyset `cursor`
  - `statement_timeout_ms`: bounded server timeout (`<= 5000` ms) and max nested loop depth (`<= 3`).
- **Server-Side Compiler:** Translates `query_descriptor` into strictly parameterized `pgx` SQL (`$1, $2, ...`) using an allowlisted identifier registry (`^[a-z_][a-z0-9_]{0,62}$`). Unrecognized tables, columns, or operators fail closed with HTTP `422`.
- **Live Preview API:** `POST /api/query/preview` (authenticated + `X-CSRF-Token`) executes a read-only bounded preview returning exact `ADR-025c` base-10 wire strings and row counts for Grex Builder's canvas.

### 5.3 Dynamic Data Tags & Exact Formatters
- **Point-and-Click Dynamic Data Picker:** Binds text nodes or allowlisted attributes (`href`, `src`, `alt`, `aria-label`, `datetime`) to typed paths such as `{entry.title}`, `{entry.slug}`, `{entry.published_at}`, `{product.price_cents}`, `{product.price_formatted}`, `{book.isbn_13}`, `{author.display_name}`, `{user.role}`, `{site.title}`, and `{query.total_count}`.
- **Context-Aware Escaping & Exact Formatters:**
  - All interpolations pass through `internal/template` context-aware HTML/attribute/URL escaping (`javascript:` / `data:` URLs blocked).
  - Numeric/currency formatting (`currency_usd`, `decimal_places`, `date_iso`, `truncate`, `fallback`) operates exclusively on **`int64` minor units** (integer division/modulo) or exact base-10 `GrabDecimal` strings — **zero `FLOAT`/`parseFloat` conversion**.

### 5.4 Conditional Visibility Rules (Server-Evaluated)
- Any semantic element, section, or `ForEach` item supports a declarative `visibility_rules` contract:
  - `mode`: `"all"` (AND) | `"any"` (OR)
  - `rules[]` (`max: 12`): `{ subject: "auth.signed_in"|"auth.role"|"route.slug"|"route.type"|"entry.field"|"query.count"|"time.utc_ms", op, value }`
- **Zero Client DOM Leakage:** Visibility predicates are evaluated **strictly on the server** prior to HTML serialization. Hidden nodes are omitted from the rendered HTTP response completely rather than hidden with CSS `display: none` or inline styles.
- **Builder Simulator:** Grex Theme Builder provides a **"Simulate Visibility Context"** toolbar (switch simulated role `guest|viewer|author|editor|admin`, route, or sample count) so designers verify conditional states live in the canvas.

### 5.5 Global Synced `.grab` Components
- **PostgreSQL 18 Schema (`migrations/006_nextgen_components_postgres.grab` + paired `.down.sql`):**
  - `global_components`:
    - `id TEXT PRIMARY KEY` (`cmp_<ulid/hex>`)
    - `slug TEXT UNIQUE NOT NULL CHECK (slug ~ '^[a-z0-9-]{2,80}$')`
    - `name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120)`
    - `category TEXT NOT NULL CHECK (category IN ('header','footer','hero','card','cta','pricing','navigation','custom'))`
    - `tree_json TEXT NOT NULL` *(validated `divCount === 0`, no inline `style=""`, depth `<= 24`)*
    - `prop_schema_json TEXT NOT NULL` *(typed overridable slots: `text`, `url`, `media_id`, `decimal_str`, `int64_str`)*
    - `content_hash TEXT NOT NULL` *(64-char lowercase `SHA-256`)*
    - `version BIGINT NOT NULL DEFAULT 1` (`int64`)
    - `created_at_ms BIGINT NOT NULL`, `updated_at_ms BIGINT NOT NULL` (`int64`)
  - `global_component_usages`:
    - `id TEXT PRIMARY KEY`
    - `component_id TEXT NOT NULL REFERENCES global_components(id) ON DELETE RESTRICT`
    - `scope_type TEXT NOT NULL CHECK (scope_type IN ('template','part','entry'))`
    - `scope_key TEXT NOT NULL`
    - `node_id TEXT NOT NULL`
    - `overrides_json TEXT NOT NULL DEFAULT '{}'`
    - `updated_at_ms BIGINT NOT NULL` (`int64`)
- **Capabilities & Safety:**
  - **1-Source Sync:** Editing a Global Component propagates atomically across all bound templates/parts/entries on Publish, updating `template_revisions` and bumping `use cache` `live_epoch`.
  - **Prop Overrides:** Instances may override declared prop slots (copy, image, CTA link) while keeping structure and `.grex-c-*` styling locked to the master component.
  - **Usage Dependency Guard:** `ON DELETE RESTRICT` prevents deleting a Global Component that still has active usages (`409` with exact usage list).
  - **Detach to Local Copy:** `POST /api/components/{id}/detach` converts a single instance into an independent local subtree with full `createCommandStack` Undo/Redo parity.
  - **APIs (`X-CSRF-Token` + RBAC):** `GET/POST /api/components`, `GET/PATCH/DELETE /api/components/{id}`, `GET /api/components/{id}/usages`, `POST /api/components/{id}/detach`.

---

## 6. Milestone 3 (`grex-ai.progress` + `grab.progress`) — System-Aware Grex AI Diagnostician, Blast-Radius Warnings & Safe Live Builder (`ADR-029c`)

### 6.1 Goals
Eliminate "blind AI codegen" by making Grex AI deeply aware of the entire live stack (`.grab` routes, PostgreSQL 18 schema, GrabLab content types/redirects, and Grex Builder tokens/components), proving every proposed edit in an isolated sandbox (`grab check` + `go test`), warning the owner in plain English of any blast radius or feature loss before approval, and protecting every mutation with one-click **`SHA-256` + `.down.sql` Snapshot Restore**.

### 6.2 Read-Only Multi-Layer Stack Analyzer ("Ask Your Stack")
- **New `grab mcp` Read-Only Tools (`grab.progress/internal/mcp`):**
  - `grab_inspect_stack`: Walks the workspace non-destructively (without executing untrusted code) to return routes, template bindings, CSS tokens/classes, `grab.data.json` / `grab.platform.json` capabilities, and migration state.
  - `grab_dry_run_verify`: Runs isolated `os.MkdirTemp` validation (`grab check`, canonical `grab format`, `go test`, HTML5/WCAG audit) and returns a structured pass/fail report.
- **Grex AI Endpoint:** `POST /api/grex/stack/ask` (session + `X-CSRF-Token`, strictly read-only — zero DB writes, zero file writes).
- **4-Layer Stack Graph:** Combines (1) `.grab` routes, capability flags, and templates; (2) PostgreSQL 18 live tables, constraints, `TEXT`/`BIGINT` columns, and migration ledger (via read-only `commerce_inspect` / `pgx` read-only transaction); (3) GrabLab CMS content types, webhooks, `slug_history` 301 redirects, and active Query Loops; and (4) Grex Builder `tokens.css`, `.grex-c-*` classes, and `global_components`.
- **Example Diagnostic Flow (*"Is my system built for subscription handling?"*):**
  - Returns a structured, evidence-cited plain-English assessment:
    1. **Verdict:** `Partial` / `Ready` / `Not Built`
    2. **Present Capabilities** *(with exact file/table citations, e.g., webhook ingestion or order ledger)*
    3. **Missing Layers** *(e.g., recurring billing cadence table, renewal state machine, grace-period & webhook handler routes)*
    4. **Minimal Recommended Plan** *(optional button to stage a Milestone 3 proposal — never auto-executed).*

### 6.3 Mandatory Plain-English Blast-Radius & Feature-Loss Warning Report
Every AI-generated change proposal (`POST /api/grex/build/propose`) MUST compute and return a deterministic `blast_radius_report` before any approval token is issued:
- **`severity`:** `Safe` | `Caution` | `High-Risk` | `Blocked`
- **Impact Inventory:** `affected_files[]`, `affected_routes[]`, `affected_tables[]` (with exact/estimated row counts), `affected_query_loops[]`, `affected_components[]`, and `affected_redirects[]`.
- **`feature_loss_warnings[]`:** Explicit plain-English bullets flagging any removed or altered route, dropped/renamed database column, broken `ForEach` dynamic tag, removed CSS token/class, overwritten human copy, or broken `slug_history` 301 target.
- **`rollback_plan`:** Exact `SHA-256` snapshot file scope, paired `rollback.down.sql` statement summary, and honest recovery caveats (e.g., irreversible external webhook events).
- **Enforcement:**
  - `Blocked` proposals withhold `approval_token` (`apply_eligible: false`).
  - `High-Risk` proposals require explicit `risk_acknowledged: true` alongside `X-CSRF-Token` and single-use `btok_m3_<hex>` bound to recursive canonical `payload_sha256` (`403` mismatch, `409` replay/concurrent loser).

### 6.4 Sandboxed Dry-Run Verification (`grab check` + `go test`)
- **Go Package (`grab.progress/internal/sandbox`):** Copies only the scoped workspace files into an ephemeral `os.MkdirTemp` directory (outside live paths) and executes:
  1. **`grab check` + Byte-for-Byte `grab format` Parity:** Verifies all modified `.grab` and `.grab.html` files.
  2. **`go test -count=1 ./...` (`CGO_ENABLED=0`):** Executes targeted/workspace Go tests when Go files or specs/assets tied to Go tests change.
  3. **HTML5 & WCAG AA Audit:** Verifies `divCount === 0`, `innerHTMLWriteCount === 0`, zero inline `style=""` attributes, single-source `createElementNS` SVG compliance, and Light/Dark contrast `>= 4.5:1`.
  4. **PostgreSQL 18 `.up.sql` + `.down.sql` Reversibility Check:** Tests forward `.up.sql` followed by `.down.sql` inside an isolated disposable schema / rolled-back transaction (never touching live production tables).
- Any failed check hard-blocks apply (`apply_eligible: false`) and returns exact diagnostic line references.

### 6.5 Real-Time `0% -> 100%` Build Stream
- **Endpoint:** `GET /api/grex/builds/{build_id}/stream` (`text/event-stream` SSE, authenticated session + same-origin check, bounded heartbeat & timeout).
- **Deterministic Progress Stages:**
  - `0%` — Inspecting 4-Layer Stack Graph
  - `15%` — Synthesizing Candidate Diff (`.grab`, `.grab.html`, `tokens.css`, `.up.sql`/`.down.sql`)
  - `35%` — Computing Blast-Radius & Feature-Loss Report
  - `55%` — Running Sandboxed Dry-Run (`grab check` + `go test` + DOM/WCAG + `.down.sql` check)
  - `75%` — Writing & Verifying Pre-Mutation `SHA-256` Snapshot Bundle *(post-human-approval)*
  - `90%` — Atomic File Apply & Maintenance Migration Handoff (`ADR-024f`)
  - `100%` — Post-Apply Verification & `use cache` Invalidation Complete
- Rendered in UI with `createElementNS` radial SVG progress rings (`divCount === 0`, `innerHTMLWriteCount === 0`, zero inline `style=""`).

### 6.6 Prompt-to-Full-Stack Generation
- `POST /api/grex/build/propose` converts a plain-English feature prompt (e.g., *"Add a recurring membership tier page with checkout and subscriber portal"*) into a cohesive, inspectable proposal spanning:
  - PostgreSQL 18 `.up.sql` + `.down.sql` migration (`TEXT` + `BIGINT`/`int64` + `pgx` queries)
  - `.grab` routes (`use data`, `use server`, `use crypto`)
  - Pure semantic `.grab.html` views (`divCount === 0`, zero inline `style=""`)
  - `.grex-c-*` styles and `--grex-*` tokens
- Operates deterministically offline by default, with optional local Ollama (`127.0.0.1:11434`) or `GRAB-E402`-allowlisted BYOK enrichment. No output is ever written live without passing Blast-Radius -> Sandbox Dry-Run -> Human Approval -> Pre-Mutation Snapshot.

### 6.7 Screenshot-to-`tokens.css` Brand Palette Extractor
- `POST /api/grex/brand/extract-palette` accepts PNG, JPEG, or WebP uploads validated strictly via magic bytes and bounded size caps under `GRAB-E401`.
- Uses pure-Go **`golang.org/x/image`** color quantization (`CGO_ENABLED=0`, 100% offline with zero mandatory cloud API calls) plus optional local Ollama semantic role tagging to extract primary, secondary, surface, muted, and accent colors.
- Auto-repairs Light and Dark `--grex-*` `tokens.css` pairs to pass **WCAG AA** (`>= 4.5:1`, with optional strict **WCAG AAA** `>= 7.0:1` target toggle), previews live contrast ratios, and stages the `tokens.css` diff behind `SHA-256` snapshot protection.

### 6.8 One-Click `SHA-256` + `.down.sql` Snapshot Restore
- **Immutable Snapshot Bundle (`storage/snapshots/snap_<utc_ms>_<id>/`):**
  - `manifest.json`: `snapshot_id`, `build_id`, `target_id`, `bundle_sha256`, `created_at_ms` (`int64`), `files[]` (`rel_path`, `pre_sha256`, `post_sha256`), `down_sql_sha256`, `db_state_sha256`
  - `files/`: exact byte-for-byte pre-mutation copies of all modified/deleted files (plus manifest record of newly created files to remove on restore)
  - `rollback.down.sql`: verified PostgreSQL 18 inverse DDL/data script (plus `ADR-024f` maintenance `.grab` wrapper when DB changes occurred)
  - `pre_mutation_db_state.json`: bounded pre-mutation schema/table digest and row metadata (`ADR-025c` wire strings).
- **Restore Endpoint (`POST /api/grex/snapshots/{snapshot_id}/restore`):**
  - Requires authenticated admin session, `X-CSRF-Token`, and explicit confirmation.
  - Verifies `bundle_sha256` and every stored file/SQL digest before restoring (`422`/`500` fail-closed on corruption).
  - Checks whether files were manually edited after the AI build (`409` drift conflict unless operator explicitly selects `force_overwrite_human_edits: true` after reviewing diff).
  - Atomically restores files, dispatches `rollback.down.sql` through the authorized `ADR-024f` maintenance executor (never raw DDL from HTTP handlers), runs post-restore `grab check`, and bumps `use cache` `live_epoch`.

---

## 7. Milestone 4 (`grex-ai.progress` + `grablab-cms.progress`) — Scheduled Grex AI Site Audits, 0–100 Health Meter & Continuous Brand Memory (`ADR-029d`)

### 7.1 Goals
Keep every Urbanspress site healthy, fast, accessible, and on-brand after launch by running deterministic **Go background audits**, publishing a **0–100 Health & Readiness Scorecard** into **GrabLab's Messages/Notifications panel**, maintaining a transparent **persistent `grex_site_memory`** across sessions, and offering **one-click "Preview & Fix"** actions routed through Milestone 3's full safety pipeline.

### 7.2 Pure-Go Background Audit Scheduler (`CGO_ENABLED=0`)
- **Go Package (`internal/scheduler`):** Embedded directly inside the `CGO_ENABLED=0` Go runtime (no external `cron`, systemd timer, or Node worker required).
- **Cadences:** `daily` (off-peak UTC window), `weekly`, `on_publish_debounced` (coalesced after CMS/Builder publish), and manual on-demand (`POST /api/grex/audits/run`, `X-CSRF-Token` + RBAC).
- **Multi-Worker Lease Safety (`pgx`):** Uses PostgreSQL 18 leased job rows with **`int64` fencing tokens** (`FOR UPDATE SKIP LOCKED` / atomic `UPDATE ... WHERE lease_expires_at_ms < $1`) so multi-worker Grisp deployments (`--workers 2..32`) never execute duplicate audits simultaneously.
- **Offline Determinism:** Full 6-pillar scoring runs 100% offline with zero mandatory external API calls.

### 7.3 Deterministic 0–100 Health & Readiness Scorecard (`int64` Exact Math)
All pillar scores use exact **`int64`** integer arithmetic (`0..100` total, zero floating-point weights):

| Pillar | Max Points (`int64`) | Deterministic Checks |
|---|---|---|
| **1. HTML5 Semantic Purity** | `20` | `divCount === 0`, `innerHTMLWriteCount === 0`, zero inline `style=""`, valid landmark structure, single-source `createElementNS` SVG icons |
| **2. WCAG AA/AAA Accessibility** | `20` | Light/Dark text contrast `>= 4.5:1` (`>= 7.0:1` AAA bonus/report), image `alt`/`is_decorative`, form `<label>` associations, heading order, focus indicators |
| **3. DB & Exact Money Integrity** | `15` | Parameterized `pgx` SQL compliance, `TEXT`/`BIGINT` schema hygiene, zero `FLOAT`/`REAL`/`DOUBLE` money columns, migration ledger parity, `.down.sql` coverage |
| **4. Security Posture** | `15` | Strict CSP headers, `X-CSRF-Token` coverage, default-deny CLI flags, `GRAB-E401`/`GRAB-E402` guardrails, zero exposed secret paths |
| **5. Core Web Vitals & Asset Hygiene** | `15` | `server.asset` SHA-256 cache-busting, CSS-first zero-FOUC ordering, bounded asset sizes, explicit image dimensions, `/_ready` & route latency budgets |
| **6. SEO & Brand Completeness** | `15` | Title/meta completeness, `</script>`-escaped `schema.org` JSON-LD, `slug_history` 301 chain health, orphan page check, `BRAND-DNA.md` & `grex_site_memory` tone compliance |

Each audit stores `total_score` (`0..100`), `grade` (`A+`..`F`), `delta_score` vs. previous run, and structured findings (`finding_id`, `pillar`, `severity: critical|warning|info`, `target_ref`, `plain_english_summary`, `fixable: true|false`, `estimated_score_gain`).

### 7.4 GrabLab Messages / Notifications Panel Integration (`grablab-cms.progress`)
- **Additive PostgreSQL 18 Migration (`migrations/007_nextgen_health_memory_postgres.grab` + paired `.down.sql`):**
  - `site_health_audits`: `id TEXT PK`, `trigger_kind TEXT`, `total_score BIGINT CHECK(0..100)`, `grade TEXT`, `pillar_scores_json TEXT`, `delta_score BIGINT`, `audit_sha256 TEXT`, `created_at_ms BIGINT`.
  - `site_health_findings`: `id TEXT PK`, `audit_id TEXT REFERENCES site_health_audits(id) ON DELETE CASCADE`, `pillar TEXT`, `severity TEXT`, `target_ref TEXT`, `summary_text TEXT`, `fixable BIGINT`, `estimated_gain BIGINT`, `status TEXT CHECK(status IN ('open','staged','resolved','dismissed'))`, `created_at_ms BIGINT`.
  - `admin_notifications`: `id TEXT PK`, `recipient_role TEXT`, `kind TEXT CHECK(kind IN ('health_audit','build_complete','blast_radius','system'))`, `title TEXT`, `body_text TEXT`, `action_url TEXT`, `audit_id TEXT NULL`, `is_read BIGINT DEFAULT 0`, `created_at_ms BIGINT`.
  - `grex_site_memory`: defined in Section 7.5 below.
- **GrabLab Admin UI (`src/views/admin/dashboard.grab.html` + `public/admin/`):**
  - Connects live unread count and latest Health Audit summary into the existing header bell (`#cms-notif-btn` / `#cms-notif-dropdown`).
  - Adds **`/admin/messages` (Messages & Site Health Inbox)** featuring:
    - A **`0–100` Radial Health Meter** rendered via `createElementNS` SVG (`divCount === 0`, `innerHTMLWriteCount === 0`, zero inline `style=""`, Light & Dark WCAG AA)
    - 6-pillar breakdown bars (CSS-class-driven widths/tokens, zero inline `style=""`)
    - Actionable findings inbox with severity filters and **"Preview & Fix"** buttons.
- **CMS APIs:** `GET /api/admin/notifications`, `POST /api/admin/notifications/{id}/read`, `GET /api/admin/health/latest`, `GET /api/admin/health/history`.

### 7.5 Continuous Persistent Brand Memory (`grex_site_memory`)
- **PostgreSQL 18 Table (`grex_site_memory`):**
  - `memory_id TEXT PRIMARY KEY`
  - `category TEXT NOT NULL CHECK (category IN ('brand_voice','forbidden_terms','visual_rules','content_pillars','architecture_decisions','operator_preferences'))`
  - `memory_key TEXT NOT NULL CHECK (char_length(memory_key) BETWEEN 1 AND 128)`
  - `summary_text TEXT NOT NULL CHECK (char_length(summary_text) BETWEEN 1 AND 2000)`
  - `evidence_json TEXT NOT NULL DEFAULT '{}'`
  - `confidence_bps BIGINT NOT NULL CHECK (confidence_bps BETWEEN 0 AND 10000)` *(exact basis points, `0.00%..100.00%`)*
  - `source_sha256 TEXT NOT NULL`
  - `is_pinned BIGINT NOT NULL DEFAULT 0`
  - `created_at_ms BIGINT NOT NULL`, `updated_at_ms BIGINT NOT NULL`
- **How Memory Evolves:** Indexes `storage/BRAND-DNA.md`, `storage/SITE-CONTEXT.md`, `storage/GRAB-DESIGN-SYSTEM.md`, and structured outcomes from Milestone 3 approvals/rejections (e.g., remembering that the operator always rejects generic buzzwords or enforces `AAA` contrast on hero CTAs).
- **Privacy & Operator Control:**
  - Hard redaction filter rejects any memory entry containing secrets, tokens, passwords, private keys, or customer PII.
  - Operator UI & APIs (`GET/POST/PATCH/DELETE /api/grex/memory`, `X-CSRF-Token` + RBAC) allow admins to inspect, pin, edit, or delete any memory item in one click.

### 7.6 One-Click "Preview & Fix" Actions
Clicking **"Preview & Fix"** on any `fixable: true` finding invokes `POST /api/grex/health/findings/{finding_id}/preview-fix`, which routes straight into Milestone 3's safety pipeline:
1. Synthesizes the minimal targeted fix (e.g., repairing low-contrast token pair, adding missing `alt` text, generating `</script>`-escaped JSON-LD, or resolving an orphan link).
2. Produces a plain-English **Blast-Radius & Feature-Loss Report** + projected Health Score delta (`e.g., 88 -> 94`).
3. Executes **Sandboxed Dry-Run Verification** (`grab check` + `go test` + DOM/WCAG audit).
4. Presents a side-by-side diff for explicit human approval (**"Approve & Apply Fix"** with `X-CSRF-Token` + single-use approval token).
5. Captures a **Pre-Mutation `SHA-256` + `.down.sql` Snapshot** before atomic apply, marks the finding `resolved`, and enables instant **One-Click Restore**.

---

## 8. Proposed Architectural Decision Records (`ADR-029a`–`ADR-029d`)

- **`ADR-029a` — Local `.grab.html` Visual Studio (`grab current app`) & Zero-Inline-Style CSS Class Architecture:** Establishes `internal/currentapp` (`CGO_ENABLED=0`, loopback-only, `GRAB-E401` read-only sibling File Map), `textContent`-only inline editing protecting `{identifier}` bindings, class-driven responsive viewports (`1440px`/`768px`/`375px`), `:hover`/`:focus` Class Manager, live WCAG AA/AAA contrast meter, and single-source `createElementNS` SVG icons.
- **`ADR-029b` — PostgreSQL 18 Parameterized Query Loop Compiler, Server-Side Conditional Visibility & Global Synced `.grab` Components:** Enforces declarative `query_descriptor` -> `pgx` `$1..$N` SQL compilation (`WHERE EXISTS` parity, `TEXT` + `int64`), server-side evaluation of `visibility_rules` with zero hidden DOM leaks, and `global_components` + `global_component_usages` tables with paired `.down.sql` rollback and atomic `use cache` invalidation.
- **`ADR-029c` — System-Aware Stack Graph, Mandatory Blast-Radius Gate, `os.MkdirTemp` Sandbox Dry-Run & `SHA-256`+`.down.sql` Snapshot Restore:** Requires read-only 4-layer stack inspection prior to synthesis, plain-English Blast-Radius & Feature-Loss warnings, isolated `grab check` + `go test` + `.down.sql` reversibility verification, `0% -> 100%` SSE progress streaming, offline `golang.org/x/image` palette extraction, and digest-verified `SHA-256` + `.down.sql` Snapshot Restore (`ADR-024f`).
- **`ADR-029d` — Pure-Go Leased Audit Scheduler, 0–100 `int64` Health Scorecard & Persistent `grex_site_memory`:** Establishes PostgreSQL 18 fenced-lease scheduling inside `CGO_ENABLED=0` Go, 6-pillar `int64` 0–100 health scoring posted to GrabLab's Notifications/Messages panel, secret-free `grex_site_memory`, and one-click "Preview & Fix" routed through `ADR-029c`.

---

## 9. Master Acceptance & Verification Gates (Required Only After Owner Approval)

No implementation milestone may be marked `Complete` until **100%** of the following gates pass after final edits:

1. **Go Static Build & Test Gate (`grab.progress`):** `CGO_ENABLED=0 go build ./...` and `CGO_ENABLED=0 go test -count=1 ./...` pass across `windows/amd64` and `linux/amd64`, plus `go vet ./...` and `govulncheck ./...` clean.
2. **Canonical GRAB Format & Check Gate:** `grab check` passes on all `.grab` and `.grab.html` files; `grab format` stdout matches every `.grab` file byte-for-byte.
3. **Pure Semantic HTML5, CSS & SVG DOM Audit:** Automated DOM suites assert `divCount === 0`, `innerHTMLWriteCount === 0`, zero inline `style=""` attributes, zero `element.style.*` theme/layout writes, single-source `createElementNS` SVG icon usage, and Light & Dark WCAG AA (`>= 4.5:1`) + AAA meter accuracy across all Milestone 1–4 views.
4. **PostgreSQL 18 `pgx` & `.down.sql` Reversibility Gate:** Real PostgreSQL 18 tests verify parameterized `$1..$N` queries, `TEXT` + `int64` exact minor-unit/basis-point round-trips (zero floats), `WHERE EXISTS` query-loop deduplication, and clean `.up.sql` -> `.down.sql` -> `.up.sql` idempotent reversibility.
5. **Security, Confinement & Concurrency Gate:** Tests prove read-only sibling enforcement (`403` / `GRAB-E401`), `*.stable` exclusion, `GRAB-E402` SSRF blocking, `X-CSRF-Token` enforcement, `403` on tampered `payload_sha256` / approval tokens, `409` on replay/concurrent multi-worker contention (`201` single winner), and `409` drift protection on Snapshot Restore.
6. **Sandboxed Dry-Run & One-Click Restore Gate:** Live tests inject intentional syntax, test, WCAG, and `.down.sql` failures to verify hard-blocking in `internal/sandbox`, then verify full `0% -> 100%` build + one-click `SHA-256` + `.down.sql` Restore returns files and DB schema/state to exact pre-mutation `SHA-256` digests.
7. **Live Cross-Layer Gate 3B E2E Verification:** Full end-to-end integration spanning `grab.progress`, `grex-builder.progress`, `grablab-cms.progress`, and `grex-ai.progress` passes 100% before any `.stable` promotion.

---

## 10. Spec-First Review Gate & Next Phase

- **Current Gate:** **`Status: Approved`** — specification approved by project owner on `2026-12-05`; **Milestone 1** (`grab current app` + `grex-builder.progress` alignment) authorized for implementation.
- **Scope Rule:** Milestones 2–4 remain queued behind separate milestone authorizations; `*.stable` repositories remain strictly untouched.
