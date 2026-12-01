---
name: foloom-release
description: Verify Foloom builds, packaged editors, installed user skill migrations, development integration and authorized artifact releases.
---

# Foloom Release

Read the root engineering guide and [packaging](../../../docs/packaging.md). Identify the candidate and the requested result, such as integration into `main` or an authorized artifact delivery.

- Start with `make verify web-test package-test package-smoke`. Keep tracked generated HTML in sync with source and keep ignored assets out of commits. Check the clean-build lockfile and run `make release-package-test` for the host package. Where scope warrants, use the platform matrix in packaging docs.
- Inspect the archive manifest, checksum, and the extracted binary with representative DOCX, PPTX and XLSX copies. Legacy PPT depends on local LibreOffice. Keep bin validation, artifact-native verification, and externally published versions separate.
- If the installable `$foloom` instructions change, compare the repo copy and embedded template. Check supported update, backup, uninstall, and customized-skill preservation in `internal/hostinstall`. The development skills are discovered through the repository.
- Verify the issue-linked topic head into `develop`, then the reviewed exact `develop` head for `main`; confirm the final graph/tree and issue states. Keep publishing and user/account changes within the requested authorization.

Report the exact commit, toolchain, test results, archive scope and observed remote status.
