# Contributing to Statemate

Thanks for helping improve statemate. This document describes how to report
issues, propose changes and get a pull request merged.

## Where to Start

- **Bugs**: open a [bug report](.github/ISSUE_TEMPLATE/bug_report.yml) through
  the [issue chooser](https://github.com/subbeh/statemate/issues/new/choose).
- **Ideas**: open a [feature request](.github/ISSUE_TEMPLATE/feature_request.yml)
  the same way. For larger changes, open the issue before writing code.
- **Security vulnerabilities**: report them privately as described in
  [SECURITY.md](SECURITY.md), never in public issues, pull requests or
  discussions.
- Everyone taking part follows the [Code of Conduct](CODE_OF_CONDUCT.md).

## Setup

Fork the repository on GitHub, clone your fork, and enable the project's git
hooks once after cloning:

```bash
git clone https://github.com/<you>/statemate.git
cd statemate
git config core.hooksPath .githooks
```

The pre-commit hook rejects commits that change `internal/` or `cmd/` without a
CHANGELOG entry and regenerates `docs/commands/` when help text changes; the
post-commit, post-merge and post-checkout hooks run `make build-all` into `dist/`.

## Making a Change

Every change reaches `main` through a pull request; there are no other long-lived
branches. Create a branch from `main` in your fork, using a type-prefixed name
matching the conventional commits format:

```
feat/eval-command       # New features
fix/symlink-detection   # Bug fixes
chore/update-deps       # Maintenance tasks
docs/improve-readme     # Documentation
refactor/cli-structure  # Code refactoring
test/add-config-tests   # Test additions
```

```bash
git remote add upstream https://github.com/subbeh/statemate.git
git fetch upstream
git checkout -b feat/your-feature-name upstream/main
```

Push the branch to your fork and open the pull request against `main`. The [pull request template](.github/PULL_REQUEST_TEMPLATE.md) holds the
checklist reviewers look for.

## CHANGELOG

**Every commit that changes user-visible behavior adds a CHANGELOG.md entry in
the same commit**, under `[Unreleased]`, in one of these categories:

- **Added** - New features
- **Changed** - Changes to existing functionality
- **Deprecated** - Features that will be removed
- **Removed** - Removed features
- **Fixed** - Bug fixes
- **Security** - Security fixes

Write entries from the user's perspective (what they observe), not the
implementation's:

- Good: `` `mate clean` now uses sudo to remove files requiring elevated access ``
- Bad: `Added SudoRemove helper to target package`

**What requires an entry:** bug fixes, new features, changed behavior, new or
changed flags, removed functionality — anything a user would notice.

**What does not:** internal refactors with no behavior change, test-only
changes, doc-only changes, CI config.

If a change genuinely isn't user-facing but touches `internal/` or `cmd/`, bypass
the hook with `git commit --no-verify`. Don't use it to skip an entry a user
would need.

## Before Opening the PR

```bash
make test   # tests with race detection
make lint   # golangci-lint
make docs   # only if command help text changed; commit docs/commands/
```

CI runs the `test`, `lint`, `docs` and `changelog` jobs on every pull request.

## Commit Messages

Follow [Conventional Commits](https://www.conventionalcommits.org/):

```
<type>(<scope>): <description>

[optional body]
```

**Types**: `feat`, `fix`, `docs`, `style`, `refactor`, `test`, `chore`, `ci`

**Examples**:
- `feat(cli): add eval command for template debugging`
- `fix(apply): resolve symlink detection for sudo targets`
- `chore(deps): update cobra to v1.8.0`

Pull request titles use the same format, since the title becomes the squash
commit subject.

## Documentation

Documentation lives in two places, with different rules.

**`docs/commands/` is generated.** It comes from the cobra command definitions, so
the source of truth is the `Short` and `Long` fields in `internal/cli/*.go`. Never
edit these files by hand:

```bash
make docs          # regenerate after changing help text
git add docs/commands
```

CI fails if they are out of sync, and the pre-commit hook regenerates them for you
when you touch `internal/cli/`.

**Everything else in `docs/` is hand-written.** These are the guides covering file
formats, which cobra cannot see: attributes, config keys, templates, secrets,
scripts, packages.

A test enforces that new features reach them. `internal/cli/docs_test.go` fails
when a file attribute, config key, template function, script frequency, or
environment variable is not mentioned anywhere in the guides:

```
--- FAIL: TestFileAttributesAreDocumented
    docs_test.go:77: file attribute #readonly is not mentioned in docs/
                     -- add it to docs/attributes.md
```

It checks only that a name appears somewhere, deliberately — a stricter test would
fail on wording changes and end up disabled. Mentioning a feature is the floor, not
the goal.

When adding a feature, the checklist is:

1. Update the command's `Short`/`Long` if the CLI changed, then `make docs`
2. Document it in the relevant `docs/*.md` guide
3. Add a CHANGELOG entry
4. Link any new guide from `docs/README.md` (also enforced by a test) and add it
   to the `nav` in `mkdocs.yml`

The same files are published as the docs site on every release tag, so the site
describes the released binary rather than unreleased work on `main`. Preview it
locally with `make docs-serve`; `make docs-site` runs the strict build CI uses,
which fails on broken links. Both need [uv](https://docs.astral.sh/uv/).

## Review and Merge

- The maintainer reviews the pull request and **squash-merges** it into
  `main`; the PR title becomes the commit subject. The maintainer's own changes
  go through pull requests too.
- For incomplete work, open a **Draft PR** and mark it "Ready for review" when
  done.

Dependency updates arrive as Dependabot pull requests into `main`, configured
in [dependabot.yml](.github/dependabot.yml).

## Releases (maintainers)

1. Move the `[Unreleased]` CHANGELOG entries under the new version, in a pull
   request like any other change.
2. Once it is merged, run the macOS tests on `main` with
   `gh workflow run macos.yaml`. Pull requests are only tested on Linux.
3. Tag that commit on `main` and push the tag, which runs the release workflow
   and publishes the docs site:

   ```bash
   git checkout main && git pull
   git tag -a vX.Y.Z -m vX.Y.Z
   git push origin vX.Y.Z
   ```

The GitHub settings the maintainer applies by hand (rulesets, required checks,
vulnerability reporting) are listed in
[repository-settings.md](.github/repository-settings.md).

## Quick Reference

| Step | Command/Action |
|------|----------------|
| Enable hooks | `git config core.hooksPath .githooks` |
| Create branch | `git checkout -b feat/name upstream/main` |
| Run tests | `make test` |
| Run linter | `make lint` |
| Regenerate docs | `make docs` |
| Preview docs site | `make docs-serve` |
| Push branch | `git push -u origin feat/name` |
| Create PR | Against `main`, via GitHub UI or `gh pr create` |
| Merge | Squash merge into `main` by the maintainer |
