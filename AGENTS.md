# GRAB Engineering Instructions

GRAB is a Go-implemented, general-purpose
programming language and application platform.

## Architecture
- Follow approved GRAB blueprints and ADRs.
- Build the AST interpreter before a bytecode VM.
- Preserve simple, deterministic language semantics.
- Keep runtime, server, data, and UI modular.
- Treat future features as unimplemented until verified.

## Workflow
- **PostgreSQL-First Production Rule.** Target native Ubuntu PostgreSQL 16+ (including 18) with Redis 8.2 for multi-worker production. MariaDB remains a supported compatibility target. Use workspace-confined SQLite files only for zero-config, single-node development and test fixtures. SQLite has no native TCP listener.
- **Live Stable Tag Verification Rule.** Before citing a stable tag in any `HANDOFF.md` or specification, verify the relevant repository's `stable/main` against `git ls-remote stable refs/heads/main`. Refresh the tracking ref and tags if needed, then run `git describe --tags --abbrev=0 stable/main` in that repository. If live verification fails, leave the stable version unconfirmed.
- Inspect existing code before editing.
- Make small, reviewable changes.
- Use idiomatic Go and table-driven tests.
- Run the full Go test suite (`go test ./...`) after implementation.
- Update the `## Live GRAB 0.1 Status & Repository Map` section whenever you add a new feature, package, or command.
- Whenever a new milestone (such as GRAB 0.4, 0.5, etc.) is designed or completed, generate or update a visual `docs/features/grab_<version>_features.html` guide (and update `docs/features/index.html`) explaining the new features, developer benefits, visitor/user benefits, and visual examples in plain English.
- Do not overwrite uncommitted work.
- Do not modify production infrastructure.
- Do not commit, push, or deploy without approval.

## User Communication
- The project owner is a non-coder directing development in plain English. Always explain changes, errors, and design choices simply.
- Handle all file edits and terminal commands directly; do not ask the project owner to perform routine coding or command-line work.

## Mandatory Test Completion Gate
- NEVER mark a task complete or ask the user for approval until you have written automated tests covering the new language feature or bug fix AND executed the full test suite with 100% passing results.

### Cross-OS Windows + Ubuntu 24.04 WSL Verification Gate
Every implementation run on Windows MUST execute and pass both verification gates before marking work complete:
1. **Native Windows Gate (`CGO_ENABLED=0`):**
   - `CGO_ENABLED=0 go test -count=1 ./...`
   - `node --test` (when JS/frontend tests are present)
   - `python tests/integration_e2e.py` (when Python E2E tests are present)
2. **Cross-OS Linux / Ubuntu 24.04 WSL Gate (`CGO_ENABLED=0`):**
   - `CGO_ENABLED=0 GOOS=linux go build ./...`
   - When `wsl -d Ubuntu-24.04` is available, run Linux verification inside WSL (`wsl -d Ubuntu-24.04 -- bash -lc "cd /mnt/c/<repo-path> && CGO_ENABLED=0 go test -count=1 ./..."`, plus `node --test` / `python3 tests/integration_e2e.py` when present). If `go` or `grab` is missing in WSL Ubuntu-24.04, bootstrap them cleanly before running the Linux gate.

## Two-Repository Workflow & Release Protection
- **Repository Roles:**
  - `origin` (`https://github.com/urbanspress/grab.progress.git`): Active development repository for ongoing work, feature branches, experimental spikes, and in-progress milestone commits.
  - `stable` (`https://github.com/urbanspress/grab.stable.git`): Production release repository powering live VPS auto-deployment and public production releases.
