---
name: foloom-xlsx-editing
description: Implement or review Foloom XLSX editing, including workbook creation, worksheets, formulas, ranges, styles and drawing objects.
---

# Foloom Xlsx Editing

Start with the desired operation, sheet/range size, and [XLSX formula policy](../../../docs/xlsx-formula-policy.md). Inspect `internal/formats/xlsx`, the workbook client/controller and the Univer engine adapter. Preserve the same contract for browser and MCP entry points.

- Require explicit target identity for ambiguous workbooks and the current base revision. Validate the batch before saving a candidate. A successful durable write is a single revision and history step. Keep sheet/range budgets, object identity, atomic save and recovery behavior.
- Distinguish stored formula expressions, cached values and browser previews. Preserve the existing recalculation policy. Guard rename/delete when changing a reference safely is outside the implemented contract, even if Excelize accepts the operation.
- Keep Univer behind the engine adapter. Confirm the projected names, revision and user-facing error after a rejected action. Check that retry or concurrent refresh cannot replace a newer preview.
- Run `make compatibility-test web-test` and the targeted Go tests. Add the corpus and gates from [XLSX compatibility QA](../xlsx-compatibility-qa/SKILL.md) when persistence, formulas, formatting or imported files change.

Report saved values and formula/cache differences separately, with examples of accepted and rejected operations.
