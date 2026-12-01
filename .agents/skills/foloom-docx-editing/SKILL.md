---
name: foloom-docx-editing
description: Implement or review Foloom DOCX editing changes involving body structure, runs, formatting, objects, tracked changes, or history.
---

# Foloom Docx Editing

Identify the exact user operation, editable target, and document shape in [DOCX editing](../../../docs/docx-editing.md). Trace the normal path through `internal/formats/docx`, `internal/transport/httpapi/docx.go` and `apps/web-editor/src/docx`. Look at the existing operation and tests before extending its schema.

- Keep target IDs and editability checks server-owned. Paragraph planning is deliberately bounded by structure, references, and permission markers. Reuse character and paragraph plans for supported edits. Keep selection, composition and drafts in the browser.
- Validate the complete batch at the requested revision. Preserve unsupported OOXML and refuse overlapping changes before save. Advance history and events only after durable commit. Browser undo consumes applicable local drafts before committed history.
- For need-to-preserve XML or relationship changes, use [package preservation](../foloom-ooxml-preservation/SKILL.md). Publish interoperability limits in DOCX editing and quality docs.
- Run `make docx-verify docx-compatibility-test`. On a synthetic copy, exercise the changed browser or MCP action, save, reopen, and undo when applicable. When testing layout, capture the real browser and the applicable external editor result. Follow [document QA](../foloom-document-qa/SKILL.md) for independent Writer and Word evidence.

Report tested operations, preserved features, and the exact limitations, including native application or IME checks still pending.
