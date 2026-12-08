# Runtime Staleness Detection Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Outfitter detects outdated mise-managed runtimes (node, uv), shows them in the TUI with a banner and in `outfitter doctor`, and fixes them through the normal plan flow.

**Architecture:** `node` and `uv` become catalog tools flagged `runtime = true` in a new `runtimes` category, managed through the global mise config. The existing inspector, plan builder, adapter, and `u` (queue all updates) key handle them. A TUI header line and a read-only `doctor` section surface the state.

**Tech Stack:** Go, Cobra, Bubble Tea v2, Lip Gloss v2, mise.

**Spec:** [docs/superpowers/specs/2026-12-08-runtime-staleness-design.md](../specs/2026-12-08-runtime-staleness-design.md)

## Global Constraints

- Tests are offline and host-independent; inspector and adapter tests use the fake `Runner`/`lookPath`, never real mise (AGENTS.md).
- No raw hex colors in `internal/tui`; use `internal/theme` tokens.
- Runtime catalog entries: `backend = "mise:github"`, bare packages `node` and `uv`, `version_request` `lts` for node and `latest` for uv, category `runtimes` with `num = 5`.
- Update is `mise upgrade --global <name>`; install is `mise use --global <name>@<version_request>`.
- `doctor --fix`, `--yes`, `--dry-run` keep meaning shell rc changes only. The printed fix is `outfitter update node uv`.
- No new network behavior: doctor reads cached upstream state (`engine.LoadCache`).
- Every doc lives under `docs/`; run `make docs-check` after doc edits. `make check` and `make race` must pass.
- Conventional commits; before the final commit run `/code-review`, `/simplify`, `/verify`.

## Review Focus

1. nvm or apt Node on PATH (not mise-owned): shown as unmanaged, update and remove blocked, excluded from the banner. Pinned in Task 2 and Task 5.
2. A project-local `.mise.toml` pinning a different Node must not affect the result: the global inventory is read. Pinned in Task 2.
3. Offline or failed `mise latest`: no banner, no crash, `CheckStatus` error. Pinned in Task 3.
4. Replacement catalog without `node`/`uv` still installs prerequisites. Pinned in Task 3.
5. User catalog sets `runtime = true` on a custom tool, or lists node/uv in a profile: validation error. Pinned in Task 1.

---

### Task 1: Runtime schema, validation, and catalog entries

**Files:**
- Modify: `internal/domain/domain.go` (Tool struct)
- Modify: `internal/catalog/catalog.go` (`userTool`, merge), `internal/catalog/meta.go` (allowed tool keys), `internal/catalog/validate.go`
- Modify: `internal/catalog/default_catalog.toml`
- Test: `internal/catalog/catalog_test.go`, `internal/domain/domain_test.go`

**Interfaces:**
- Produces: `domain.Tool.Runtime bool` (`toml:"runtime"`, `json:"runtime"`), `domain.Tool.VersionRequest string` (`toml:"version_request"`, `json:"version_request"`), `func (t Tool) Request() string` returning `VersionRequest` or `"latest"` when empty, `func IsRuntimeID(id string) bool` true only for `node` and `uv`.

- [ ] **Step 1: Write failing tests**
  - `TestDefaultCatalogHasRuntimes`: the default catalog has `node` (`VersionRequest == "lts"`, `Runtime`) and `uv` (`"latest"`, `Runtime`) in category `runtimes`, and neither appears in any profile's `Tools`.
  - `TestUserCatalogRejectsRuntimeMisuse` (table): `runtime = true` on tool id `mytool` errors; adding `node` to a user profile errors; unknown key still errors.
  - `TestToolRequest`: empty `VersionRequest` gives `"latest"`; `"lts"` gives `"lts"`.
- [ ] **Step 2: Run** `go test ./internal/catalog ./internal/domain` — expect FAIL (fields undefined).
- [ ] **Step 3: Implement** the fields, `Request()`, `IsRuntimeID`; add `runtime` and `version_request` to `userTool`, the merge code, and the allowed-key set in `meta.go`; in `validateStandaloneTool` reject `Runtime` when `!IsRuntimeID(tool.ID)` and reject a runtime tool listed in `tool.Profiles`; in `validateStandaloneCatalog` reject a profile whose `Tools` contains a runtime tool. Add category `runtimes` (`num = 5`, title `RUNTIMES`) and the two tool entries to `default_catalog.toml`.
- [ ] **Step 4: Run** `go test ./internal/catalog ./internal/domain` — expect PASS; fix any hardcoded tool/category counts in existing tests.
- [ ] **Step 5: Commit** `feat(catalog): add runtime tools node and uv`

### Task 2: Global ownership, inspection, and the remove guard

