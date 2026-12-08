# Runtime staleness detection (design)

Status: awaiting approval. Size: small change (one new catalog concept, reused
inspector, TUI, and doctor paths).

## Intent

Outfitter exists to fix stale programs. It installs `node@lts` and `uv@latest`
into the global mise config as hidden prerequisites
(`internal/adapter/mise.go`) and then never looks at them again. A machine can
therefore run a Node with known vulnerabilities (observed: Node 24.22.0 with a
Brotli RCE fixed in 24.22.1, while `mise outdated` reports 24.23.0) and
outfitter says nothing. Outfitter should detect outdated runtimes, report them
in the TUI and in `doctor`, and make the fix one step in the TUI, which is
where the user spends ~99% of their time.

## Goals

- Node and uv appear as first-class rows that show the existing outdated marker.
- The TUI shows a persistent header line when any runtime is outdated, with a
  single key to select all outdated runtimes for update.
- Updates go through the normal plan review and execution flow
  (`mise upgrade --global node`).
- `outfitter doctor` and `--json` output report runtime state and print the
  exact fix command; `doctor --fix` runs the upgrade after confirmation.

## Non-goals

- Vulnerability or CVE awareness. Mise exposes only "outdated"; outdated is the
  signal.
- Runtimes beyond node and uv (python, go, etc.).
- A second, separate update path outside the plan pipeline.

## Anti-goals

- Runtimes must not be removable while npm- or uv-backed tools depend on them.
- Runtimes must not pollute profiles (they are not user-selected content).

## Approaches considered

- **A. Catalog entries only.** Reuses the marker, selection, and plan flow, but
  gives no proactive banner and needs `doctor` bolted on.
- **B. Separate check outside the catalog.** Simple detection, but needs its own
  fix flow, a second update path.
- **C. Hybrid (chosen by the user).** Catalog entries flagged as runtimes, plus a
  TUI banner and `doctor` section reading the same state.

## Design

Revised after an independent code review; every item below was checked
against the code.

1. **Catalog entries.** `node` and `uv` in a new `runtimes` category
   (number 5), `backend = "mise:github"` with bare packages `node` and `uv`
   (short names already pass through `miseSpec` unchanged). They carry a new
   `runtime = true` attribute and a `version_request` (`lts` / `latest`).
   `runtime` and `version_request` are added to `userTool` and the
   unknown-key allowlist (`internal/catalog/catalog.go`, `meta.go`); users
   cannot set `runtime` on their own tools (validated).
2. **Explicit commands.** `DefaultInstallCommand` appends `@latest`
   (`plan.go:252`), which would move Node off LTS. Runtime entries use
   explicit `install_cmd` values (`mise use --global node@lts`,
   `mise use --global uv@latest`); tests cover the install and migrate paths.
   Update is `mise upgrade --global <name>`.
3. **Ownership.** Replace `RequiresGlobalMiseOwnership()` (hardcoded to omp)
   with a predicate that also covers runtimes. This brings in the global
   inventory read (`--global --cd /`), `upgrade --global`, and the existing
   block on non-mise ownership. A Node from nvm or apt is shown as unmanaged
   and blocked, never compared against mise's latest and never removed.
4. **Latest version.** Resolved with `mise latest <name>@<version_request>`;
   the builder confirms this works for `node@lts` and falls back to
   `mise outdated --json --global`, which honors the request natively.
5. **Remove guard.** `BuildActionPlan` sets `step.Blocked` when removing a
   runtime that an installed tool needs: node for any installed `mise:npm`
   tool, uv for any installed `uv` tool. Only installed tools count, not
   queued installs.
6. **Prerequisites.** The `node@lts` and `uv@latest` constants stay as the
   fallback, so a replacement catalog without these entries still installs
   prerequisites. A user entry for `node` or `uv` in extend mode overrides
   the built-in one. Runtimes are rejected in profiles in both directions
   (`validate.go`).
7. **TUI.** A persistent header line mirrors `selfUpdateWarning`:
   "Node 24.22.0 -> 24.23.0 available - press `u` to queue updates". `u`
   already queues all updates (`app.go:597`, `tui.md:182`) and covers
   runtimes, so no new key is added. Category jump keys extend to `5`
   (`app.go:591`); `tui.md` and mockups are updated.
8. **Doctor.** Report-only: a runtimes section (installed vs latest) and a
   `runtimes` array in `--json`, with the fix printed as
   `outfitter update node uv`. `--fix`, `--yes` and `--dry-run` keep meaning
   shell rc changes only. Doctor loads the catalog and uses the cached
   upstream state, with no new network behavior. Demo mode shows a fictional
   outdated runtime.
9. **Output changes.** `status`, `check`, `catalog export` and `--json` now
   include `node` and `uv`, and `outfitter update` with no arguments upgrades
   runtimes. Demo data, fixtures and counts in tests and `tui.md` mockups
   shift accordingly.

## Constraints

- Tests are offline and host-independent; inspector tests use the fake `Runner`.
- No raw hex colors in `internal/tui`.
- Update `docs/specs/product.md`, `docs/specs/tui.md`, mockups and the
  traceability matrix, then run `make docs-check`.
- Phase review record under `docs/evidence/reviews/` before commit.

## Left to the builder

Banner wording; whether `mise latest node@lts` or `mise outdated --json` is
the final latest-version source; how profile exclusion is enforced in code.
