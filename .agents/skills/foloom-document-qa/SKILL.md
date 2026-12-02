---
name: foloom-document-qa
description: Verify Foloom document editor changes with synthetic fixtures, Chrome and MCP, and distinguish LibreOffice interoperability from native Office or physical-device evidence.
---

# Foloom Document Qa

Read the issue, exact candidate SHA, [format support](../../../docs/format-support.md), the [Office checklist](../../../docs/office-qa-checklist.md), and the relevant format skill. Choose a fixture per workflow and define expected visible values, revision, preserved parts, and denied operations before running the tests.

- Through the changed real entry point, open or create, edit, save, reopen, and undo when supported. Compare invalid or stale writes with the initial revision and file hash. On affected layouts, check desktop, narrow desktop and mobile-width navigation and focus.
- Run Writer for DOCX, Impress for PPT/PPTX and Calc for XLSX where available. Save as a separate copy, reopen in Foloom, and compare values, structure and references. Record the installed app and version. A command-line resave and an interactive edit are separate scenarios. Native Word, Excel and PowerPoint, licensed Office editing and real IME/device checks each require direct evidence.
- For separate files or views, compare the source hash and committed revision, reopen the output, and check export omissions. When presenting, confirm that speaker notes are visible only in the presenter window.
- Run the normal `make verify` gates. Add `make docx-compatibility-test`, `make compatibility-test`, or the [Calc and Impress native resave target](../../../docs/office-native-qa.md) as needed. Check legacy PPT with `FOLOOM_TEST_LIBREOFFICE=1 go test ./cmd/foloom -run TestConvertPPTWithLibreOffice` when import is affected.
- For release candidates, compare exact-head CI and artifact tests using [Foloom release](../foloom-release/SKILL.md).

Record revision, tool version, fixture, actions and observed outcomes. Use approved synthetic screenshots and mark unavailable verification explicitly.
