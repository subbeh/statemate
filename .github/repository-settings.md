# Repository Settings

Settings the maintainer applies by hand in the GitHub UI. Nothing in this file is
applied automatically; it is a checklist.

## Rulesets

Settings > Rules > Rulesets.

**`main`**

- [ ] Require a pull request before merging
- [ ] Require status checks to pass: `test (ubuntu-latest)`, `test (macos-latest)`,
      `lint`, `docs`
- [ ] Block force pushes
- [ ] Restrict deletions
- [ ] No bypass list: nobody pushes directly to `main`

**`develop`**

- [ ] Require a pull request before merging
- [ ] Require status checks to pass: `test (ubuntu-latest)`, `test (macos-latest)`,
      `lint`, `docs`
- [ ] Block force pushes
- [ ] Restrict deletions
- [ ] Bypass list: the Repository admin role, so the maintainer keeps committing
      and pushing directly to `develop`, including the merge back from `main`
      after a release

Restricting deletion of `develop` also stops "Automatically delete head
branches" from deleting `develop` after a `develop` to `main` pull request merges.

These branch rulesets do not apply to release tags (`v*`); pushing a tag still
runs the release workflow.

## Security

Settings > Code security.

- [ ] Enable private vulnerability reporting, which [SECURITY.md](../SECURITY.md)
      depends on
- [ ] Enable Dependabot alerts
- [ ] Enable Dependabot security updates

## Actions

Settings > Actions > General.

- [ ] Workflow permissions: keep the default `GITHUB_TOKEN` permission read-only
- [ ] Fork pull request workflows: require approval for first-time contributors

Together these keep code from a fork pull request away from the release secrets
(`AUR_SSH_KEY`, `HOMEBREW_TAP_TOKEN`).

## Not yet in place

A CI job that enforces the CHANGELOG rule on pull requests (the pre-commit hook's
check) does not exist yet. Once it is added to `.github/workflows/ci.yaml`, add
its check name to the required status checks on both `main` and `develop`.
