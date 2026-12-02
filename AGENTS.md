# Foloom Engineering Guide

This file is the repository-level source of truth for agents and contributors.
It applies to the entire repository unless a more specific `AGENTS.md` exists in
a subdirectory.

## Product Mission

Foloom is an AI-collaborative workspace for office documents. A
person and an AI agent can inspect and edit the same document while the UI shows
the AI's presence, changes, and commit progress.

The product is organized around revisioned document sessions and format
adapters. XLSX is the first production adapter. DOCX, PPTX, HWPX, and PDF are
planned adapters with different editing semantics and fidelity requirements.

## Architecture

The system has five boundaries:

1. The MCP boundary exposes goal-oriented document tools to AI clients.
2. Each format adapter owns parsing, validation, persistence, and compatibility.
3. The session boundary owns revisions and ordered operations.
4. The realtime boundary publishes edit events to connected UIs.
5. Browser editors render a format-specific surface for human edits.

The current implementation is a single Go process:

```text
MCP client
    | Streamable HTTP tools
    v
Go service
    | format session, revision, operation log
    | format-specific persistence
    +----------> edit events ----------> Browser editor
```

The server owns authoritative workbook data. UI state such as focus, selection,
open panels, and in-progress animation remains ephemeral in the browser.

This repository is a polyglot monorepo. Keep the Go service, TypeScript UI,
tests, and architecture documents versioned and verified together. Vite output
under `internal/transport/httpapi/static/assets` is generated locally and is
not tracked.
Do not split the source into separate repositories without a deployment or
ownership requirement.

Read [`docs/architecture.md`](docs/architecture.md) before changing a system
boundary or adding infrastructure.

## Technology

- Go 1.25 or newer for the service.
- Official MCP Go SDK for MCP transports and tool contracts.
- Excelize for the current XLSX adapter.
- `net/http` for the current HTTP API and SSE transport.
- TypeScript with Univer for the spreadsheet surface. Keep Univer behind the
  repository's `SpreadsheetEngine` boundary.
- Univer open-source packages only. Do not add `@univerjs-pro/*` packages or
  depend on Univer Pro services without an explicit repository owner decision.
- Vite for browser bundling and Tailwind CSS for application shell styling.
  React is not required by the application architecture.
- pnpm 11.9 is the JavaScript package manager. Use the workspace catalog to
  keep all Univer packages on one exact version. Do not add npm or Bun lockfiles.
- SSE for server-to-UI edit events. Add WebSocket only when bidirectional
  presence or latency requirements justify the operational cost.
- A relational database for identities, document metadata, and revision
  metadata when hosted persistence is introduced.
- Object storage for uploaded document versions when hosted persistence is
  introduced.

Do not introduce an additional framework, datastore, queue, or transport without
a concrete requirement and a short architecture note.

## Repository Layout

- `cmd/foloom`: executable entry point.
- `internal/formats/xlsx`: first format adapter, workbook domain, and persistence.
- `internal/hostinstall`: local host configuration, binary installation, and
  packaged workflow skills.
- `internal/transport/httpapi`: HTTP, SSE, MCP, and embedded UI adapters.
- `apps/web-editor`: current TypeScript spreadsheet editor and engine adapter.
- `testdata/xlsx`: XLSX compatibility fixtures and provenance.
- `legacy/xlsx-python`: preserved Python MVP and regression reference.
- `docs`: Korean Markdown architecture, product, and operator documents.

Keep format logic out of HTTP handlers and UI code. Transport packages may
depend on format adapters. Format adapters must not depend on HTTP, MCP, or a
browser editor. Add a shared document abstraction only when at least two real
format adapters require it.

## Design Principles

1. Preserve user data before optimizing convenience.
2. Validate every operation before mutating a workbook.
3. Require a base revision for every write.
4. Persist with a same-directory temporary file and atomic replacement.
5. Treat external XLSX files and formulas as untrusted input.
6. Never execute workbook formulas as source code.
7. Keep model tools useful when a host cannot render an MCP App.
8. Keep AI animation separate from authoritative workbook commits.
9. Prefer coherent batch operations over one tool call per cell.
10. Design for graceful fallback when a host lacks optional capabilities.

## Document Compatibility

Round-trip fidelity is a product requirement for editable source formats. Every
XLSX adapter change must be checked against representative files that cover
formulas, styles,
merged cells, validation, conditional formatting, charts, images, external
links, and large sheets.

Do not claim lossless compatibility without evidence. If a feature cannot be
preserved, detect it when practical and warn before saving.

Formula calculation and formula storage are separate concerns. Storing a
formula does not imply that the service can calculate the same result as Excel.

## Operations and Events

Operations are validated commands such as `set_cell`, `set_formula`,
`set_format`, `paste_range`, `insert_rows`, `delete_rows`, `set_image`, and
`set_chart`.

Every accepted write must:

1. Match the current base revision.
2. Validate the complete batch.
3. Apply as one logical transaction.
4. Persist safely.
5. Advance the revision once.
6. Publish ordered events with sequence and revision numbers.

Typing animation is presentation. Do not save a workbook once per character.
Publish animation intent, then commit at cell or batch granularity.