**Files:**
- Modify: `internal/domain/domain.go` (`RequiresGlobalMiseOwnership`), `internal/domain/plan.go` (`BuildActionPlan`)
- Modify: `internal/engine/inspector.go` (`InspectLocal`)
- Test: `internal/domain/domain_test.go`, `internal/engine/inspector_test.go`

**Interfaces:**
- Consumes: Task 1 `Tool.Runtime`.
- Produces: `RequiresGlobalMiseOwnership()` now true for omp or any `Runtime` tool; `func RuntimeDependents(runtime Tool, tools []Tool, states map[string]ToolState) []string` returning IDs of installed tools needing the runtime (`node`: backend `BackendMiseNPM`; `uv`: backend `BackendUV`); `PlanStep.Blocked` set on a runtime removal with dependents.

- [ ] **Step 1: Write failing tests**
  - `TestRuntimeDependents` (table): node with an installed npm tool returns its ID; with none installed returns empty; queued-but-uninstalled tools do not count.
  - `TestBuildActionPlanBlocksRuntimeRemoval`: removing `node` with an installed `mise:npm` tool yields `Blocked` containing the dependent's ID.
  - `TestBuildActionPlanBlocksExternalRuntimeUpdate`: `node` with `ProvenanceExternal` and action update is `Blocked`.
  - `TestInspectLocalReadsGlobalInventoryForRuntimes`: the fake runner sees `mise ls` called with `--global` for `node`, and a project-local different version in the non-global output is ignored.
- [ ] **Step 2: Run** `go test ./internal/domain ./internal/engine` — expect FAIL.
- [ ] **Step 3: Implement.** `RequiresGlobalMiseOwnership`: `t.Runtime || (omp condition)`. In `InspectLocal` keep the omp unverified-request branch under a `tool.Binary == "omp"` check so runtimes only get the global inventory read. Implement `RuntimeDependents` in `plan.go` and set `step.Blocked = "needed by: " + strings.Join(ids, ", ")` for `ActionRemove` before the command is built.
- [ ] **Step 4: Run** the same tests — expect PASS.
- [ ] **Step 5: Commit** `feat(engine): own runtimes via global mise and guard their removal`

### Task 3: Version requests in latest lookup and mise commands

**Files:**
- Modify: `internal/engine/inspector.go` (`latestVersion`), `internal/domain/plan.go` (`DefaultInstallCommand`, `DefaultUpdateCommand`), `internal/adapter/mise.go`
- Test: `internal/engine/inspector_test.go`, `internal/adapter/adapter_test.go`, `internal/domain/domain_test.go`

**Interfaces:**
- Consumes: Task 1 `Tool.Request()`.
- Produces: inspector runs `mise latest <spec>@<request>` for runtime tools; adapter install/migrate emits `mise use --global <spec>@<Request()>`; update emits `mise upgrade --global <spec>`.

- [ ] **Step 1: Write failing tests**
  - `TestLatestVersionUsesVersionRequest`: fake runner records `latest node@lts` for node; plain tools still call `latest <spec>` unchanged.
  - `TestLatestVersionFailureSetsErrorStatus`: runner errors give `CheckStatus == StatusError`, empty `LatestVersion`, and `IsOutdated()` false.
  - `TestRuntimeInstallKeepsLTS`: adapter install and migrating update for `node` emit `use --global node@lts`, never `@latest`; uv emits `uv@latest`; `DefaultInstallCommand(node)` is `mise use --global node@lts`.
  - `TestPrerequisitesWithoutRuntimeEntries`: with a catalog lacking node/uv, an npm install still emits `use --global node@lts` first.
- [ ] **Step 2: Run** `go test ./internal/engine ./internal/adapter ./internal/domain` — expect FAIL.
- [ ] **Step 3: Implement.** In `latestVersion`, append `"@" + tool.VersionRequest` to the spec only when `VersionRequest != ""`. Replace the hardcoded `"@latest"` in `DefaultInstallCommand` and in the adapter install and migrate branches with `"@" + tool.Request()`. Leave the prerequisite constants untouched.
- [ ] **Step 4: Run** the same tests — expect PASS; run `go test ./...` to catch fixtures that assumed 50 tools.
- [ ] **Step 5: Commit** `feat(adapter): honor version requests for runtimes`

### Task 4: TUI banner, category key, and demo

**Files:**
- Modify: `internal/tui/app.go` (`jumpToCategory` key handling at the `"1", "2", "3", "4"` case), `internal/tui/render.go` (header, next to `selfUpdateWarning`)
- Modify: `internal/demo/demo.go`
- Test: `internal/tui/tui_test.go`, `internal/demo/demo_test.go`

**Interfaces:**
- Consumes: Task 1 and Task 2 (`Tool.Runtime`, `ProvenanceMise`).
- Produces: `func (m *Model) runtimeWarning() string` returning `""` or `⬆ Node 24.22.0 → 24.23.0 · uv 0.13.7 → 0.13.13 available · [u] queue updates`.

