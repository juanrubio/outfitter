# Contributing to Outfitter

Use Go 1.27.2 or newer. Read [AGENTS.md](AGENTS.md) and the
[documentation index](docs/README.md) before changing behavior.

1. Create a focused branch.
2. Add or update tests for behavior changes.
3. Run `make check` and, for execution or concurrency work, `make race`.
4. Update the relevant specification or plan when behavior or scope changes.
5. Keep demo data fictional and fixtures redacted.
6. Open a pull request against `master`. Only the maintainer commits to it
   directly; [AGENTS.md](AGENTS.md#changes-and-review) describes that workflow.

Do not commit credentials, cookies, tokens, account emails, raw provider
payloads, or user filesystem paths.

## Releasing

Only the maintainer releases.

1. Push `master` and wait for CI to pass.
2. Choose the version `x.y.z`, without a `v`. While the major version is 0,
   raise `z` for fixes, new catalog tools, and small features, and `y` for
   larger features or anything a user has to act on.
3. Write the notes in a file outside the repository, for people who use
   Outfitter rather than work on it:
   - One sentence with the reason to update.
   - One bullet per change they will notice, with its issue number.
   - Anything they must do by hand.
   - How to update (`outfitter self-update`, or `O` in the TUI, then restart),
     the supported platforms, and `SHA256SUMS`.
4. Optionally rehearse. This runs the checks and builds the files in
   `dist/x.y.z`, and publishes nothing:

   ```sh
   make release-build VERSION=x.y.z
   ```
5. Publish:

   ```sh
   make release VERSION=x.y.z NOTES=notes.md
   ```

`make release` stops before changing anything if the tree has uncommitted
changes, `master` and `origin/master` differ, the version is not newer than the
latest tag, the notes are missing, `gh` is not signed in, or a check fails. It
works on a temporary checkout of the commit it will tag, so you can keep editing
meanwhile. The steps:

1. runs `make check` and `make race`;
2. builds `outfitter_<version>_<os>_<arch>` for Linux and macOS on `amd64` and
   `arm64`, writes `SHA256SUMS`, and checks that the binary for this machine
   reports the right version;
3. creates and pushes the annotated tag `v<version>`;
4. publishes the release with the notes, the four binaries, and `SHA256SUMS`;
5. downloads the published files and checks them against `SHA256SUMS`.

If it fails after creating the tag, the error lists the commands that take the
release back. The file names matter: installed copies look for exactly those when
they update themselves, so the release tool and self-update share the code that
builds them.
