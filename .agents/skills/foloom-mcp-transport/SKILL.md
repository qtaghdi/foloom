---
name: foloom-mcp-transport
description: Implement or verify Foloom MCP and browser contracts across stdio, HTTP, the workspace, document identity, launch URLs and download scope.
---

# Foloom Mcp Transport

Read [architecture](../../../docs/architecture.md), [host compatibility](../../../docs/host-compatibility.md), and the actual tool and route declarations under `internal/transport/httpapi`. Confirm the requested host and document format.

- Keep business rules in the format adapter and identities/revisions intact across transport. Scoped requests to a closed or unknown document must not fall back to another document. Verify concurrent tabs and distinguish working-copy uploads from path-based editing.
- Keep stdio stdout protocol-only. Test the initial handshake and actual tool arguments. Validate loopback launch, one-time browser links, token separation, write origin and request budgets within the feature's scope. Never print a live token or private path in evidence.
- Keep host capability claims separate. Exercise the browser fallback and check a real installed host only if available. Validate download headers, document identity and revision before reporting success.
- Run `make verify package-smoke`. Use relevant MCP client, HTTP session and workspace tests for auth, wrong document, conflict and normal workflows.

Report real tool/route calls, commit result, and any actual desktop-host steps that remain unverified.
