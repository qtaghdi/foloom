---
name: foloom-presentation-editing
description: Implement or verify Foloom PPTX slide or object edits, package preservation, or intentional local imports of legacy PPT.
---

# Foloom Presentation Editing

Read [PPTX editing](../../../docs/pptx-editing.md) and [legacy import](../../../docs/ppt-import.md). Trace PPTX operations through `internal/formats/pptx`, `internal/transport/httpapi/presentation.go` and `apps/web-editor/src/pptx`. Legacy conversion is a separate CLI flow under `internal/formats/ppt`.

- Resolve presentation and slide order from package relationships. Reuse the current revision, document ID, and exact expected text or geometry for writes. Preserve stable slide IDs, notes, media, themes and unrelated ZIP members.
- Keep slide add or delete as a single structure action. Read the current revision and inspect the exact 1-based slide position before deletion. Expected text or geometry is required only for edit types that use those fields. Validate references, layout and last-slide constraints. Verify that rejected deletes leave the file unchanged. Geometry is stored in EMU; the browser displays mm. Compare aspect locks and observed external-editor rounding.
- For binary PPT, use the explicitly selected source and a new destination. Work on a copy with an isolated LibreOffice profile. Validate output before publishing and compare the source hash. Before claiming the result is editable, open the new absolute PPTX path or run `foloom -check`; the editor applies its own limits. Keep native file compatibility claims tied to the application actually tested.
- Run `GOTOOLCHAIN=go1.25.0 go test -race ./internal/formats/ppt ./internal/formats/pptx ./internal/transport/httpapi ./cmd/foloom`. Set `FOLOOM_TEST_LIBREOFFICE=1` for the installed Impress conversion cases. Run `make web-test package-smoke` if the browser or packaging changes. To claim native verification for a structural edit, reopen and resave that edited copy in the applicable native app.

Report the operation, guard cases, affected parts, and open/save/reopen result in Foloom and the verified external application.