## Security

- Bind local development servers to `127.0.0.1` by default.
- Require an unguessable session token for browser and MCP access.
- Validate `Origin` on browser writes.
- Apply request size, range size, operation count, and workbook size limits.
- Never use `eval`, shell execution, templates, or interpreters on workbook
  content.
- Normalize and authorize every storage path on the server.
- In hosted mode, verify workbook ownership on every request and tool call.
- Do not log workbook cell contents, credentials, or bearer tokens.

## Go Conventions

- Keep packages small and named for their domain responsibility.
- Accept `context.Context` at blocking or externally visible boundaries.
- Wrap errors with actionable context and preserve sentinel errors with `%w`.
- Use explicit structs for tool and API contracts.
- Avoid global mutable state.
- Protect shared session state with clear locking ownership.
- Run `gofmt`, `go test ./...`, `go test -race ./...`, and `go vet ./...` before
  completing a Go change.
- Use the repository's declared Go toolchain. Set a workspace-local `GOCACHE`
  when the execution environment restricts the default cache directory.

## Frontend Conventions

- Use TypeScript and keep editor-specific calls behind `SpreadsheetEngine`.
- Keep `main.ts` limited to dependency composition and application startup.
- Model operations and events as discriminated unions. Validate HTTP, MCP App,
  and SSE payloads with Zod before they enter application state.
- Keep HTTP and MCP App implementations behind the shared `WorkbookClient`
  contract. Revision state, write serialization, and subscription ownership
  belong in `WorkbookController`.
- Use Tailwind CSS utilities for local styling and scoped CSS for layout systems.
  Follow the [document workbench](docs/ui-renewal.md) and [brand guide](docs/brand.md).
- Give file navigation, the active document, and format-specific tools distinct
  regions. Keep file creation and recovery together. Collapse file tools on
  narrow screens with an accessible trigger and preserve mounted editors.
- Put the active save state in the editor header. Retain pending indicators for
  inactive tabs. Use real document data for previews and label constrained views
  or examples at the point of use.
- Keep the grid virtualized. Never render an entire large worksheet at once.
- Keyboard navigation, range selection, copy and paste, undo, and accessible
  focus states are core behavior.
- Keep business data on the server. Browser state is for presentation and
  drafts only.
- Respect `prefers-reduced-motion` in CSS and canvas animations. Keep
  hover and press feedback short, with visible keyboard focus and no layout shift.
- Use pointer cues for actions, an I-beam for editable text, and a distinct
  disabled state. Leave sheet selection, resize, and drag cursors to the engine.
- Keep one XLSX ribbon and reuse shared application action styles. Use
  `document-editor-ui` to verify visual and interaction changes in the real editor.
- Do not fake successful persistence. Show pending, committed, conflicted, and
  failed states distinctly.
- Keep all Univer packages on the same version and audit production
  dependencies after an upgrade.
- Run the OSS dependency check whenever frontend dependencies change.
- Run frontend scripts through pnpm or the root Makefile.
- Test current desktop, a small laptop viewport, and a mobile fallback.

## Comments and Documentation

Comments must explain why a decision or invariant exists. Do not narrate obvious
syntax. Public contracts, concurrency invariants, unusual XLSX behavior, and
security boundaries deserve comments.

Owner-facing repository documentation, changelog entries, GitHub issue and pull
request templates, and user-visible product copy must use Korean. Keep
`AGENTS.md`, `.agents/skills/**`, code comments, commit messages, API names,
commands, and machine-readable identifiers in English. Technical terms may stay
in English when translation would reduce precision.

Temporary HTML reports shown directly to the repository owner must be written in
Korean. Store them outside the repository, such as under `/tmp`, and never
commit or push them. Repository documentation must be Markdown, not HTML.

Do not use em dashes. Use a period, comma, colon, semicolon, or parentheses
instead. This rule applies to documentation, comments, product copy, changelog
entries, commit messages, and generated plans.

## Changelog

Maintain [`CHANGELOG.md`](CHANGELOG.md) using Keep a Changelog style.

- Add every user-visible, architectural, security, compatibility, or operational
  change under `Unreleased` in the same change set.
- Use `Added`, `Changed`, `Deprecated`, `Removed`, `Fixed`, and `Security`
  headings as needed.
- Do not add trivial formatting or internal refactor notes unless they affect
  contributors or behavior.
- Move entries into a dated version section when preparing a release.

## Skill Policy

Use an installed skill when its scope clearly matches the task. Read its full
instructions before acting. Use the smallest set of skills that covers the work.

Create a repository-local skill under `.agents/skills/<skill-name>/SKILL.md`
when at least one of these conditions is true:

- A specialized workflow has repeated and is easy to perform inconsistently.
- A safety-critical workflow needs a fixed checklist.
- A compatibility or release process requires repository-specific commands and
  evidence.
- The workflow contains stable project knowledge that should not be copied into
  every prompt.

Do not create speculative skills for one-off tasks. For a one-off workflow,
follow this guide and record durable decisions in `docs` instead.

