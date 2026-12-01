---
name: foloom-ooxml-preservation
description: Protect DOCX, XLSX and PPTX package parts and references when implementing or verifying changes that read or write OOXML.
---

# Foloom Ooxml Preservation

For the proposed edit, identify the least set of changed parts, the read/write path and the existing [format support](../../../docs/format-support.md). Use synthetic or authorized fixtures. Copy each input into a disposable directory.

- Resolve content type and relationship targets relative to their owning part. Retain namespaces, relationships, unique IDs and unknown XML. Account for both incoming and outgoing references before deletion or remapping.
- Keep a pre-edit inventory. Compare the semantic result and persisted bytes or payloads of untouched parts, according to the adapter's actual preservation guarantees. ZIP repacking, style ordering and external-app serialization are separate results.
- Verify one base revision, candidate validation before publication, rejection without mutation, and bounded handling of unsupported structures. Follow the adapter's actual external-change and source-conflict handling. Inspect the candidate after reopening before declaring success.
- For implementation changes, add focused corpus cases when existing tests miss a concrete regression. For read-only verification use existing tests or synthetic scratch copies. Run the matching rules in [document QA](../foloom-document-qa/SKILL.md).

Report touched parts, preservation level measured, unsupported variants, and the observed compatibility result. A safe refusal preserves the file and leaves the requested edit unperformed. Keep credentials, user paths and document content out of public evidence.
