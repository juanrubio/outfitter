# Runtime Staleness Review — Outdated Node and uv Detection

- **Design**: [`2026-12-08-runtime-staleness-design.md`](../../superpowers/specs/2026-12-08-runtime-staleness-design.md)
  (reviewed by an independent Opus pass against the code before planning)
- **Plan**: [`2026-12-08-runtime-staleness.md`](../../superpowers/plans/2026-12-08-runtime-staleness.md)
- **Review Status**: Approved after fixes (independent Opus whole-branch review)

## Deliverables Reviewed

1. Catalog schema: `runtime`, `version_request`, `runtimes` category, validation.
2. Ownership, inspection, and the runtime removal guard.
3. Version requests in the upstream lookup and mise commands.
4. TUI warning line, key `5`, demo data.
5. `doctor` runtimes section and JSON.
6. Documentation and traceability.

## Review Findings

Fixed (each with a test that failed first):

1. **Important** — an nvm/apt Node was compared against mise's latest, so bare
   `outfitter update` and `u` queued a blocked step and failed.
   `TestUpstreamSkipsUnmanagedInstalledRuntime`.
2. **Important** — a global pin other than LTS (for example `node = "22"`)
   showed outdated forever because latest ignored the user's request. The
   inspector now records `requested_version` from `mise ls --global` and
   resolves latest against it. `TestRuntimeLatestFollowsGlobalRequest`.
3. **Important** — a mise shim with no global request was classed mise-owned and
   its version came from the project's config. It is now reported as not
   installed. `TestInspectLocalRuntimeOutsideGlobalConfigIsNotInstalled`.

Deferred minors:

- ~~Shadow detection is skipped for runtimes; it should skip only Oh My Pi.~~
  Resolved in [#3](https://github.com/juanrubio/outfitter/issues/3): detection
  now runs for every tool, Oh My Pi and Synth City included, because a hidden
  managed copy is misleading for them too. Copies that another manager owns are
  reported without an offer to remove them.
  `TestGlobalMiseToolsWarnAboutShadowingCopies`.
- `mise ls --global` is read once per global-ownership tool.
- `RuntimeDependents` counts dependents queued for removal in the same plan.
- `version_request` is not validated against `[A-Za-z0-9._-]+` (not injectable;
  commands are argv lists).