The [skill catalog](docs/skills.md) records all available skills, the intended
tasks, and the pinned Oddmash-AI source. Use `foloom` for MCP document work.
Use the format, transport, preservation, QA, release, or brand skill for
repository changes where its workflow applies. Repository policies take
precedence over organization examples in imported guidance.

Use the installed skill creator when adding or changing a skill. A skill must
state its triggers, required inputs, workflow, safety constraints, verification,
and expected outputs.

## Git and Change Management

- Preserve the initial Python MVP until its behavior is covered by Go tests.
- Every repository change, including documentation, maintenance, and CI work,
  must start from a GitHub issue and reach `develop` through a linked pull request.
  Use a separate release pull request from `develop` to `main` after integration
  verification. Do not commit or push changes directly to either long-lived branch.
- Search open issues before creating one. Reuse an issue only when its problem,
  scope, and acceptance criteria cover the requested work.
- Record the problem, desired outcome, acceptance criteria, scope, exclusions,
  risks, and required evidence in the issue before implementation.
- Branch from current `develop` using
  `<type>/<issue-number>-<short-description>`, such as
  `feat/42-ai-presence` or `fix/57-revision-conflict`.
- Use Conventional Commits with an English imperative subject:
  `<type>(<scope>): <summary>`.
- Allowed commit types are `feat`, `fix`, `docs`, `refactor`, `test`, `build`,
  `ci`, `chore`, `perf`, `revert`, and `security`.
- Prefer scopes such as `go`, `web`, `mcp`, `xlsx`, `realtime`, `docs`,
  `build`, and `deps`. Omit the scope only when a change truly spans the whole
  repository.
- Keep commit subjects at 72 characters or fewer and do not end them with a
  period.
- Use the repository issue and pull request templates. A pull request must use
  a Conventional Commits title and include issue references in its linked-issue
  section. Use `Closes #<issue-number>` for issues whose acceptance criteria are
  met and `Refs #<issue-number>` for partial work. List the outstanding criteria
  or follow-up work if the pull request uses only `Refs`.
- Keep the issue and pull request current when scope, risks, verification, or
  follow-up work changes. Create another issue for unrelated work.
- The repository owner has delegated merge decisions for `develop` and `main`
  to the agent. Merge verified, in-scope pull requests without asking again.
  Keep `main` integration and release verification separate from feature work.
  Do not bypass protections or merge a change with unresolved material failures.
- Prefer local verification to paid hosted CI. Record the exact commit, toolchain,
  commands, outcomes, and any unavailable checks in the pull request. Preserve
  existing required checks and never imply that an unavailable check passed.
- Split independent features, fixes, and maintenance work into separate commits
  organized by user-visible behavior or engineering responsibility. Do not bundle
  a whole multi-feature task into one commit merely because it shares a request.
- Keep one cohesive change in one commit when its pieces are inseparable. Do not
  split by file or create artificial commits just to increase the commit count.
- Before implementation, record a behavior-level commit plan and prerequisite
  order in the issue or PR. Prefer separate commits when a behavior can be
  independently explained, reviewed, verified through its real entry point,
  or reverted while retaining the other behaviors, or has distinct failure,
  compatibility, or acceptance requirements.
- Issue count, PR count, shared files, implementation time, file count, and line
  count do not determine commit boundaries. Build a verifiable prerequisite
  first and layer dependent behaviors in order. Do not split Go, transport, UI,
  and tests into commits that cannot build or violate their shared contract.
- Keep paragraph splitting's server operation, draft model, Enter handling and
  caret restoration together when required for one working behavior. Separate
  independently verifiable inline breaks, multi-paragraph paste, and search.
- Before submission, compare the actual diff with the commit plan. Explain why
  multiple behaviors are inseparable if they remain in one commit. Never rewrite
  published history merely to improve commit organization without owner consent.
- When the owner requests all issues, continue prerequisite and independent work
  instead of treating a partial PR as completion. Record genuinely blocked checks
  and their environment requirements. The owner has requested normal PRs, not
  Draft PRs, for this work. Keep remaining work and unverified evidence explicit;
  normal PR status is not issue completion or permission to merge.
- Include each feature's relevant tests, documentation, and changelog updates in
  the same commit as that feature. Connect each commit or focused commit group
  to its issue and record the implementation order for multi-issue work.
- Make focused commits. Do not commit generated frontend assets under
  `internal/transport/httpapi/static/assets`.
- Do not combine unrelated formatting or cleanup with a feature change.
- Do not rewrite shared history unless the repository owner explicitly asks.
- Update documentation and the changelog in the same commit as the behavior.

## Definition of Done

A change is complete only when:

- The requested behavior works through its real entry point.
- Relevant unit, integration, race, and static checks pass.
- Failure and conflict paths were considered.
- Security and workbook fidelity implications were reviewed.
- `CHANGELOG.md` reflects material changes.
- Repository documentation is still accurate.
- The pull request links its issue, satisfies or updates its acceptance
  criteria, and records verification results and remaining manual checks.
- Required pull request policy checks pass.
- No temporary HTML reports or QA artifacts are staged.
- New text follows the repository language boundary and contains no em dash
  characters.