- **Strict `stable` Protection:** All AI agents and models MUST push work-in-progress commits, drafts, and partial milestone checkpoints ONLY to `origin` (`urbanspress/grab.progress`). Pushing to `stable` (`urbanspress/grab.stable`) is strictly forbidden unless the milestone is 100% `Complete` in `docs/ROADMAP.md`, `go build ./...` and `go test -count=1 ./...` pass 100%, and `HANDOFF.md` records no pending milestone tasks.
- **Synchronized Releases:** Whenever a completed milestone is promoted to `stable`, the agent must push `main` and annotated version tags to both `origin` and `stable`, and create the matching GitHub Release on both repositories (`gh release create <tag> --repo urbanspress/grab.progress` and `gh release create <tag> --repo urbanspress/grab.stable`).
- **Release Tag Chronology Rule:** Always create and push annotated release tags strictly in ascending chronological order and never re-tag an older release after newer tags exist (so GitHub's Releases sidebar always stays in exact descending version order).
- **Release Assets & Plain-English Guides:** Every release promotion MUST run `scripts/build-release.ps1 -Version <X.Y.Z>` (which cleanly rebuilds `dist/`, verifies `cmd/grab/resource_windows.syso`, compiles `grab-windows-amd64.exe` and `grab-linux-amd64` with `CGO_ENABLED=0` and UTC `MMM DD YYYY HH:MM:SS` `BuildDate` ldflags, compiles a single flicker-free Inno Setup Windows installer `GRAB-Setup-<X.Y.Z>.exe` from `deploy/windows/grab-setup.iss` via `iscc` — Inno Setup `.exe` only, never `.msi` — and generates `SHA256SUMS.txt`), generate the plain-English e-commerce walkthrough PDF (`docs/releases/pdf/GRAB-v<X.Y.Z>-Guide.pdf` via `docs/releases/generate_release_guides.py`), and attach `GRAB-Setup-<X.Y.Z>.exe`, `grab-windows-amd64.exe`, `grab-linux-amd64`, `SHA256SUMS.txt`, and `GRAB-v<X.Y.Z>-Guide.pdf` to the **Assets** section of both repositories' GitHub Releases (`gh release upload --clobber --repo urbanspress/grab.progress` and `gh release upload --clobber --repo urbanspress/grab.stable`).
- **GitHub Metadata & Release Parity Rule:**
  1. Whenever a product or repository is renamed, update local code/docs **and** sync the GitHub repository slug (`gh repo rename`), GitHub "About" description (`gh repo edit`), and existing GitHub Release titles (`gh release edit`).
  2. Whenever a version release is approved, verify `SHA256SUMS.txt` in `dist/v<version>*` (ignoring `dist/verify-*`), push the annotated `v<version>` Git tag, and publish the official `gh release create v<version>` with all installers, binaries, bundles, and `SHA256SUMS.txt` attached.
  3. Whenever a new release version is published, update `docs/badges/release-v<version>.svg` (and its `README.md` reference) and run `go run ./cmd/grab github audit` to verify local badge parity and release hygiene.

### SemVer (MAJOR.MINOR.PATCH) & Release Compatibility Matrix Standard
1. **Strict `MAJOR.MINOR.PATCH` Semantic Versioning (`ADR-027c`):**
   - **`1.0.x` (`PATCH`):** Strictly for non-breaking bug fixes, security hardening, documentation polish, and cross-layer audit patches (`100%` drop-in compatible).
   - **`1.x.0` (`MINOR`):** For backwards-compatible new features, additive standard library/runtime capabilities, or new MCP/CMS/Builder endpoints.
   - **`2.0.0` (`MAJOR`):** Reserved for breaking architectural or contract changes—**never used without explicit project-owner approval (`ADR-027c`)**.
2. **Mandatory Release Compatibility Badge & Matrix Block:**
   - Every GitHub Release (`v1.0.1`, `v1.1.0`, etc.) across both `.progress` and `.stable` repositories MUST display at the top of its release notes:
     1. A **Release Type & Affected Layers** summary callout (`PATCH (v1.0.x)` vs. `MINOR (v1.x.0)`, which layer(s) changed, and whether any neighboring layer requires an upgrade).
     2. An **Ecosystem Compatibility Matrix** Markdown table covering all five layers:

````markdown
### Release Type & Affected Layers
- **Release Version & SemVer Tier:** `v<X.Y.Z>` (`PATCH 1.0.x — Non-Breaking Bug/Security/Audit Patch` | `MINOR 1.x.0 — Backwards-Compatible Feature Release`)
- **Affected Layer(s):** `<Layer Name>` (`urbanspress/<repo>`)
- **Neighboring Layer Upgrade Required?** `No — 100% drop-in compatible` (or explicit version requirement if `Yes`)

| Ecosystem Layer | Repository | Required Version Range | Touched in This Release? | Neighbor Upgrade Required? |
|---|---|---|---|---|
| **Core Language, Bytecode VM & Grisp Server** | `urbanspress/grab` | `>= v1.1.0 (< v2.0.0)` | `Yes` / `No` | `No` |
| **Reactive Frontend Runtime & 20-Element Library** | `urbanspress/grex-js` | `>= v1.0.0 (< v2.0.0)` | `Yes` / `No` | `No` |
| **Flagship Zero-Plugin CMS** | `urbanspress/grablab-cms` | `>= v1.0.1 (< v2.0.0)` | `Yes` / `No` | `No` |
| **Exclusive `mode: "visual"` Theme & Studio** | `urbanspress/grex-builder` | `>= v1.0.0 (< v2.0.0)` | `Yes` / `No` | `No` |
| **Autonomous Design, Content & SEO Agent** | `urbanspress/groxy-ai` | `>= v0.1.0` | `Yes` / `No` | `No` |
````

### Permanent VIBE-RUN-SUMMARY-XXX.pdf Standard
Every `VIBE-RUN-SUMMARY-XXX.pdf` generated across any repository (`grab report pdf` / `internal/runreport`) MUST contain all three structured sections below:
1. **Technical Changes & Verification Gates:** Files added or modified plus exact build, vet, and test suites passed.
2. **What This Means for Users & Everyday Examples:**
   - Opens with a plain-English headline summarizing the milestone's real-world leap.
   - Includes **`What Changed:`** and **`Real-World User Example:`** subsections in clear, non-technical language beneath the technical changes so any founder or user immediately sees how the storefront/app experience improved.
3. **Ecosystem Layer Impact & Upgrade Guide:**
   - Clearly states which neighboring ecosystem layers (`GrabLab CMS`, `GrexBuilder`, `Grex AI`, `DataGrab`, `GRAB`) benefit from or are affected by the changes and how they interact.
   - Every layer entry MUST explicitly carry one of the three status badges rendered as color-coded pills in `VIBE-RUN-SUMMARY-XXX.pdf`:
     - `[COMPATIBLE]` (Green): works with zero changes required.
     - `[SLIGHTLY COMPATIBLE]` (or `[UPGRADE RECOMMENDED]`, Amber): works in backwards-compatible mode but benefits from a minor upgrade.
     - `[UPGRADE REQUIRED]` (Red): neighboring layer must be upgraded to unlock or stay compatible with the changes.

### Mandatory Milestone Snapshot & Codex Handoff Rule
- **Ecosystem Snapshot & Codex Handoff Sync:** At the end of every milestone (before closing the milestone, handing off between agents, or pushing release promotions), every agent MUST run:
  ```powershell
  powershell -ExecutionPolicy Bypass -File C:\Development\grab.progress\scripts\sync-notebook-sources.ps1
  powershell -ExecutionPolicy Bypass -File C:\Development\grab.progress\scripts\generate-codex-handoff.ps1
  ```
  so `C:\Development\ECOSYSTEM-SNAPSHOT.md` and `C:\Development\CODEX-HANDOFF.md` always reflect the latest Git branches, commits, tags, `AGENTS.md`, `*-EXPERT.md`, `HANDOFF.md`, `docs\ROADMAP.md`, and `specifications\*.md` across all discovered `C:\Development\*` repositories.

## Tandem Handoff Protocol
- **Google Antigravity -> Codex:** If Google Antigravity fails to fix a bug or pass `go test ./...` after 2 attempts, or encounters complex spec/architecture work, it must stop editing and revert only the specific files it edited during that failed attempt. If any pre-existing uncommitted work would be affected, it must stop and ask the project owner for approval before reverting. It must log what it tried in `HANDOFF.md` and say: "Ready to hand off to Codex. Type `use-codex` to continue."
- **Codex handoff:** After architectural work or verification, record the incoming owner, next task and pending checks in `HANDOFF.md`. Close with the model and effort recommendation for that task.
- **Automatic Pickup:** Whenever either agent starts via `use-antigravity` or `use-codex`, it must immediately read `AGENTS.md` and `HANDOFF.md`, run `go test ./...` to confirm a clean baseline, and begin the next pending task without asking unnecessary setup questions.
- **Owner Update:** Whenever handing off work, the outgoing agent must explicitly update the `Current Owner` line in `HANDOFF.md` to the incoming agent (`Google Antigravity` or `OpenAI Codex`) before ending its turn.

### Internal Antigravity & Codex Model + Effort Routing (4-Pool Quota-Aware Matrix)
Route every phase to the exact **Model + Effort Tier** below so no single weekly quota pool depletes. Every Antigravity and Codex agent MUST follow this matrix and recommend the next tier at the end of every checkpoint:
- **Stage 1 - Pre-Implementation Specs & Roadmaps (`*-SPEC-*.md`):** **Claude Sonnet (Medium)** or **Hydrogen (Medium)** (backup: **GPT-OSS 120B (Medium)**).
- **Stage 2 - Pre-Implementation Cross-Layer Security & Contract Audits:** Alternate between **Claude Opus (High)** and **Orchestrator (Argon)** (reserved strictly for cross-layer boundaries, concurrency, and security audits).
- **Stage 3 - Core Multi-File Feature Implementation & Unit/DOM Tests:** Alternate across releases between **Claude Sonnet (High)**, **GPT-OSS 120B (High)**, and **Hydrogen (High)** so no single weekly quota pool depletes.
- **Stage 4 - Final Gate 3B E2E Closure, Walkthrough PDF & Dual-Remote Packaging:** **Gemini 3.8 Flash (`Single Package` mode)** or **Hydrogen (High)** (escalate to **Hydrogen (Extra)** or **Claude Opus (High)** only if a stubborn cross-layer bug requires deep root-cause debugging).
- **Mandatory Closing Handoff Rule:** Every agent response MUST end with a clear **"Recommended Next Model & Effort Tier"** recommendation naming both the exact model and effort level (e.g., `Switch to Claude Opus (High) for the cross-layer audit` or `Switch to Claude Sonnet (High) for the v1.6.0 implementation`) and why.
- **Mandatory Pause & Swap Prompt Rule:** Every active AI agent MUST pause at milestone boundaries or before high-risk cross-layer/pre-`v1.0.0` audits and explicitly tell the user which Model + Effort Tier to switch to next (per the matrix above), including a clear 1-sentence reason.
- If an issue remains unresolved after 2 attempts on `Google Hydrogen (Extra)` or `Orchestrator (Argon)`, trigger the **Tandem Handoff Protocol** and hand off to **OpenAI Codex**.

### Codex Model + Effort Tiers

End every Codex turn with **Recommended Next Model & Effort Tier**. Name one exact model and effort level from the row for the next task and give the reason in one sentence. Use the second option when the first is unavailable.

| Next task | Preferred Codex tier | Alternate Codex tier |
|---|---|---|
| Stage 1, pre-implementation specifications (`*-SPEC-*.md`) and roadmaps | GPT-6.2 Sol (Medium) | GPT-6.1 Sol (Medium) |
| Stages 2 and 4, cross-layer security and contract audits and pre-release sign-offs | GPT-6.2 Astra (High) | |
| Stage 3, core multi-file implementation and unit or DOM suites | GPT-6.2 Sol (High) | GPT-6.1 Terra (High) |
| Quick UI tweaks, packaging and snapshot syncs | GPT-6 Luna (Medium) | GPT-6.1 Sol (Medium) |

## Tiered Model Routing
- **Tier 1 — Frontier Models (`Google Hydrogen`, `Gemini 4 Argon`, `GPT-6.1 Sol`, `Claude Opus/Sonnet`):**
  - Authorized to execute multi-package architectural changes, compiler/VM features, and cross-cutting refactors using GRAB's standard milestone, ADR, and `go test ./...` verification rules.
- **Tier 2 — Fast Workhorse & Backup Models (`Gemini 3.8 Flash`, `OpenCode`, `Cline`, `Kilo Code`):**
  - Must operate in **Strict Single-Package Mode** for all Go code changes:
    1. **Read `GRAB-EXPERT.md` first** before making any code edit.
    2. **Scope edits to one Go package at a time** instead of multi-package mega-edits.
    3. **Verify every package immediately after editing:** run `go test -race ./<package>` (using `go test -count=1 ./<package>` when on Windows without CGO, plus `-race` inside CGO/Linux Docker when applicable) and differential `--engine=ast` vs. `--engine=vm` checks (`go test ./tests -run TestGRAB09`) whenever touching execution logic before moving to the next package.

## Current Priority
GRAB 0.1, **GRAB 0.2 (Localhost browser preview)**, **GRAB 0.3 (Control
flow, functions, and richer language)**, **GRAB 0.4 (Core standard library,
error model, and permissions)**, and **GRAB 0.5 (HTTP client, JSON, and async
task groups)** are complete and verified by `go test ./...` (commit `927564f` on `origin/main`).
**GRAB 0.6 (Persistent application server / GRAB Server)** is implemented,
following the owner's explicit Codex takeover authorization of
`specifications/GRAB-SERVER-SPEC-006.md` on November 11, 2026.
GRAB 0.6 is checkpointed and pushed to `origin/main` as `c4e9856` after a
100% passing full test suite. **GRAB 0.7 — Database access (GRAB Data)** is
complete and verified by `go test ./...` under the owner's explicit approval of
specification 007 and its design on November 11, 2026. The owner approved Go
1.26 minimum, dependency network access, and disposable MariaDB/PostgreSQL
containers, and handed ownership back to **Google Antigravity** in `HANDOFF.md`
for final wrap-up and checkpointing. See `docs/DATA.md` and
`docs/DATA-TESTING.md` for supported boundaries and verification evidence.

**GRAB 0.8 — Integrations, client adapters, and server scaling** specification
and design were explicitly approved by the owner on November 12, 2026.
Parts 1–3 are implemented and verified locally (100% passing automated test
suite across all packages on Windows and Linux, including pure-Go SQLite,
MariaDB, PostgreSQL, Redis integration and race tests). The optional 30-minute
sustained fault/load gate per specification 008 Section 12 is documented in
`docs/SCALE-TESTING.md`. See `docs/REALTIME-SCALING.md`, `docs/API.md`,
`docs/INTEGRATIONS.md`, and `docs/CACHE.md`. Follow `specifications/GRAB-SCALE-SPEC-008.md`
and `ADR-025a`–`ADR-025h`.
**GRAB 0.9 — Profile-driven IR and bytecode VM** is complete and verified by `go test -count=1 ./...` under **Google Antigravity** (following owner approval on November 12, 2026). See `specifications/GRAB-VM-SPEC-009.md` and `ADR-026a`–`ADR-026e`.
**GRAB 1.0 — Stable, production-ready platform & native MCP server (`grab mcp`)** is complete, verified, and released as `v1.0.0` (`go build ./...`, Windows `go test -count=1 ./...` across all 19 testable packages, Linux `go1.26.11` full `go test -race -mod=readonly -count=1 ./...`, `govulncheck v1.9.0 ./...` clean on both `go1.26.11` and `go1.27.4`, `go mod verify`, static `linux/amd64` build, `--read-only` container `server.asset` verification, and the 30-minute 1/2/4-worker sustained fault/load gate in `docs/SCALE-TESTING.md` 100% passing) under **Google Antigravity** (`specifications/GRAB-PLATFORM-SPEC-100.md`, `ADR-027a`–`ADR-027d`, `docs/features/grab_10_features.html`).
**Current Owner:** Google Antigravity.

Post-1.0 ecosystem tracks live in dedicated downstream repositories, and **all 6 core ecosystem layers are now 100% Complete at `v1.0.0+`**: **Step 1 (`grex-js v1.0.0`)** is complete in `urbanspress/grex-js`; **Step 2 (`grablab-cms v1.0.1`)** is complete in `urbanspress/grablab-cms` (Zero-Plugin Core + Exclusive Active Theme architecture); **Step 3 (`grex-builder v1.0.0` — Grex Theme Builder)** is complete in `urbanspress/grex-builder` (exclusive `mode: "visual"` GrabLab theme & visual design studio; `GREX-BUILDER-SPEC-100.md` approved & frozen); **Step 4 (`groxy-ai v1.0.0` — Groxy AI)** is complete in `urbanspress/groxy-ai.progress` / `urbanspress/groxy-ai.stable` (`GROXY-AI-SPEC-005.md` approved & frozen); **Step 5 (`gashboard v1.0.0` + `grabtaculous v1.0.0` + `grabman v1.0.0`)** is complete across `urbanspress/gashboard`, `urbanspress/grabtaculous`, and `urbanspress/grabman`; and **Step 6 (`groxy-desk v1.0.0` — Groxy Desk)** is **Complete** in `urbanspress/datagrab.progress` / `urbanspress/datagrab.stable` (`GROXY-DESK-SPEC-100.md` approved & frozen, branded Inno Setup installer `Groxy-Desk-Setup-1.0.0.exe` shipped). **Post-1.0 Feature Unlocks (`Groxy AI v1.1.0–v1.7.0`, `GrabLab CMS v1.2.0–v1.4.0`, `Grex Theme Builder v1.1.0–v1.2.0`)** are the **Next Active Roadmap**. Core GRAB (`v1.1.0`) remains focused exclusively on the language, compiler/VM, and Grisp server (`specifications/GRAB-PLATFORM-SPEC-110.md`, `ADR-028a`–`ADR-028c`, `docs/features/grab_11_features.html`).

## Live GRAB 0.1 Status & Repository Map

The `internal/runreport` package powers `grab report pdf`. Pipe a UTF-8 summary with a title, section headings and findings into the command from the project root. `grab init`, `grab lets create`, `grab build app`, `grab doctor`, `grab solve`, `grab dna`, and `grab audit` run 100% natively inside `grab` (`internal/wizard`, `internal/scaffolder`, `internal/audit`, `internal/dbsetup`, `internal/doctor`, `internal/solver`, `internal/sitedna`, `internal/manifest`), retiring the standalone `grabman` binary. Pass `--with-vibe-reports` to include reporting instructions and generate `specifications/VIBE-RUN-SUMMARY-001.pdf`.

Status below reflects source, tests, sustained fault/load benchmarks, and documentation on November 14, 2026.
GRAB 1.0 (`v1.0.0`) release gates and 30-minute sustained load/fault benchmarks are recorded in `docs/SCALE-TESTING.md` with 100% passing results across all platforms.

### GRAB 0.1–0.7 components and GRAB 0.8 implementation

| Component or feature | Current status |
| --- | --- |
| GRAB 0.8 platform and cache | `internal/platform` strict private configuration, independent grants and host secrets; `internal/cache` memory/standalone Redis, bounded exact values, TTLs, quotas and atomic fixed-window counters. See `docs/CACHE.md`. |
| GRAB 0.8 typed APIs and integrations | `internal/contracts` typed JSON validation and deterministic TypeScript/React generation; `internal/connect` integrity-locked connectors and SSRF-safe verified transport; `internal/events` signed ingestion, fenced durable inbox/outbox, atomic business work, retries/reconciliation and explicit maintenance on SQLite/MariaDB/PostgreSQL. See `docs/API.md` and `docs/INTEGRATIONS.md`. |
| GRAB 0.8 channels, workers and telemetry | `internal/realtime`, `use sockets`: explicit authorization/expiry/audiences, Origin and TLS/proxy checks, contract-validated JSON, bounded queues/rates, memory/standalone Redis pub/sub. `internal/server/workers.go`: private consecutive loopback workers, restricted verified spawning, source snapshots, aggregate pools, bounded restarts and rolling drains. `internal/telemetry`: opt-in authenticated OpenMetrics, verified-TLS OTLP/HTTP request and durable-attempt spans, bounded private labels/queues. Operator examples and limits: `docs/REALTIME-SCALING.md`, `examples/REALTIME.md`. Automated test suite passing 100%; sustained 30-minute fault/load gate recorded in `docs/SCALE-TESTING.md`. |
| Language specification | The approved 0.1, 0.2, 0.3, 0.4, and 0.5 specifications are in `specifications/GRAB-LANGUAGE-SPEC-001.md`, `specifications/GRAB-LOCALHOST-SPEC-002.md`, `specifications/GRAB-LANGUAGE-SPEC-003.md`, `specifications/GRAB-STDLIB-SPEC-004.md`, and `specifications/GRAB-CONNECT-SPEC-005.md`. |
| Source reader and lexer | Implemented and tested: UTF-8 validation, LF/CRLF positions, comments and whitespace, ASCII identifiers and GRAB 0.1/0.3/0.4/0.5 keywords (`use`, `try`, `catch`, `raise`, `do`, `together`, `wait`), text and byte escapes, numeric and byte literal tokens, punctuation (`[ ] { } , : ( ) .`), and source-located lexical errors (`GRAB-E001`–`GRAB-E007`). Bug fixed: `nextRuneIsDigit` now correctly peeks one character ahead after a consumed `-`, fixing single-digit and all negative decimal/float literals. Conformance fixes reject raw carriage returns inside text and locate unterminated text at its opening quote. Lexer and end-to-end tests pass. |
| Parser and formatter | Implemented and tested: top-level `use <module>`, `set`, `show`, `if`/`otherwise if`/`otherwise`/`end`, `repeat <count> times`, `for each <item> in <coll>`, `while <cond>`, `try`/`catch`/`end`, `raise`, `do together`/`wait for`/`end`, `make`/`using`/`give back`/`call` (including module-qualified `<module>.<function>`), parenthesized grouping, full GRAB 0.3 operator precedence (`not`, `times`/`divided by`/`modulo`, `plus`/`minus`, `joined with`, comparisons, `is`/`is not`, `and`, `or`), collection lookup (`.field`, `at`, `has`), single-line lists/maps/records, optional trailing commas, duplicate map-key/record-field errors, source spans, syntax error codes (`GRAB-E101`–`GRAB-E103`), and canonical source formatter (`parser.Format`). Parser tests pass. |
| AST | Implemented: program, `UseDecl`, statements (`set`, `show`, `if`, `repeat`, `for each`, `while`, `try`/`catch`, `raise`, `do together`/`TaskStatement`, `make`, `give back`, `call`), literals, identifiers, parenthesized/unary/binary/joined expressions, `.field`/`at`/`has` lookup nodes, function and module-qualified call expressions, and list/map/record nodes. |
| Runtime values and display | Implemented and tested: text, Boolean, `nothing`, arbitrary-precision integer, exact decimal, binary64 float, bytes, lists, ordered maps, and ordered records, with canonical display, exact integer/decimal arithmetic (`Add`, `Sub`, `Mul`, `Div`, `Mod`), deep equality (`Equal`), and ordered comparison (`Compare`). Runtime tests pass. |
| Interpreter, standard library, concurrency, and permissions | Implemented and tested: ordered `set`/rebind and `show`, pre-execution validation (module imports, name resolution, exhaustive `if` and `try`/`catch` branch bindings, `do together` task group validation `GRAB-E208`, function registration, and arity checking), control flow (`if`, `repeat`, `for each`, `while` with `1,000,000`-step guard), functions (`make`/`using`/`give back`/`call` with isolated call frames and `256`-frame recursion limit), structured concurrency (`do together`/`wait for` with snapshot isolation, deterministic top-to-bottom output/binding commit order, and sibling cancellation), structured error handling (`try`/`catch`/`raise`, error records, non-catchable fatal safety limits `GRAB-E306`/`GRAB-E307`, and `beginner`/`developer`/`production` diagnostic modes), 16 built-in standard library modules (`text`, `math`, `collections`, `dates`, `files`, `json`, `http`, `server`, `data`, `cache`, `api`, `connect`, `events`, `sockets`, `crypto`, and `env`), unified `.field`/`at`/`has` lookup across records and maps, default-deny filesystem permissions (`--allow-read`/`--allow-write` with sensitive-path blocklist `GRAB-E401`), default-deny network permissions (`--allow-net` with SSRF blocking `GRAB-E402`), default-deny environment variable permissions (`--allow-env` with `GRAB-E401`), deterministic output with LF, and Go benchmark/allocation suite (`benchmark_test.go`). Interpreter tests pass. |
| CLI | Implemented and tested: `grab run`, `grab migrate`, `grab serve`, `grab check`, and `grab format [--write]`; database manifest and separate read/read-write/migrate `--allow-db` grants alongside filesystem/network permissions and diagnostics. 0.8 adds `--platform-config`, independent cache/connector/events/channel/telemetry grants, typed API contracts, `grab generate client`, connector locking, event maintenance, and supervised `--workers` / `--worker-base-port`. 0.9 adds `--engine=auto|ast|vm`. Check/format remain offline. |
| Tests and conformance | GRAB 0.1–0.7 automated suites cover language, templates, HTTP/server, databases, CLI, permissions, and lifecycle. 0.9 adds full `--engine=ast`/`vm`/`auto` differential parity (`tests/grab09_vm_equivalence_test.go`), IR/VM unit & verifier suites, and `benchmark_test.go` comparisons. Real-service adapter tests and race verification are documented in `docs/DATA-TESTING.md`; offline runs may skip the remote services. |
| Example programs | Existing 0.1–0.6 examples plus `catalog_migrate.grab`, `catalog_seed.grab`, `catalog_app.grab`, two catalog templates, and `grab.data.json`. Run instructions are in `examples/DATA.md`; HTTP tests exercise the catalog. |
| GRAB 0.2 templates and localhost server | Implemented and tested in `internal/template` and `internal/server` per `specifications/GRAB-LOCALHOST-SPEC-002.md`: `.grab.html` `{<identifier>}` interpolation (e.g. `{title}`), `{{`/`}}` literal braces, companion and reusable template lookup, value binding, context-aware HTML escaping, source-located diagnostics, and loopback-only `grab serve` with security headers and graceful shutdown. |
| GRAB 0.6 persistent application server | Implemented and tested: `route` lexing/AST/parsing/formatting, conflict checks (`GRAB-E209`); prepared code and literal templates loaded once; immutable startup baseline and per-request bindings; `use server` HTML/JSON/text/redirect/custom-response/JSON-body helpers (`GRAB-E312`); request params/query/headers/body/form/proxy metadata; static-first routes, HEAD, 404/405; bounded concurrency/queue/body/deadline controls; public-bind opt-in, trusted proxies, confined static files and ETags; probes, redacted request/console logs, panic containment, atomic reload and graceful shutdown. See `examples/SERVER.md`, `internal/server/application_test.go`, and `tests/grab06_conformance_test.go`. |
| GRAB 0.7 database access | Implemented: `internal/data` adapters and interpreter `use data`, strict literal prepared SQL/type contracts, default-deny database grants/configuration, bounded pools/results/deadlines, explicit scoped transactions, versioned maintenance migrations, and prepared server generation cleanup. Real SQLite/MariaDB/PostgreSQL tests, CLI/HTTP/end-to-end coverage, and runnable catalog. Disk SQLite is confined rollback-journal mode on Windows/amd64 and Linux/amd64; unsupported constructs/platforms fail closed. See `docs/DATA.md` and `docs/DATA-TESTING.md`. |

### Not implemented

- GRAB 0.1–0.7 does not include user-defined types, user-authored file imports, or in-place collection mutation.
- GRAB 0.8 and GRAB 1.0 release gates are complete; reproducible 30-minute 1/2/4-worker load/fault benchmarks were verified on November 13, 2026 (`docs/SCALE-TESTING.md`). Redis Cluster/Sentinel, durable WebSocket replay, and automated cluster membership are excluded. Rolling mode conservatively requires unchanged contract bytes, DB manifests, worker policy and Redis pool totals; those changes need a stopped deployment. See `docs/SCALE-TESTING.md`.
- GRAB 0.9 IR/bytecode/VM (`specifications/GRAB-VM-SPEC-009.md`) and GRAB 1.0 native MCP server (`specifications/GRAB-PLATFORM-SPEC-100.md`) are implemented, verified, and released. Native machine-code JIT compilation and on-disk persistent bytecode caches remain deferred (`ADR-026a`, `ADR-026b`). Post-1.0 milestones remain planned and unapproved (`docs/ROADMAP.md`). Database support boundaries are in `docs/DATA.md`.
- The approved 0.1 through 0.7 conformance milestones are complete; this is rule-based test coverage, not a proof over every possible program.

### Repository directory and package map

| Path | Purpose |
| --- | --- |
| `internal/ir/`, `internal/vm/` | GRAB 0.9 AST-to-IR lowering, jump-threading optimizer, compact stack bytecode compiler, fail-closed static bytecode verifier, pooled VM executor (`sync.Pool`), `do together` task-group runner, and PC-range `try`/`catch` handler table. |
| `internal/platform/`, `internal/cache/` | GRAB 0.8 work in progress: strict cache configuration/capabilities/secrets and generation-owned temporary memory/standalone Redis adapters with exact codec and atomic counters. Tests and limits in `docs/CACHE.md`; full acceptance is tracked in `docs/SCALE-TESTING.md`. |
| `cmd/grab/` | CLI run/migrate/serve/check/format/mcp/init/lets-create/current-app/doctor/solve/dna/audit/report, typed client generation, connector locking and event maintenance; independent host grants, `--allow-env`, `--allow-scripts`, and multi-process flags. |
| `internal/studio/` | Loopback-only `grab current app` Visual Studio (`CGO_ENABLED=0`) with `GRAB-E401` active/read-only sibling `*.progress` File Map, read-only PostgreSQL/SQLite Database Inspector, live `tokens.css` & `:hover`/`:focus` CSS Class Manager + WCAG AA/AAA meter, `.grab.html` semantic visual canvas, and `SHA-256` snapshots. |
| `internal/sandbox/` | Milestone 3A `CGO_ENABLED=0` stack safety & palette engine: read-only 4-layer stack inspector & plain-English blast-radius analyzer (`inspect.go`), isolated `os.MkdirTemp(0700)` dry-run verifier & `SHA-256` + `.down.sql` snapshot restore (`dryrun.go`), and offline `golang.org/x/image` screenshot-to-`tokens.css` WCAG AA/AAA palette extractor (`palette.go`). |
| `internal/audit/`, `internal/dbsetup/`, `internal/scaffolder/`, `internal/wizard/`, `internal/doctor/`, `internal/solver/`, `internal/sitedna/`, `internal/manifest/`, `internal/runreport/` | Native Pre-Flight Setup Wizard (`grab lets create`, `grab init`, `grab build app`), persistent `~/.grab/system-audit.json`, DB discovery/seeding, Grex JS v1.0.0 workspace scaffolder, compatibility doctor, deterministic `grabman.lock` solver, Site DNA validator, and numbered Vibe PDF run reports (`VIBE-RUN-SUMMARY-XXX.pdf`). |
| `internal/mcp/` | Native `stdio` JSON-RPC 2.0 MCP server (`grab mcp`) with strict `--workspace` confinement, `GRAB-E401` sensitive-path blocking, read-only default (`--allow-write` opt-in), and 8 bounded tools (`grab_check`, `grab_format`, `grab_inspect_routes`, `grab_inspect_schema`, `grab_scaffold`, `grab_inspect_stack`, `grab_dry_run_verify`, `grab_extract_palette`). |
| `internal/contracts/`, `internal/connect/`, `internal/events/` | 0.8 typed contracts/client generation, verified connector adapters, signed webhooks and durable three-engine work/maintenance. |
| `internal/realtime/`, `internal/telemetry/` | 0.8 bounded authorized WebSocket transport and opt-in private metrics/traces. |
| `deploy/` | Production VPS deployment starter: Dockerfile, Caddyfile (automated TLS & HTTP/3), docker-compose.yml, and deployment guide. |
| `docs/` | Project documentation, including `docs/ROADMAP.md` (GRAB 0.1 through 1.1 + Post-1.0). |
| `docs/features/` | Self-contained HTML milestone feature guides (`index.html` hub and completed milestone guides `grab_04_features.html`–`grab_11_features.html`) explaining features, developer benefits, visitor/user benefits, and visual examples in plain English. |
| `docs/adr/` | Architecture decision register (`ADR-DECISION-REGISTER.md`) and recorded design boundaries. |
| `docs/blueprints/` | GRAB architecture blueprint PDFs; v1.0 is the approved baseline and v1.1 is not approved wholesale. |
| `examples/` | Runnable `.grab` programs and `.grab.html` templates, including SQLite catalog migration/seed/server examples plus `cache_app.grab` and `grab.platform.json`. See `DATA.md`, `SERVER.md` `CACHE.md` and `REALTIME.md`. |
| `internal/ast/` | Abstract syntax tree node types used by the parser, formatter, and interpreter. |
| `internal/interpreter/` | Validation and AST execution, 16 standard modules including crypto/env/data/cache/API/connectors/events/sockets, scoped database resources/transactions, generation-owned cache resources, capabilities (`--allow-read`/`--allow-write`/`--allow-net`/`--allow-env`), diagnostics, concurrency, server helpers, and benchmarks. |
| `internal/data/` | Host-owned database/sql adapters, strict SQL/contracts/configuration, engine authorization, confined rollback-journal SQLite VFS, remote TLS/DNS pinning, migrations, transaction/pool lifecycles, tests, and benchmarks. |
| `internal/lexer/` | Source reader, positions/spans, tokens, lexical analysis, and lexical diagnostics (`GRAB-E001`–`GRAB-E007`). |
| `internal/parser/` | Parser for GRAB 0.1–0.6 tokens, AST construction, and canonical code formatter (`format.go`). |
| `internal/runtime/` | Portable runtime values, arithmetic/comparison operations, and canonical display forms. |
| `internal/server/` | Persistent server: `prepared.go` (load-once code/templates), `application.go` (routing, limits, proxies, static files, logging, atomic reload), `supervisor.go` (listeners, signals, drain), platform signal files, table-driven tests, and `benchmark_test.go`. Legacy single-page mode is preserved. |
| `internal/template/` | `.grab.html` `{<identifier>}` parser, HTML lexical context analyzer, context-aware HTML/URL escaper, and renderer (`template_test.go`). |
| `specifications/` | Approved/implemented specifications 001–007, 009 (`GRAB-VM-SPEC-009.md`), and 100 (`GRAB-PLATFORM-SPEC-100.md`), plus owner-approved GRAB 0.8 specification `GRAB-SCALE-SPEC-008.md`. Post-1.0 milestones remain unapproved. |
| `tests/` | GRAB 0.8 cache, channel, 1/2/4-worker and complete durable-workflow fixtures (including opt-in two-worker Redis/MariaDB/PostgreSQL vectors), plus `conformance_test.go` (0.1), `localhost_conformance_test.go` (0.2), `grab03_conformance_test.go` (0.3), `grab04_conformance_test.go` (0.4), `grab05_conformance_test.go` (0.5), `grab06_conformance_test.go` (0.6 HTTP), `grab07_conformance_test.go` (0.7 DB), `grab09_vm_equivalence_test.go` (0.9 AST/VM/Auto parity), `structure_test.go` (AST spans), and `README.md`. |
| Repository root | `go.mod` declares module `grab`, Go 1.26 minimum, and pinned pure-Go SQLite/MariaDB/PostgreSQL dependencies; `go.sum` locks downloads. `AGENTS.md`, `HANDOFF.md`, and `GRAB-EXPERT.md` hold agent workflow rules, active ownership, and non-negotiable invariants. `index.grab` is runnable; `.gitignore` excludes local catalog files/build artifacts. |

### Build, run, and test commands

Run these commands from the repository root with Go 1.26 or newer available on `PATH`:

```sh
# Build all Go packages, including the CLI.
go build ./...

# Run the checked-in sample using the CLI.
go run ./cmd/grab run index.grab

# Start the localhost browser preview server on http://127.0.0.1:8080/
go run ./cmd/grab serve examples/hello.grab

# Run the full Go test suite.
go test ./...
```
