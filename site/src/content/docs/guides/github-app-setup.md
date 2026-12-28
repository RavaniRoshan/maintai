---
title: GitHub App Setup & Guarded Pull Requests
description: Connect a scoped GitHub App for issue polling, implementation authority upgrades, guarded branch pushes, and PR review refresh.
---

Maintainer Agents authenticates to GitHub natively using short-lived repository-scoped installation tokens minted from an RS256 GitHub App private key (`internal/sources/app_auth.go`), avoiding long-lived broad PATs.

## Required GitHub App permissions

Scope the GitHub App installation strictly to the target repository with:

- **Contents:** Read & write (commits verified trees to task-owned branches via `--force-with-lease`)
- **Issues:** Read & write (polls issues/events and distinguishes untrusted public issues from `maintainer:fix` grants)
- **Pull requests:** Read & write (creates and updates guarded pull requests; reads trusted review signals)
- **Checks:** Read-only (evaluates allowlisted CI check runs configured via `reviewChecks`)
- **Metadata:** Read-only

## Environment variables

Keep private keys outside any repository checkout (for example `~/.local/state/maintainer/app-key.pem` with mode `0600`):

```sh
export MAINTAINER_GITHUB_REPO="owner/repo"
export MAINTAINER_GITHUB_APP_ID="123456"
export MAINTAINER_GITHUB_APP_INSTALLATION_ID="7890123"   # optional; auto-resolved by repo if omitted
export MAINTAINER_GITHUB_APP_KEY_FILE="/home/user/.local/state/maintainer/app-key.pem"
```

Static token fallbacks (`MAINTAINER_GITHUB_TOKEN_FILE` or `GITHUB_TOKEN`) remain supported for operator automation, but native App JWT minting is preferred because tokens expire automatically and stay scoped per installation.

## Polling & authority boundaries

- Public issues without a trusted actor or label ingest into `investigate` scope only.
- Adding a trusted label such as `maintainer:fix` by a principal listed in `trustedActors` triggers `UpgradeTaskGrant`, minting an implementation grant and revoking the prior triage grant.
- Transient GitHub API errors do not drop events prematurely; cursors advance only when processing succeeds.

## Review checks & revisions

Configure allowlisted reviewers and CI checks in operator `installation.yaml`:

```yaml
trustedActors:
  - "gh:trusted-maintainer"
reviewChecks:
  - name: approved-ci
    appId: 15368
pollReviews: true
```

Run `maintainer review <task-id>` to inspect the tracked PR against its exact expected head SHA. When an eligible failure or review change arrives, run `maintainer resume <task-id>` to enter revision execution under remaining limits and re-verify independently to `V3`.