- [ ] **Step 1: Write failing tests**
  - `TestRuntimeWarningListsOutdatedMiseRuntimes`: outdated node and uv with `ProvenanceMise` produce the line; up-to-date gives `""`.
  - `TestRuntimeWarningIgnoresExternalRuntime`: outdated node with `ProvenanceExternal` gives `""`.
  - `TestUQueuesOutdatedRuntimes`: pressing `u` sets `ActionUpdate` on the outdated runtimes.
  - `TestJumpToRuntimesCategory`: key `5` focuses the runtimes category.
  - `TestDemoShowsOutdatedRuntime`: demo states include an outdated fictional runtime and the banner renders in demo mode.
- [ ] **Step 2: Run** `go test ./internal/tui ./internal/demo` — expect FAIL.
- [ ] **Step 3: Implement** `runtimeWarning` (iterate `m.catalog.Tools`, `Runtime` and `states[id].IsOutdated()` and `Provenance == ProvenanceMise`; use the warning theme token already used for the self-update line) and render it in `render.go` after the self-update line; add `"5"` to the jump case; add runtime entries to the demo catalog states, and update counts in existing tests.
- [ ] **Step 4: Run** the same tests — expect PASS.
- [ ] **Step 5: Commit** `feat(tui): warn about outdated runtimes`

### Task 5: Doctor runtimes section

**Files:**
- Modify: `internal/cli/doctor.go`
- Test: `internal/cli/cli_test.go`

**Interfaces:**
- Consumes: `Deps.InspectLocal`, `engine.LoadCache(engine.DefaultCachePath(home))`, the catalog loader used by the `status` command in `internal/cli/tools.go`.
- Produces: `type runtimeStatus struct { ID, Installed, Latest string; Outdated, Managed bool }` with json keys `id`, `installed_version`, `latest_version`, `outdated`, `managed`; `doctorReport.Runtimes []runtimeStatus` (`json:"runtimes"`); printout `Runtimes:` lines plus `Fix: outfitter update node uv` when any managed runtime is outdated.

- [ ] **Step 1: Write failing tests**
  - `TestDoctorReportsOutdatedRuntimes`: injected `InspectLocal` and a temp-home cache with node 24.22.0 → 24.23.0; output contains both versions and `outfitter update node uv`.
  - `TestDoctorJSONIncludesRuntimes`: `--json` has a `runtimes` array with `outdated: true`.
  - `TestDoctorRuntimesWithoutCache`: no cache file prints installed versions and `latest unknown (run outfitter check)`, no network call.
  - `TestDoctorRuntimesReportedWhenIntegrated`: runtimes section also prints when shell integration is OK (early-return path).
  - `TestDoctorUnmanagedRuntime`: external node prints `not managed by mise`, `managed: false`, and no fix line.
  - `TestDoctorFixStillOnlyTouchesRC`: `--fix --yes` calls no `RunPlan`.
- [ ] **Step 2: Run** `go test ./internal/cli` — expect FAIL.
- [ ] **Step 3: Implement** `func collectRuntimes(ctx, cat, deps) []runtimeStatus` merging local state with cached latest versions; populate `report.Runtimes` before any early return in `runDoctor` and print the section right after `printDoctorDiagnosis`. Demo mode prints a fictional outdated runtime in text and JSON.
- [ ] **Step 4: Run** `go test ./internal/cli` — expect PASS.
- [ ] **Step 5: Commit** `feat(cli): report runtimes in doctor`

### Task 6: Docs, evidence, and full verification

**Files:**
- Modify: `docs/specs/product.md`, `docs/specs/tui.md` (header line, key `5`, categories), `docs/mockups/` (runtimes row and banner), `docs/evidence/traceability.md`, `docs/evidence/implementation-progress.md`, `docs/README.md` (link the new spec and plan)
- Create: `docs/evidence/reviews/runtime-staleness.md`

- [ ] **Step 1:** Update the docs for the schema fields, runtimes category, banner, `doctor` section, and additive output changes (`status`, `check`, `catalog export`, bare `update`). Add traceability rows mapping each requirement to its tests.
- [ ] **Step 2: Run** `make docs-check` — expect `docs-check: ok`.
- [ ] **Step 3: Run** `make check && make race` — expect PASS.
- [ ] **Step 4:** Run `/code-review`, `/simplify`, `/verify`; record the review in `docs/evidence/reviews/runtime-staleness.md`.
- [ ] **Step 5: Manual verify.** Run `make run ARGS="--demo"` and confirm the banner, the `5` key, and `u`. Run the real binary: `go run ./cmd/outfitter doctor` shows node 24.22.0 → 24.23.0 on this machine; queue and apply the node update in the TUI.
- [ ] **Step 6: Commit** `docs: document runtime staleness detection`
