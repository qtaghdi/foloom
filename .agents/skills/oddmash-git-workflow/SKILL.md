---
name: oddmash-git-workflow
description: Use the adapted Oddmash Git guidance for Foloom issues, branches, commits and pull request integration.
---

# Oddmash git workflow

Use this guidance for the applicable Foloom task. Follow the root [engineering guide](../../../AGENTS.md), the current repository contracts, and the user's authorization for accounts, integrations, changes, and releases. Oddmash products and services referenced below are examples. Apply optional publishing, analytics, or platform guidance only when the task includes that surface.

Read the root engineering guide, templates and current branch rules. Confirm the target repository and account, then fetch the active integration branch. Preserve the original checkout and use an isolated worktree where needed.

- Search existing issues before implementation. Record behavior, boundaries, acceptance and evidence in the issue. Start a topic branch from current `develop`, keep cohesive commits and submit a linked PR to `develop` using the repository template.
- Compare the actual diff with the issue. Verify the proposed head with local checks and the required PR checks. Record blocked or unavailable evidence. Address substantive findings in their original discussion using [review collaboration](../oddmash-code-review-collaboration/SKILL.md).
- When the maintainer requests or delegates integration, verify the reviewed head and merge according to the repository settings. Open a consolidated `develop` to `main` PR for release integration and verify the actual merged tree and issue states.
- Branch integration, binary publishing, tagging, deployment and account changes each need their applicable authorization. Use [release management](../oddmash-release-management/SKILL.md) for product delivery.
